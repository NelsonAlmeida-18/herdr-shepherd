package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxNoteLen  = 2000
	maxNotes    = 200
	maxNoteKeys = 100
)

type note struct {
	ID   string `json:"id"`
	Time string `json:"time"`
	Text string `json:"text"`
	From string `json:"from"` // "phone" or "pc"
}

// noteStore keeps free-text notes per agent session, so a person can leave themselves context for later.
// The file is re-read on every use because `herdr-bridge notes` edits it from another process.
type noteStore struct {
	mu   sync.Mutex
	path string // "" keeps it in memory
	mem  map[string][]note
}

func (n *noteStore) load() map[string][]note {
	if n.path == "" {
		if n.mem == nil {
			n.mem = map[string][]note{}
		}
		return n.mem
	}
	m := map[string][]note{}
	if b, err := os.ReadFile(n.path); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (n *noteStore) save(m map[string][]note) error {
	if n.path == "" {
		n.mem = m
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := n.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, n.path)
}

func (n *noteStore) list(key string) []note {
	n.mu.Lock()
	defer n.mu.Unlock()
	if out := n.load()[key]; out != nil {
		return out
	}
	return []note{}
}

var errNoteInvalid = fmt.Errorf("invalid note")

func (n *noteStore) add(key, text, from string, now time.Time) error {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxNoteLen || !utf8.ValidString(text) {
		return errNoteInvalid
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	m := n.load()
	if _, ok := m[key]; !ok && len(m) >= maxNoteKeys {
		return fmt.Errorf("too many sessions with notes")
	}
	if len(m[key]) >= maxNotes {
		return fmt.Errorf("too many notes for this session")
	}
	id := make([]byte, 6)
	rand.Read(id)
	m[key] = append(m[key], note{ID: hex.EncodeToString(id), Time: now.UTC().Format(time.RFC3339), Text: text, From: from})
	return n.save(m)
}

func (n *noteStore) remove(key, id string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	m := n.load()
	keep := m[key][:0:0]
	for _, x := range m[key] {
		if x.ID != id {
			keep = append(keep, x)
		}
	}
	if len(keep) == 0 {
		delete(m, key)
	} else {
		m[key] = keep
	}
	return n.save(m)
}

// noteKey identifies an agent session: herdr's session id when it has one, else the pane.
func (s *server) noteKey(pane string) string {
	as, err := s.agents()
	if err != nil {
		return "pane:" + pane
	}
	return noteKeyFor(as, pane)
}

func noteKeyFor(as []json.RawMessage, pane string) string {
	for _, raw := range as {
		var a struct {
			PaneID  string `json:"pane_id"`
			Session struct {
				Kind  string `json:"kind"`
				Value string `json:"value"`
			} `json:"agent_session"`
		}
		if json.Unmarshal(raw, &a) == nil && a.PaneID == pane && a.Session.Kind == "id" && a.Session.Value != "" {
			return a.Session.Value
		}
	}
	return "pane:" + pane
}

func (s *server) listNotes(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	writeJSON(w, 200, map[string]any{"notes": s.notes.list(s.noteKey(pane))})
	return nil
}

// editNotes adds a note ({"text"}) or deletes one ({"delete": id}) and returns the session's notes.
func (s *server) editNotes(w http.ResponseWriter, r *http.Request, body []byte, _ *device) map[string]any {
	var in struct {
		Text   string `json:"text"`
		Delete string `json:"delete"`
	}
	if json.Unmarshal(body, &in) != nil || (in.Text == "") == (in.Delete == "") {
		writeJSON(w, 400, map[string]string{"error": "bad_note"})
		return nil
	}
	pane, ok := s.resolve(w, r)
	if !ok {
		return nil
	}
	key := s.noteKey(pane)
	var err error
	if in.Delete != "" {
		err = s.notes.remove(key, in.Delete)
	} else {
		err = s.notes.add(key, in.Text, "phone", s.now())
	}
	switch {
	case err == errNoteInvalid:
		writeJSON(w, 400, map[string]string{"error": "bad_note"})
		return nil
	case err != nil:
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "notes_full"})
		return nil
	}
	writeJSON(w, 200, map[string]any{"notes": s.notes.list(key)})
	return map[string]any{"pane": pane, "bytes": len(in.Text), "delete": in.Delete != ""}
}

// notesCmd: `herdr-bridge notes [--pane P]` lists, `notes add --pane P TEXT` and `notes rm --pane P ID` edit.
func notesCmd(args []string) {
	fs := flag.NewFlagSet("notes", flag.ExitOnError)
	pane := fs.String("pane", "", "herdr pane id of the agent, e.g. w2:p1 (default: show every session)")
	sock := fs.String("socket", defaultSocket(), "herdr unix socket")
	verb := "list"
	if len(args) > 0 && (args[0] == "add" || args[0] == "rm" || args[0] == "list") {
		verb, args = args[0], args[1:]
	}
	fs.Parse(args)
	st := &noteStore{path: filepath.Join(configDir(), "notes.json")}
	keyOf := func() string {
		if *pane == "" {
			fmt.Fprintln(os.Stderr, "--pane is required")
			os.Exit(2)
		}
		res, err := herdr{*sock}.call("agent.list", struct{}{})
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		var out struct {
			Agents []json.RawMessage `json:"agents"`
		}
		json.Unmarshal(res, &out)
		return noteKeyFor(out.Agents, *pane)
	}
	switch verb {
	case "add":
		if err := st.add(keyOf(), strings.Join(fs.Args(), " "), "pc", time.Now()); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		fmt.Println("added")
	case "rm":
		if fs.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "usage: notes rm --pane P ID")
			os.Exit(2)
		}
		if err := st.remove(keyOf(), fs.Arg(0)); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		fmt.Println("removed")
	default:
		all := st.load()
		keys := make([]string, 0, len(all))
		if *pane != "" {
			keys = append(keys, keyOf())
		} else {
			for k := range all {
				keys = append(keys, k)
			}
			sort.Strings(keys)
		}
		for _, k := range keys {
			for _, n := range all[k] {
				fmt.Printf("%s  %s  %-5s  %s  %s\n", k, n.Time, n.From, n.ID, strings.ReplaceAll(n.Text, "\n", " ⏎ "))
			}
		}
	}
}
