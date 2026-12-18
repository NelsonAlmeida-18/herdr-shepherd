package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTurnCheckpoints(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = repo
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(args, string(out))
		}
	}
	write := func(p, c string) { os.WriteFile(filepath.Join(repo, p), []byte(c), 0o644) }
	run("init", "-q")
	write("a.txt", "one\n")
	run("add", ".")
	run("commit", "-qm", "init")
	idxBefore, _ := os.ReadFile(filepath.Join(repo, ".git", "index"))

	e := newEnv(t)
	fakeCwd = repo
	t.Cleanup(func() { fakeCwd = "/nonexistent" })
	e.srv.tt = newTurnTracker()
	tt := &e.srv.tt
	obs := func(status string) []paneObs { return []paneObs{{"w1:p1", status, repo}} }

	tt.observe(obs("idle"))
	tt.observe(obs("working")) // turn 1 starts
	write("a.txt", "two\n")
	write("b.txt", "new\n")
	write(".env", "S=1\n")
	tt.observe(obs("blocked")) // a prompt does not end the turn
	tt.observe(obs("working"))
	tt.observe(obs("idle")) // turn 1 ends
	tt.observe(obs("working"))
	tt.observe(obs("idle"))    // empty turn: not recorded
	tt.observe(obs("working")) // turn 2
	write("a.txt", "three\n")
	tt.observe(obs("done"))

	get := func(p string) (int, string) { return e.do(t, "GET", p, opts{id: "r", key: e.read}) }
	code, body := get("/v1/agents/w1:p1/turns")
	if code != 200 || strings.Count(body, `"n":`) != 2 {
		t.Fatal(code, body)
	}
	code, body = get("/v1/agents/w1:p1/turns/1")
	if code != 200 || !strings.Contains(body, "+two") || !strings.Contains(body, "b.txt") {
		t.Fatal(code, body)
	}
	if strings.Contains(body, "S=1") || strings.Contains(body, ".env") {
		t.Fatal("secret leaked into a turn diff")
	}
	code, body = get("/v1/agents/w1:p1/turns/2")
	if code != 200 || !strings.Contains(body, "-two") || !strings.Contains(body, "+three") || strings.Contains(body, "b.txt") {
		t.Fatal("turn 2 must show only its own change:", code, body)
	}
	if code, _ := get("/v1/agents/w1:p1/turns/9"); code != 404 {
		t.Fatal("unknown turn", code)
	}
	if code, _ := get("/v1/agents/w2:p1/turns"); code != 404 {
		t.Fatal("non-agent pane", code)
	}
	idxAfter, _ := os.ReadFile(filepath.Join(repo, ".git", "index"))
	if string(idxBefore) != string(idxAfter) {
		t.Fatal("snapshotting changed the real git index")
	}
}
