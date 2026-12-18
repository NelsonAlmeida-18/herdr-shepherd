package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxTranscriptFile = 256 << 20
	maxMsgBytes       = 20 << 10
	maxToolBytes      = 240
	maxLine           = 32 << 20
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type chatMsg struct {
	I    int    `json:"i"`
	Role string `json:"role"` // user | assistant | tool
	Text string `json:"text"`
	Ts   string `json:"ts,omitempty"`
}

type tcache struct {
	size int64
	mod  time.Time
	msgs []chatMsg
}

var (
	tmu    sync.Mutex
	tfiles = map[string]*tcache{}
)

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 { // do not cut a UTF-8 rune in half
		n--
	}
	return s[:n] + "…"
}

// transcriptPath finds the on-disk conversation for a session id the herdr agent reported.
func transcriptPath(agent, id string) (string, bool) {
	if !uuidRe.MatchString(id) {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	switch agent {
	case "claude":
		m, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", id+".jsonl"))
		if len(m) > 0 {
			return m[0], true
		}
	case "codex":
		m, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "rollout-*-"+id+".jsonl"))
		if len(m) > 0 {
			return m[0], true
		}
	case "copilot":
		p := filepath.Join(home, ".copilot", "session-state", id, "events.jsonl")
		if _, err := os.Lstat(p); err == nil {
			return p, true
		}
	}
	return "", false
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// toolLine is a one-line summary of a tool call; the arguments themselves are never forwarded in full.
func toolLine(name string, in map[string]any) string {
	for _, k := range []string{"description", "command", "file_path", "path", "pattern", "query", "url"} {
		if v := str(in, k); v != "" {
			return name + ": " + strings.Join(strings.Fields(v), " ")
		}
	}
	return name
}

func parseClaude(line []byte, add func(role, text, ts string)) {
	var d struct {
		Type      string `json:"type"`
		IsMeta    bool   `json:"isMeta"`
		Timestamp string `json:"timestamp"`
		Message   struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &d) != nil || d.IsMeta || (d.Type != "user" && d.Type != "assistant") {
		return
	}
	var s string
	if json.Unmarshal(d.Message.Content, &s) == nil {
		if d.Type == "user" && !strings.HasPrefix(s, "<") { // <command-…>, <system-reminder> and similar are not the user's words
			add("user", s, d.Timestamp)
		}
		return
	}
	var blocks []map[string]any
	if json.Unmarshal(d.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch str(b, "type") {
		case "text":
			if t := str(b, "text"); strings.TrimSpace(t) != "" && !(d.Type == "user" && strings.HasPrefix(t, "<")) {
				add(d.Type, t, d.Timestamp)
			}
		case "tool_use":
			in, _ := b["input"].(map[string]any)
			add("tool", toolLine(str(b, "name"), in), d.Timestamp)
		}
	}
}

func parseCopilot(line []byte, add func(role, text, ts string)) {
	var d struct {
		Type      string         `json:"type"`
		Timestamp string         `json:"timestamp"`
		Data      map[string]any `json:"data"`
	}
	if json.Unmarshal(line, &d) != nil {
		return
	}
	switch d.Type {
	case "user.message":
		add("user", str(d.Data, "content"), d.Timestamp)
	case "assistant.message":
		if t := str(d.Data, "content"); strings.TrimSpace(t) != "" {
			add("assistant", t, d.Timestamp)
		}
	case "tool.execution_start":
		in, _ := d.Data["arguments"].(map[string]any)
		add("tool", toolLine(str(d.Data, "toolName"), in), d.Timestamp)
	}
}

// parseCodex reads Codex CLI rollout files: the user's and the assistant's messages, plus a one-line
// summary per tool call. Reasoning, patches and tool output are skipped.
func parseCodex(line []byte, add func(role, text, ts string)) {
	var d struct {
		Type      string `json:"type"`
		Timestamp string `json:"timestamp"`
		Payload   struct {
			Type      string `json:"type"`
			Message   string `json:"message"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &d) != nil {
		return
	}
	p := d.Payload
	switch {
	case d.Type == "event_msg" && p.Type == "user_message":
		add("user", p.Message, d.Timestamp)
	case d.Type == "event_msg" && p.Type == "agent_message":
		add("assistant", p.Message, d.Timestamp)
	case d.Type == "response_item" && p.Type == "function_call":
		var in map[string]any
		json.Unmarshal([]byte(p.Arguments), &in)
		if c := str(in, "cmd"); c != "" {
			in["command"] = c
		}
		add("tool", toolLine(p.Name, in), d.Timestamp)
	case d.Type == "response_item" && p.Type == "custom_tool_call":
		add("tool", p.Name, d.Timestamp)
	}
}

func loadTranscript(agent, path string) ([]chatMsg, error) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	if fi.Size() > maxTranscriptFile {
		return nil, fmt.Errorf("transcript too large")
	}
	tmu.Lock()
	c := tfiles[path]
	tmu.Unlock()
	if c != nil && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
		return c.msgs, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var msgs []chatMsg
	add := func(role, text, ts string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		limit := maxMsgBytes
		if role == "tool" {
			limit = maxToolBytes
		}
		msgs = append(msgs, chatMsg{I: len(msgs), Role: role, Text: cleanScreen(cut(text, limit)), Ts: ts})
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), maxLine)
	for sc.Scan() {
		switch agent {
		case "claude":
			parseClaude(sc.Bytes(), add)
		case "codex":
			parseCodex(sc.Bytes(), add)
		default:
			parseCopilot(sc.Bytes(), add)
		}
	}
	tmu.Lock()
	if len(tfiles) > 8 {
		tfiles = map[string]*tcache{}
	}
	tfiles[path] = &tcache{fi.Size(), fi.ModTime(), msgs}
	tmu.Unlock()
	return msgs, nil
}

func (s *server) transcript(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	limit := 60
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeJSON(w, 400, map[string]string{"error": "bad_limit"})
			return nil
		}
		limit = n
	}
	as, err := s.agents()
	if err != nil {
		herdrFail(w, err)
		return nil
	}
	var agent, id string
	for _, raw := range as {
		var a struct {
			PaneID  string `json:"pane_id"`
			Agent   string `json:"agent"`
			Session struct {
				Kind  string `json:"kind"`
				Value string `json:"value"`
			} `json:"agent_session"`
		}
		if json.Unmarshal(raw, &a) == nil && a.PaneID == pane && a.Session.Kind == "id" {
			agent, id = a.Agent, a.Session.Value
		}
	}
	path, ok := transcriptPath(agent, id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_transcript"})
		return nil
	}
	msgs, err := loadTranscript(agent, path)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "transcript_unreadable"})
		return nil
	}
	start := max(0, len(msgs)-limit)
	out := msgs[start:]
	if out == nil {
		out = []chatMsg{}
	}
	writeJSON(w, 200, map[string]any{"agent": agent, "total": len(msgs), "has_more": start > 0, "messages": out})
	return map[string]any{"pane": pane, "messages": len(out)}
}
