package main

import (
	"encoding/json"
	"net/http"
	"os"
	"sync"
)

const maxReviewRepos = 50

// reviewStore remembers which changed files a person has looked at, per repo. A file counts as viewed
// only while its diff is unchanged, so an agent editing it again clears the tick.
type reviewStore struct {
	mu   sync.Mutex
	path string // "" keeps it in memory
	m    map[string]map[string]string
}

func (r *reviewStore) load() {
	if r.m != nil {
		return
	}
	r.m = map[string]map[string]string{}
	if r.path != "" {
		if b, err := os.ReadFile(r.path); err == nil {
			json.Unmarshal(b, &r.m)
		}
	}
}

func (r *reviewStore) viewed(root string) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	return r.m[root]
}

// set records the exact fingerprints of the given files, dropping entries for files that are no longer changed.
func (r *reviewStore) set(root string, files []changedFile, paths map[string]bool, viewed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	next := map[string]string{}
	for _, f := range files {
		if paths[f.Path] {
			if viewed && f.fp != "" {
				next[f.Path] = f.fp
			}
		} else if fp, ok := r.m[root][f.Path]; ok {
			next[f.Path] = fp
		}
	}
	if len(next) == 0 {
		delete(r.m, root)
	} else if _, ok := r.m[root]; ok || len(r.m) < maxReviewRepos {
		r.m[root] = next
	}
	if r.path != "" {
		if b, err := json.Marshal(r.m); err == nil {
			os.WriteFile(r.path, b, 0o600)
		}
	}
}

// markViewed ticks or unticks files in the review checklist. Only currently changed files can be named.
func (s *server) markViewed(w http.ResponseWriter, r *http.Request, body []byte, _ *device) map[string]any {
	var in struct {
		Paths  []string `json:"paths"`
		Viewed bool     `json:"viewed"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.Paths) == 0 || len(in.Paths) > 200 {
		writeJSON(w, 400, map[string]string{"error": "bad_paths"})
		return nil
	}
	root, ok := s.repoRoot(w, r)
	if !ok {
		return nil
	}
	rs, err := collect(root)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "git_failed"})
		return nil
	}
	want := map[string]bool{}
	for _, p := range in.Paths {
		want[p] = true
	}
	n := 0
	for _, f := range rs.files {
		if want[f.Path] {
			n++
		}
	}
	if n != len(want) {
		writeJSON(w, 400, map[string]string{"error": "not_changed"})
		return nil
	}
	s.reviews.set(root, rs.files, want, in.Viewed)
	writeJSON(w, 200, map[string]any{"status": "ok", "count": n})
	return map[string]any{"files": n, "viewed": in.Viewed}
}
