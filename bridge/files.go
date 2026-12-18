package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxDiffBytes = 1 << 20
	maxTextFile  = 512 << 10
	maxImageFile = 5 << 20
	emptyTree    = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

var imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// secretPath keeps credential-like files out of diffs and the file viewer, whatever the content looks like.
func secretPath(p string) bool {
	for _, seg := range strings.Split(strings.ToLower(filepath.ToSlash(p)), "/") {
		switch {
		case seg == ".git", seg == ".ssh", seg == ".aws", seg == ".gnupg", seg == ".npmrc", seg == ".netrc", seg == ".pypirc",
			seg == ".env" || strings.HasPrefix(seg, ".env."), strings.HasPrefix(seg, "id_rsa"), strings.HasPrefix(seg, "id_ed25519"),
			strings.HasPrefix(seg, "credentials"), strings.HasSuffix(seg, ".pem"), strings.HasSuffix(seg, ".key"),
			strings.HasSuffix(seg, ".p12"), strings.HasSuffix(seg, ".pfx"), strings.HasSuffix(seg, ".tfstate"),
			strings.HasSuffix(seg, ".kdbx"), strings.HasSuffix(seg, ".keychain"):
			return true
		}
	}
	return false
}

// git runs a read-only git command with every repo-controlled execution path switched off
// (hooks, fsmonitor, external diff drivers, textconv, pagers, system/global config).
func git(dir string, limit int64, args ...string) ([]byte, bool, error) {
	return gitEnv(dir, nil, limit, args...)
}

// gitEnv is git with extra environment, used to point snapshotting at a private index file.
func gitEnv(dir string, extra []string, limit int64, args ...string) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	full := append([]string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "diff.external=", "-c", "core.quotepath=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin", "HOME=/nonexistent", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}, extra...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	b, _ := io.ReadAll(io.LimitReader(out, limit+1))
	io.Copy(io.Discard, out)
	err = cmd.Wait()
	if int64(len(b)) > limit {
		return b[:limit], true, nil
	}
	return b, false, err
}

// repoRoot maps an agent pane to the git repo of its working folder. Nothing outside it is ever served.
func (s *server) repoRoot(w http.ResponseWriter, r *http.Request) (string, bool) {
	pane, ok := s.resolve(w, r)
	if !ok {
		return "", false
	}
	as, err := s.agents()
	if err != nil {
		herdrFail(w, err)
		return "", false
	}
	cwd := ""
	for _, raw := range as {
		var a struct {
			PaneID string `json:"pane_id"`
			Cwd    string `json:"cwd"`
		}
		if json.Unmarshal(raw, &a) == nil && a.PaneID == pane {
			cwd = a.Cwd
		}
	}
	if cwd != "" {
		if out, _, err := git(cwd, 4096, "rev-parse", "--show-toplevel"); err == nil {
			root, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
			home, _ := os.UserHomeDir()
			if err == nil && root != "/" && root != home {
				return root, true
			}
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_repo"})
	return "", false
}

type changedFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Viewed bool   `json:"viewed"`
	fp     string // changes whenever the file's diff or contents change, so "viewed" resets on edits
}

type repoState struct {
	root, branch string
	files        []changedFile
	diff         string
	truncated    bool
}

// collect reads the working-tree state of a repo: changed files (minus credential files) and the diff against HEAD.
func collect(root string) (*repoState, error) {
	base := "HEAD"
	if _, _, err := git(root, 64, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		base = emptyTree
	}
	st, _, err := git(root, 1<<20, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return nil, err
	}
	d, trunc, _ := git(root, maxDiffBytes, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", base)
	diff := dropSecretSections(string(d))
	sections := diffSections(diff)
	files := []changedFile{}
	parts := bytes.Split(st, []byte{0})
	for i := 0; i < len(parts); i++ {
		p := string(parts[i])
		if len(p) < 4 {
			continue
		}
		code, path := strings.TrimSpace(p[:2]), p[3:]
		if p[0] == 'R' || p[0] == 'C' {
			i++ // the rename's source path follows as its own entry
		}
		if secretPath(path) {
			continue
		}
		fp := ""
		if sec, ok := sections[path]; ok {
			fp = hashStr(code + sec)
		} else if fi, err := os.Lstat(filepath.Join(root, path)); err == nil {
			fp = hashStr(code + fi.ModTime().String() + strconv.FormatInt(fi.Size(), 10))
		}
		files = append(files, changedFile{Path: path, Status: code, fp: fp})
	}
	branch, _, _ := git(root, 256, "rev-parse", "--abbrev-ref", "HEAD")
	return &repoState{root: root, branch: strings.TrimSpace(string(branch)), files: files, diff: diff, truncated: trunc}, nil
}

func hashStr(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// diffSections maps a file path to its section of a unified diff.
func diffSections(d string) map[string]string {
	m := map[string]string{}
	for i, sec := range strings.Split(d, "\ndiff --git ") {
		if i > 0 {
			sec = "diff --git " + sec
		}
		head, _, _ := strings.Cut(sec, "\n")
		if _, p, ok := strings.Cut(head, " b/"); ok {
			m[p] = sec
		}
	}
	return m
}

func (s *server) changes(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	root, ok := s.repoRoot(w, r)
	if !ok {
		return nil
	}
	rs, err := collect(root)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "git_failed"})
		return nil
	}
	seen := s.reviews.viewed(root)
	for i, f := range rs.files {
		rs.files[i].Viewed = f.fp != "" && seen[f.Path] == f.fp
	}
	writeJSON(w, 200, map[string]any{"root": filepath.Base(root), "branch": rs.branch, "files": rs.files,
		"diff": cleanScreen(rs.diff), "truncated": rs.truncated})
	return map[string]any{"files": len(rs.files)}
}

