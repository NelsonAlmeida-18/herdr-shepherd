package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type bucket struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func newBucket(rate, burst float64) *bucket { return &bucket{tokens: burst, rate: rate, burst: burst} }

func (b *bucket) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.last.IsZero() {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

type server struct {
	h        herdr
	devices  *deviceStore
	nonces   nonceCache
	log      *slog.Logger
	now      func() time.Time
	sseCount atomic.Int32
	authFail *bucket // global brake on unauthenticated junk
	mu       sync.Mutex
	reads    map[string]*bucket
	writes   map[string]*bucket

	noTerminals bool // hide read-only plain panes (shells, editors)

	pairingPath   string
	auditPath     string
	enrollMu      sync.Mutex
	enrollRate    *bucket
	reviews       reviewStore
	notes         noteStore
	gh            func(dir string, args ...string) ([]byte, error) // nil runs the real gh
	mergeC        mergeCache
	tt            turnTracker
	uploadDir     string
	allowAuto     bool
	auto          autoApprover
	allowDispatch bool
	bt            *btLid
	lb            *lowBat
	lastReq       atomic.Int64 // unix nanos of the last signed phone request
	btAvailable   bool
	settingsPath  string
	templatesFile string
	disp          dispatcher
}

const (
	maxBody    = 16 << 10
	maxSSE     = 4
	maxLines   = 2000
	sseMaxLife = time.Hour
)

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/enroll", s.enroll)
	mux.HandleFunc("GET /v1/agents", s.guard(scopeRead, s.listAgents))
	mux.HandleFunc("GET /v1/agents/{target}/screen", s.guard(scopeRead, s.screen))
	mux.HandleFunc("GET /v1/agents/{target}/transcript", s.guard(scopeRead, s.transcript))
	mux.HandleFunc("GET /v1/agents/{target}/changes", s.guard(scopeRead, s.changes))
	mux.HandleFunc("GET /v1/agents/{target}/file", s.guard(scopeRead, s.file))
	mux.HandleFunc("GET /v1/agents/{target}/turns", s.guard(scopeRead, s.listTurns))
	mux.HandleFunc("GET /v1/agents/{target}/turns/{n}", s.guard(scopeRead, s.turnDiff))
	mux.HandleFunc("GET /v1/agents/{target}/merge", s.guard(scopeRead, s.merge))
	mux.HandleFunc("POST /v1/agents/{target}/viewed", s.guard(scopeWrite, s.markViewed))
	mux.HandleFunc("GET /v1/agents/{target}/notes", s.guard(scopeRead, s.listNotes))
	mux.HandleFunc("POST /v1/agents/{target}/notes", s.guard(scopeWrite, s.editNotes))
	mux.HandleFunc("GET /v1/terminals", s.guard(scopeRead, s.listTerminals))
	mux.HandleFunc("GET /v1/terminals/{target}/screen", s.guard(scopeRead, s.terminalScreen))
	mux.HandleFunc("GET /v1/events", s.guard(scopeRead, s.events))
	mux.HandleFunc("POST /v1/agents/{target}/upload", s.guardN(scopeWrite, maxUpload+1024, s.upload))
	mux.HandleFunc("POST /v1/agents/{target}/autoapprove", s.guard(scopeWrite, s.autoApprove))
	mux.HandleFunc("GET /v1/agents/{target}/autoapprove", s.guard(scopeRead, s.autoStatus))
	mux.HandleFunc("GET /v1/settings", s.guard(scopeRead, s.getSettings))
	mux.HandleFunc("POST /v1/settings", s.guard(scopeWrite, s.setSettings))
	mux.HandleFunc("GET /v1/dispatch/templates", s.guard(scopeRead, s.dispatchTemplates))
	mux.HandleFunc("POST /v1/dispatch", s.guard(scopeWrite, s.dispatch))
	mux.HandleFunc("POST /v1/agents/{target}/prompt", s.guard(scopeWrite, s.prompt))
	mux.HandleFunc("POST /v1/agents/{target}/keys", s.guard(scopeWrite, s.keys))
	mux.HandleFunc("GET /v1/devices", s.guard(scopeRead, s.listDevices))
	mux.HandleFunc("DELETE /v1/devices/{target}", s.guard(scopeWrite, s.revokeDevice))
	mux.HandleFunc("GET /v1/audit", s.guard(scopeRead, s.audit))
	mux.HandleFunc("POST /v1/panic", s.guard(scopeWrite, s.panic))
	return mux
}

