package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Dispatch lets a paired phone start a new agent in a fresh git worktree, but only from templates
// the Mac owner wrote in <config>/templates.json. The phone supplies a template name and a prompt;
// the repo, the agent kind and its arguments always come from the file.
//
//	[{"name":"fix","repo":"/Users/me/dev/app","agent":"claude","args":["--permission-mode","plan"]}]
const (
	maxTemplates      = 20
	maxDispatchPerHr  = 20
	dispatchStartMs   = 30000
	dispatchMinPrompt = 1
)

var (
	tmplNameRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,39}$`)
	agentKindRe = regexp.MustCompile(`^[a-z][a-z0-9]{1,15}$`)
)

type template struct {
	Name  string   `json:"name"`
	Repo  string   `json:"repo"`
	Agent string   `json:"agent"`
	Args  []string `json:"args"`
}

type dispatcher struct {
	mu    sync.Mutex
	times []time.Time
}

func templatesPath() string { return filepath.Join(configDir(), "templates.json") }

// loadTemplates re-reads the file on every call so edits on the Mac apply immediately. Invalid entries are dropped.
func loadTemplates(path string) []template {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var all []template
	if json.Unmarshal(raw, &all) != nil {
		return nil
	}
	var out []template
	seen := map[string]bool{}
	for _, t := range all {
		if len(out) == maxTemplates {
			break
		}
		if !tmplNameRe.MatchString(t.Name) || seen[t.Name] || !agentKindRe.MatchString(t.Agent) || !filepath.IsAbs(t.Repo) || len(t.Args) > 16 {
			continue
		}
		if st, err := os.Stat(filepath.Join(t.Repo, ".git")); err != nil || st == nil {
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	return out
}

func (s *server) dispatchTemplates(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	type pub struct {
		Name  string `json:"name"`
		Agent string `json:"agent"`
		Repo  string `json:"repo"`
	}
	out := []pub{}
	if s.allowDispatch {
		for _, t := range loadTemplates(s.templates()) {
			out = append(out, pub{t.Name, t.Agent, filepath.Base(t.Repo)})
		}
	}
	writeJSON(w, 200, map[string]any{"available": s.allowDispatch, "templates": out})
	return nil
}

func (s *server) templates() string {
	if s.templatesFile != "" {
		return s.templatesFile
	}
	return templatesPath()
}

func (s *server) dispatch(w http.ResponseWriter, r *http.Request, body []byte, d *device) map[string]any {
	if !s.allowDispatch {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "dispatch_disabled"})
		return nil
	}
	var in struct {
		Template string `json:"template"`
		Prompt   string `json:"prompt"`
	}
	if json.Unmarshal(body, &in) != nil || !validPrompt(in.Prompt) || len(in.Prompt) < dispatchMinPrompt {
		writeJSON(w, 400, map[string]string{"error": "bad_prompt"})
		return nil
	}
	var t *template
	for _, c := range loadTemplates(s.templates()) {
		if c.Name == in.Template {
			c := c
			t = &c
		}
	}
	if t == nil {
		writeJSON(w, 404, map[string]string{"error": "unknown_template"})
		return nil
	}

	// One dispatch at a time, and a small hourly cap, so a stolen phone cannot fill the disk with worktrees.
	s.disp.mu.Lock()
	defer s.disp.mu.Unlock()
	now := s.now()
	keep := s.disp.times[:0]
	for _, ts := range s.disp.times {
		if now.Sub(ts) < time.Hour {
			keep = append(keep, ts)
		}
	}
	s.disp.times = keep
	if len(keep) >= maxDispatchPerHr {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "dispatch_limit"})
		return nil
	}
	s.disp.times = append(s.disp.times, now)

	branch := "shepherd/" + now.UTC().Format("20060102-150405")
	fail := func(step string, err error) map[string]any {
		herdrFail(w, err)
		return map[string]any{"template": t.Name, "failed_step": step}
	}
	res, err := s.h.callWithin("worktree.create", map[string]any{"cwd": t.Repo, "branch": branch, "label": t.Name, "focus": false}, 30*time.Second)
	if err != nil {
		return fail("worktree", err)
	}
	var wt struct {
		Workspace struct {
			ID string `json:"workspace_id"`
		} `json:"workspace"`
	}
	json.Unmarshal(res, &wt)
	res, err = s.h.call("pane.list", map[string]any{"workspace_id": wt.Workspace.ID})
	if err != nil {
		return fail("pane", err)
	}
	var panes struct {
		Panes []struct {
			ID string `json:"pane_id"`
		} `json:"panes"`
	}
	json.Unmarshal(res, &panes)
	if wt.Workspace.ID == "" || len(panes.Panes) == 0 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "herdr_unexpected"})
		return map[string]any{"template": t.Name, "failed_step": "pane"}
	}
	pane := panes.Panes[0].ID
	args := t.Args
	if args == nil {
		args = []string{}
	}
	if _, err = s.h.callWithin("agent.start", map[string]any{"name": t.Name, "kind": t.Agent, "pane_id": pane, "args": args, "timeout_ms": dispatchStartMs}, 40*time.Second); err != nil {
		return fail("start", err)
	}
	if _, err = s.h.call("agent.prompt", map[string]any{"target": pane, "text": in.Prompt}); err != nil {
		return fail("prompt", err)
	}
	writeJSON(w, 200, map[string]any{"status": "started", "pane": pane, "branch": branch})
	return map[string]any{"template": t.Name, "pane": pane, "branch": branch, "bytes": len(in.Prompt)}
}