// dropSecretSections removes per-file diff sections whose path looks like a credential file.
func dropSecretSections(d string) string {
	var out strings.Builder
	for i, sec := range strings.Split(d, "\ndiff --git ") {
		if i > 0 {
			sec = "diff --git " + sec
		}
		head, _, _ := strings.Cut(sec, "\n")
		bad := false
		for _, f := range strings.Fields(head) {
			if strings.HasPrefix(f, "a/") || strings.HasPrefix(f, "b/") {
				bad = bad || secretPath(f[2:])
			}
		}
		if !bad {
			if i > 0 {
				out.WriteString("\n")
			}
			out.WriteString(sec)
		}
	}
	return out.String()
}

func (s *server) file(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	root, ok := s.repoRoot(w, r)
	if !ok {
		return nil
	}
	rel := r.URL.Query().Get("path")
	bad := func(code int, e string) map[string]any { writeJSON(w, code, map[string]string{"error": e}); return nil }
	if rel == "" || filepath.IsAbs(rel) || len(rel) > 1024 || !utf8.ValidString(rel) || strings.ContainsRune(rel, 0) {
		return bad(400, "bad_path")
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Clean(rel)))
	if err != nil {
		return bad(404, "no_such_file")
	}
	inside, err := filepath.Rel(root, full)
	if err != nil || inside == ".." || strings.HasPrefix(inside, "../") {
		return bad(403, "outside_repo")
	}
	if secretPath(inside) || secretPath(rel) {
		return bad(403, "blocked_file")
	}
	f, err := os.Open(full)
	if err != nil {
		return bad(404, "no_such_file")
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return bad(400, "not_a_file")
	}
	ext := strings.ToLower(filepath.Ext(full))
	limit := int64(maxTextFile)
	if imageExt[ext] {
		limit = maxImageFile
	}
	b, _ := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return bad(413, "too_large")
	}
	res := map[string]any{"path": inside, "size": len(b)}
	switch {
	case imageExt[ext]:
		res["kind"], res["base64"] = "image", base64.StdEncoding.EncodeToString(b)
	case utf8.Valid(b) && !bytes.ContainsRune(b, 0):
		res["kind"], res["text"] = "text", cleanScreen(string(b))
	default:
		res["kind"] = "binary"
	}
	writeJSON(w, 200, res)
	return map[string]any{"path": inside, "bytes": len(b)}
}
