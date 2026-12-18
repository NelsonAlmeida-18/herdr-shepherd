package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxTurns     = 30
	maxTurnPanes = 32
)

type turn struct {
	N       int       `json:"n"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitempty"`
	Files   int       `json:"files"`
	Running bool      `json:"running"`
	root    string
	before  string
	after   string
}

type turnTracker struct {
	mu    sync.Mutex
	turns map[string][]*turn // by pane
	open  map[string]*turn
	snap  func(root string) (string, error)
	roots func(cwd string) (string, bool)
	now   func() time.Time
}

type paneObs struct{ pane, status, cwd string }

// snapshot stores the whole working tree (tracked and untracked, honouring .gitignore) as a git tree object
// through a private index, so the user's real index and working tree are never touched.
func snapshot(root string) (string, error) {
	dir, err := os.MkdirTemp("", "hbidx")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	idx := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, _, err := git(root, 64, "rev-parse", "--verify", "-q", "HEAD"); err == nil {
		if _, _, err := gitEnv(root, idx, 1<<10, "read-tree", "HEAD"); err != nil {
			return "", err
		}
	}
	if _, _, err := gitEnv(root, idx, 1<<10, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	out, _, err := gitEnv(root, idx, 256, "write-tree")
	return strings.TrimSpace(string(out)), err
}

func repoOf(cwd string) (string, bool) {
	if cwd == "" {
		return "", false
	}
	out, _, err := git(cwd, 4096, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	home, _ := os.UserHomeDir()
	return root, err == nil && root != "/" && root != home
}

// observe advances the per-pane turn state from one poll of agent statuses. A turn runs from the agent
// starting to work until it is idle or done; waiting on a prompt in between keeps the same turn open.
func (t *turnTracker) observe(obs []paneObs) {
	live := map[string]bool{}
	for _, o := range obs {
		live[o.pane] = true
		t.mu.Lock()
		cur := t.open[o.pane]
		t.mu.Unlock()
		switch {
		case o.status == "working" && cur == nil:
			root, ok := t.roots(o.cwd)
			if !ok {
				continue
			}
			tree, err := t.snap(root)
			if err != nil {
				continue
			}
			t.mu.Lock()
			t.open[o.pane] = &turn{Started: t.now(), Running: true, root: root, before: tree}
			t.mu.Unlock()
		case (o.status == "idle" || o.status == "done") && cur != nil:
			t.finish(o.pane, cur)
		}
	}
	t.mu.Lock()
	var gone []string
	for p := range t.open {
		if !live[p] {
			gone = append(gone, p)
		}
	}
	t.mu.Unlock()
	for _, p := range gone {
		t.mu.Lock()
		delete(t.open, p)
		t.mu.Unlock()
	}
}

func (t *turnTracker) finish(pane string, cur *turn) {
	tree, err := t.snap(cur.root)
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.open, pane)
	if err != nil || tree == cur.before {
		return // nothing changed, so there is nothing to review
	}
	out, _, _ := git(cur.root, 1<<20, "diff", "--name-only", "-z", cur.before, tree)
	n := 0
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" && !secretPath(p) {
			n++
		}
	}
	list := t.turns[pane]
	next := 1
	if len(list) > 0 {
		next = list[len(list)-1].N + 1
	}
	cur.N, cur.Ended, cur.after, cur.Files, cur.Running = next, t.now(), tree, n, false
	list = append(list, cur)
	if len(list) > maxTurns {
		list = list[len(list)-maxTurns:]
	}
	if t.turns == nil {
		t.turns = map[string][]*turn{}
	}
	if _, ok := t.turns[pane]; !ok && len(t.turns) >= maxTurnPanes {
		return
	}
	t.turns[pane] = list
}

func newTurnTracker() turnTracker {
	return turnTracker{turns: map[string][]*turn{}, open: map[string]*turn{}, snap: snapshot, roots: repoOf, now: time.Now}
}

func (s *server) trackTurns(every time.Duration) {
	for range time.Tick(every) {
		as, err := s.agents()
		if err != nil {
			continue
		}
		var obs []paneObs
		for _, raw := range as {
			var x struct {
				PaneID string `json:"pane_id"`
				Status string `json:"agent_status"`
				Cwd    string `json:"cwd"`
			}
			if json.Unmarshal(raw, &x) == nil && x.PaneID != "" {
				obs = append(obs, paneObs{x.PaneID, x.Status, x.Cwd})
			}
		}
		s.tt.observe(obs)
	}
}

func (s *server) listTurns(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	s.tt.mu.Lock()
	defer s.tt.mu.Unlock()
	out := []*turn{}
	list := s.tt.turns[pane]
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, list[i])
	}
	writeJSON(w, 200, map[string]any{"turns": out, "running": s.tt.open[pane] != nil})
	return nil
}

func (s *server) turnDiff(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	var t *turn
	s.tt.mu.Lock()
	for _, c := range s.tt.turns[pane] {
		if err == nil && c.N == n {
			t = c
		}
	}
	s.tt.mu.Unlock()
	if t == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_turn"})
		return nil
	}
	d, trunc, _ := git(t.root, maxDiffBytes, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", t.before, t.after)
	writeJSON(w, 200, map[string]any{"n": t.N, "diff": cleanScreen(dropSecretSections(string(d))), "truncated": trunc})
	return map[string]any{"turn": t.N}
}
