package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxAutoMinutes = 60
	maxAutoPanes   = 5
	maxAutoCount   = 100
)

type autoEntry struct {
	until    time.Time
	approved int
	lastRev  uint64
}

// autoApprover answers prompts by itself for a limited time, but only ones the classifier calls low risk
// (a single read-only command) and only by choosing the plain "Yes" option. It exists only when the Mac's
// owner started the bridge with --allow-autoapprove; a phone can never enable the capability itself.
type autoApprover struct {
	mu sync.Mutex
	m  map[string]*autoEntry
}

func (a *autoApprover) clear() {
	a.mu.Lock()
	a.m = nil
	a.mu.Unlock()
}

func plainYes(label string) bool {
	l := strings.ToLower(strings.TrimSpace(label))
	l = strings.TrimSpace(strings.TrimSuffix(l, "(y)"))
	return l == "yes"
}

// approvable is the only gate for acting without a human.
func approvable(p *pending) bool {
	return p != nil && p.Kind == "command" && p.Risk != nil && p.Risk.Level == "low" && len(p.Options) > 0 && p.Options[0].Key == "1" && plainYes(p.Options[0].Label)
}

func (s *server) autoApprove(w http.ResponseWriter, r *http.Request, body []byte, d *device) map[string]any {
	if !s.allowAuto {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "autoapprove_disabled"})
		return nil
	}
	var in struct {
		Minutes int `json:"minutes"`
	}
	if json.Unmarshal(body, &in) != nil || in.Minutes < 0 || in.Minutes > maxAutoMinutes {
		writeJSON(w, 400, map[string]string{"error": "bad_minutes"})
		return nil
	}
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	if s.auto.m == nil {
		s.auto.m = map[string]*autoEntry{}
	}
	if in.Minutes == 0 {
		delete(s.auto.m, pane)
		writeJSON(w, 200, map[string]any{"enabled": false})
		return map[string]any{"pane": pane, "minutes": 0}
	}
	if _, on := s.auto.m[pane]; !on && len(s.auto.m) >= maxAutoPanes {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "too_many"})
		return nil
	}
	until := s.now().Add(time.Duration(in.Minutes) * time.Minute)
	s.auto.m[pane] = &autoEntry{until: until}
	writeJSON(w, 200, map[string]any{"enabled": true, "until": until})
	return map[string]any{"pane": pane, "minutes": in.Minutes}
}

func (s *server) autoStatus(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	s.auto.mu.Lock()
	defer s.auto.mu.Unlock()
	e := s.auto.m[pane]
	if !s.allowAuto || e == nil || !s.now().Before(e.until) {
		writeJSON(w, 200, map[string]any{"available": s.allowAuto, "enabled": false})
		return nil
	}
	writeJSON(w, 200, map[string]any{"available": true, "enabled": true, "until": e.until, "approved": e.approved})
	return nil
}

// autoStep looks at every enabled agent once and answers the prompts it is allowed to answer.
func (s *server) autoStep() {
	s.auto.mu.Lock()
	panes := map[string]*autoEntry{}
	for p, e := range s.auto.m {
		if !s.now().Before(e.until) || e.approved >= maxAutoCount {
			delete(s.auto.m, p)
			continue
		}
		panes[p] = e
	}
	s.auto.mu.Unlock()
	if len(panes) == 0 {
		return
	}
	as, err := s.agents()
	if err != nil {
		return
	}
	for _, raw := range as {
		var x struct {
			PaneID string `json:"pane_id"`
			Agent  string `json:"agent"`
			Status string `json:"agent_status"`
		}
		if json.Unmarshal(raw, &x) != nil || x.Agent == "" || x.Status != "blocked" {
			continue
		}
		e := panes[x.PaneID]
		if e == nil {
			continue
		}
		res, err := s.h.read("agent.read", map[string]any{"target": x.PaneID, "source": "recent", "lines": 120, "strip_ansi": true, "format": "text"})
		if err != nil {
			continue
		}
		var out struct {
			Read struct {
				Text     string `json:"text"`
				Revision uint64 `json:"revision"`
			} `json:"read"`
		}
		if json.Unmarshal(res, &out) != nil {
			continue
		}
		p := detectPending(cleanScreen(out.Read.Text))
		s.auto.mu.Lock()
		seen := out.Read.Revision == e.lastRev
		s.auto.mu.Unlock()
		if !approvable(p) || seen {
			continue
		}
		// re-read just before acting so a screen that changed since the check is never answered
		chk, err := s.h.call("agent.read", map[string]any{"target": x.PaneID, "source": "recent", "lines": 1})
		var c struct {
			Read struct {
				Revision uint64 `json:"revision"`
			} `json:"read"`
		}
		if err != nil || json.Unmarshal(chk, &c) != nil || c.Read.Revision != out.Read.Revision {
			continue
		}
		if _, err := s.h.call("agent.send_keys", map[string]any{"target": x.PaneID, "keys": []string{"1"}}); err != nil {
			continue
		}
		s.auto.mu.Lock()
		e.lastRev = out.Read.Revision
		e.approved++
		s.auto.mu.Unlock()
		s.log.Warn("auto_approved", "pane", x.PaneID, "command", clip(p.Command, 120), "risk", p.Risk.Level)
	}
}

func (s *server) autoLoop(every time.Duration) {
	for range time.Tick(every) {
		s.autoStep()
	}
}