type handler func(w http.ResponseWriter, r *http.Request, body []byte, d *device) (audit map[string]any)

func (s *server) limiter(m map[string]*bucket, id string, rate, burst float64) *bucket {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m[id] == nil {
		m[id] = newBucket(rate, burst)
	}
	return m[id]
}

func (s *server) guard(need string, h handler) http.HandlerFunc { return s.guardN(need, maxBody, h) }

// guardN is guard with a per-route request body limit. The body is read in full before authentication
// because the signature covers its hash.
func (s *server) guardN(need string, limit int64, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		now := s.now()
		if limit > maxBody { // don't buffer megabytes for a caller that can't be a write-scoped device
			if d := s.devices.get(r.Header.Get("X-Key-Id")); d == nil || d.Scope != scopeWrite {
				if !s.authFail.allow(now) {
					http.Error(w, "slow down", http.StatusTooManyRequests)
					return
				}
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if err != nil {
			http.Error(w, "bad request", http.StatusRequestEntityTooLarge)
			return
		}
		d, err := authenticate(r, body, s.devices, &s.nonces, now)
		if err != nil {
			if !s.authFail.allow(now) {
				http.Error(w, "slow down", http.StatusTooManyRequests)
				return
			}
			s.log.Warn("auth_failed", "remote", r.RemoteAddr, "path", r.URL.Path, "key", clip(r.Header.Get("X-Key-Id"), 64))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.lastReq.Store(now.UnixNano())
		if need == scopeWrite && d.Scope != scopeWrite {
			s.log.Warn("forbidden", "key", d.ID, "path", r.URL.Path)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !s.limiter(s.reads, d.ID, 10, 30).allow(now) ||
			(need == scopeWrite && !s.limiter(s.writes, d.ID, 1, 5).allow(now)) {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		sw := &statusWriter{ResponseWriter: w, code: 200}
		extra := h(sw, r, body, d)
		attrs := []any{"key", d.ID, "remote", r.RemoteAddr, "method", r.Method, "path", r.URL.Path, "status", sw.code}
		for k, v := range extra {
			attrs = append(attrs, k, v)
		}
		s.log.Info("request", attrs...)
	}
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func herdrFail(w http.ResponseWriter, err error) {
	var he *herdrErr
	if errors.As(err, &he) {
		slog.Warn("herdr_error", "code", he.Code)
		code := http.StatusBadGateway
		if he.Code == "agent_blocked" {
			code = http.StatusConflict
		}
		writeJSON(w, code, map[string]string{"error": he.Code})
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "herdr_unreachable"})
}

type agent struct {
	PaneID string `json:"pane_id"`
	Agent  string `json:"agent"`
}

func (s *server) agents() ([]json.RawMessage, error) {
	res, err := s.h.call("agent.list", struct{}{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Agents []json.RawMessage `json:"agents"`
	}
	return out.Agents, json.Unmarshal(res, &out)
}

func (s *server) listAgents(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	as, err := s.agents()
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	if as == nil {
		as = []json.RawMessage{}
	}
	writeJSON(w, 200, map[string]any{"agents": as})
	return nil
}

// resolve accepts only a pane_id that currently hosts a detected agent, so plain shell panes are unreachable.
func (s *server) resolve(w http.ResponseWriter, r *http.Request) (string, bool) {
	target := r.PathValue("target")
	as, err := s.agents()
	if err != nil {
		herdrFail(w, err)
		return "", false
	}
	for _, raw := range as {
		var a agent
		if json.Unmarshal(raw, &a) == nil && a.PaneID == target && a.Agent != "" {
			return target, true
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_agent"})
	return "", false
}

// fresh rejects an action when the screen changed since the revision the user looked at.
func (s *server) fresh(w http.ResponseWriter, pane string, want *uint64) bool {
	if want == nil {
		return true
	}
	res, err := s.h.call("agent.read", map[string]any{"target": pane, "source": "recent", "lines": 1})
	if err != nil {
		herdrFail(w, err)
		return false
	}
	var out struct {
		Read struct {
			Revision uint64 `json:"revision"`
		} `json:"read"`
	}
	if json.Unmarshal(res, &out) != nil || out.Read.Revision != *want {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "stale_screen"})
		return false
	}
	return true
}

func (s *server) screen(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	return s.readScreen(w, r, "agent.read", "target", pane)
}

// readScreen serves redacted terminal text; shared by agents and read-only terminals.
func (s *server) readScreen(w http.ResponseWriter, r *http.Request, method, key, pane string) map[string]any {
	lines := 120
	if v := r.URL.Query().Get("lines"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLines {
			writeJSON(w, 400, map[string]string{"error": "bad_lines"})
			return nil
		}
		lines = n
	}
	res, err := s.h.read(method, map[string]any{key: pane, "source": "recent", "lines": lines, "strip_ansi": true, "format": "text"})
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	var out struct {
		Read struct {
			Text      string `json:"text"`
			Truncated bool   `json:"truncated"`
			Revision  uint64 `json:"revision"`
		} `json:"read"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		herdrFail(w, err)
		return nil
	}
	text := cleanScreen(out.Read.Text)
	resp := map[string]any{"pane_id": pane, "text": text, "truncated": out.Read.Truncated, "revision": out.Read.Revision}
	if method == "agent.read" {
		if p := detectPending(text); p != nil {
			resp["prompt"] = p
		}
	}
	writeJSON(w, 200, resp)
	return map[string]any{"pane": pane, "lines": lines}
}

type terminal struct {
	PaneID string `json:"pane_id"`
	Agent  string `json:"agent"`
	Cwd    string `json:"cwd"`
	Title  string `json:"terminal_title_stripped"`
}

// terminals lists panes that host no agent. They are read-only: there is no keys or prompt route for them.
func (s *server) terminals() ([]terminal, error) {
	if s.noTerminals {
		return nil, nil
	}
	res, err := s.h.call("pane.list", struct{}{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Panes []terminal `json:"panes"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, err
	}
	var ts []terminal
	for _, p := range out.Panes {
		if p.Agent == "" && p.PaneID != "" {
			ts = append(ts, p)
		}
	}
	return ts, nil
}

func (s *server) listTerminals(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	ts, err := s.terminals()
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	if ts == nil {
		ts = []terminal{}
	}
	out := make([]map[string]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, map[string]string{"pane_id": t.PaneID, "cwd": t.Cwd, "title": cleanScreen(t.Title)})
	}
	writeJSON(w, 200, map[string]any{"terminals": out})
	return nil
}

func (s *server) terminalScreen(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	ts, err := s.terminals()
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	target := r.PathValue("target")
	for _, t := range ts {
		if t.PaneID == target {
			return s.readScreen(w, r, "pane.read", "pane_id", target)
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_terminal"})
	return nil
}

func (s *server) prompt(w http.ResponseWriter, r *http.Request, body []byte, _ *device) map[string]any {
	var in struct {
		Text     string  `json:"text"`
		Revision *uint64 `json:"revision"`
	}
	if json.Unmarshal(body, &in) != nil || !validPrompt(in.Text) {
		writeJSON(w, 400, map[string]string{"error": "bad_text"})
		return nil
	}
	pane, ok := s.resolve(w, r)
	if !ok || !s.fresh(w, pane, in.Revision) {
		return nil
	}
	if _, err := s.h.call("agent.prompt", map[string]any{"target": pane, "text": in.Text}); err != nil {
		herdrFail(w, err)
		return nil
	}
	writeJSON(w, 200, map[string]string{"status": "sent"})
	sum := sha256.Sum256([]byte(in.Text))
	return map[string]any{"pane": pane, "bytes": len(in.Text), "sha256_8": hex.EncodeToString(sum[:4])}
}

func (s *server) keys(w http.ResponseWriter, r *http.Request, body []byte, _ *device) map[string]any {
	var in struct {
		Keys     []string `json:"keys"`
		Revision *uint64  `json:"revision"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.Keys) == 0 || len(in.Keys) > 8 {
		writeJSON(w, 400, map[string]string{"error": "bad_keys"})
		return nil
	}
	for _, k := range in.Keys {
		if !allowedKeys[k] {
			writeJSON(w, 400, map[string]string{"error": "key_not_allowed"})
			return nil
		}
	}
	pane, ok := s.resolve(w, r)
	if !ok || !s.fresh(w, pane, in.Revision) {
		return nil
	}
	if _, err := s.h.call("agent.send_keys", map[string]any{"target": pane, "keys": in.Keys}); err != nil {
		herdrFail(w, err)
		return nil
	}
	writeJSON(w, 200, map[string]string{"status": "sent"})
	return map[string]any{"pane": pane, "keys": in.Keys}
}

// events relays agent lifecycle events as SSE. Clients refetch /v1/agents on any event.
func (s *server) events(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	if s.sseCount.Add(1) > maxSSE {
		s.sseCount.Add(-1)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "too_many_streams"})
		return nil
	}
	defer s.sseCount.Add(-1)
	// herdr requires a pane_id for status events, so subscribe per agent pane. A new agent or pane
	// ends the stream (after the event is relayed) and the client reconnects to pick up the new set.
	as, err := s.agents()
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	subs := []map[string]string{{"type": "pane.agent_detected"}, {"type": "pane.created"}, {"type": "pane.closed"}, {"type": "pane.updated"}}
	for _, raw := range as {
		var a agent
		if json.Unmarshal(raw, &a) == nil && a.PaneID != "" && len(subs) < 64 {
			subs = append(subs, map[string]string{"type": "pane.agent_status_changed", "pane_id": a.PaneID})
		}
	}
	c, rd, err := s.h.dial("events.subscribe", map[string]any{"subscriptions": subs}, 10*time.Second)
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	defer c.Close()
	ack, err := readLine(rd)
	if err == nil {
		_, err = parseEnvelope(ack)
	}
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	c.SetDeadline(time.Time{})
	lines := make(chan []byte)
	go func() {
		defer close(lines)
		for {
			l, err := readLine(rd)
			if err != nil {
				return
			}
			select {
			case lines <- l:
			case <-r.Context().Done():
				return
			}
		}
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	rc := http.NewResponseController(w)
	flush := func() { rc.Flush() }
	if _, err := io.WriteString(w, ": ok\n\n"); err != nil {
		return nil
	}
	flush()
	beat, life := time.NewTicker(20*time.Second), time.NewTimer(sseMaxLife)
	defer beat.Stop()
	defer life.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-life.C: // forces re-auth so revoked devices drop off
			return nil
		case <-beat.C:
			rc.SetWriteDeadline(time.Now().Add(15 * time.Second)) // a stalled reader can't pin a stream slot
			io.WriteString(w, ": hb\n\n")
		case l, ok := <-lines:
			if !ok {
				return nil
			}
			if bytes.ContainsAny(l, "\r\n") {
				continue
			}
			rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
			w.Write(append(append([]byte("data: "), l...), '\n', '\n'))
			var ev struct {
				Event string `json:"event"`
			}
			if json.Unmarshal(l, &ev) == nil && (ev.Event == "pane_created" || ev.Event == "pane_agent_detected") {
				flush()
				return nil
			}
		}
		flush()
	}
}

// checkBind refuses listen addresses that would expose the bridge beyond loopback or a tailnet.
func checkBind(addr string, force bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return errors.New("bind address must be an IP literal")
	}
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	_, ts6, _ := net.ParseCIDR("fd7a:115c:a1e0::/48")
	if ip.IsLoopback() || cgnat.Contains(ip) || ts6.Contains(ip) || force {
		return nil
	}
	return errors.New("refusing to bind " + host + ": only loopback or Tailscale addresses (use --unsafe-bind to override)")
}

func clip(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "")
	}
	return s
}
