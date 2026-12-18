package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDispatch(t *testing.T) {
	e := newEnv(t)
	var logs bytes.Buffer
	e.srv.log = slog.New(slog.NewJSONHandler(&logs, nil))
	repo := t.TempDir()
	os.Mkdir(filepath.Join(repo, ".git"), 0o755)
	e.srv.templatesFile = filepath.Join(t.TempDir(), "templates.json")
	tmpl := `[{"name":"fix","repo":"` + repo + `","agent":"claude","args":["--permission-mode","plan"]},
{"name":"rel","repo":"relative/path","agent":"claude"},
{"name":"evil","repo":"` + repo + `","agent":"claude; rm -rf /"},
{"name":"norepo","repo":"/nonexistent/x","agent":"codex"}]`
	os.WriteFile(e.srv.templatesFile, []byte(tmpl), 0o600)
	post := func(body string) (int, string) {
		return e.do(t, "POST", "/v1/dispatch", opts{id: "w", key: e.write, body: body})
	}
	step := func() { e.now = e.now.Add(10 * time.Second) } // refill the write bucket

	if code, body := post(`{"template":"fix","prompt":"hi"}`); code != 403 || !strings.Contains(body, "dispatch_disabled") {
		t.Fatal("must be off by default", code, body)
	}
	code, body := e.do(t, "GET", "/v1/dispatch/templates", opts{id: "r", key: e.read})
	if code != 200 || !strings.Contains(body, `"available":false`) || strings.Contains(body, "fix") {
		t.Fatal(code, body)
	}

	e.srv.allowDispatch = true
	code, body = e.do(t, "GET", "/v1/dispatch/templates", opts{id: "r", key: e.read})
	if code != 200 || !strings.Contains(body, `"name":"fix"`) || strings.Contains(body, "evil") || strings.Contains(body, "rel") || strings.Contains(body, "norepo") || strings.Contains(body, repo) || strings.Contains(body, "permission-mode") {
		t.Fatal("only valid templates, with no full paths or args:", code, body)
	}
	if code, _ = e.do(t, "POST", "/v1/dispatch", opts{id: "r", key: e.read, body: `{"template":"fix","prompt":"hi"}`}); code != 403 {
		t.Fatal("read scope must not dispatch", code)
	}
	for _, bad := range []string{`{"template":"evil","prompt":"hi"}`, `{"template":"../fix","prompt":"hi"}`, `{"template":"fix","prompt":""}`, `{"template":"fix","prompt":"a\u0007b"}`} {
		step()
		if code, _ = post(bad); code == 200 {
			t.Fatal("accepted", bad)
		}
	}
	if strings.Contains(e.fake.sent(), "worktree.create") {
		t.Fatal("rejected requests must not touch herdr")
	}

	step()
	code, body = post(`{"template":"fix","prompt":"fix the login bug","repo":"/etc","kind":"bash"}`)
	if code != 200 || !strings.Contains(body, `"pane":"w9:p1"`) {
		t.Fatal(code, body)
	}
	sent := e.fake.sent()
	for _, want := range []string{`worktree.create {"branch":"shepherd/`, `"cwd":"` + repo + `"`, `agent.start {"args":["--permission-mode","plan"],"kind":"claude","name":"fix","pane_id":"w9:p1"`, `agent.prompt {"target":"w9:p1","text":"fix the login bug"}`} {
		if !strings.Contains(sent, want) {
			t.Fatalf("missing %q in %s", want, sent)
		}
	}
	if strings.Contains(sent, "/etc") || strings.Contains(sent, `"bash"`) {
		t.Fatal("phone-supplied repo/kind must be ignored", sent)
	}
	if !strings.Contains(logs.String(), `"template":"fix"`) || !strings.Contains(logs.String(), `"branch":"shepherd/`) {
		t.Fatal("dispatch must be audited", logs.String())
	}

	for i := 0; i < maxDispatchPerHr; i++ {
		step()
		code, _ = post(`{"template":"fix","prompt":"again"}`)
	}
	if code != 429 {
		t.Fatal("hourly cap", code)
	}
}
