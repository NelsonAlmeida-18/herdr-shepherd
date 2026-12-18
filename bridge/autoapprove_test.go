package main

import (
	"strings"
	"testing"
	"time"
)

func cmdScreen(cmd string) string {
	return "Bash command\n  " + cmd + "\n  Do a thing\nDo you want to proceed?\n❯ 1. Yes\n  2. Yes, and don't ask again\n  3. No\n"
}

func TestAutoApprove(t *testing.T) {
	e := newEnv(t)
	t.Cleanup(func() { fakeReadText = "" })
	post := func(body string) (int, string) {
		return e.do(t, "POST", "/v1/agents/w1:p1/autoapprove", opts{id: "w", key: e.write, body: body})
	}
	keysSent := func() int { return strings.Count(e.fake.sent(), "agent.send_keys") }

	if code, b := post(`{"minutes":10}`); code != 403 || !strings.Contains(b, "autoapprove_disabled") {
		t.Fatal("must be refused unless the owner enabled it:", code, b)
	}
	e.srv.allowAuto = true
	if code, _ := post(`{"minutes":999}`); code != 400 {
		t.Fatal("over-long window accepted", code)
	}
	if code, b := post(`{"minutes":10}`); code != 200 {
		t.Fatal(code, b)
	}

	fakeReadText, fakeRev = cmdScreen("rm -rf build"), 10
	e.srv.autoStep()
	if keysSent() != 0 {
		t.Fatal("approved a high-risk command")
	}
	fakeReadText, fakeRev = cmdScreen("make build"), 11
	e.srv.autoStep()
	if keysSent() != 0 {
		t.Fatal("approved an unknown command")
	}
	fakeReadText, fakeRev = "Allow? (y/n)", 12
	e.srv.autoStep()
	if keysSent() != 0 {
		t.Fatal("approved a prompt with no options")
	}
	fakeReadText, fakeRev = cmdScreen("git status"), 13
	e.srv.autoStep()
	if keysSent() != 1 || !strings.Contains(e.fake.sent(), `"keys":["1"]`) {
		t.Fatal("did not approve a read-only command:", e.fake.sent())
	}
	e.srv.autoStep() // same screen revision: never approve twice
	if keysSent() != 1 {
		t.Fatal("approved the same screen twice")
	}
	if _, b := e.do(t, "GET", "/v1/agents/w1:p1/autoapprove", opts{id: "r", key: e.read}); !strings.Contains(b, `"approved":1`) {
		t.Fatal(b)
	}

	e.now = e.now.Add(11 * time.Minute) // window over
	fakeRev = 14
	e.srv.autoStep()
	if keysSent() != 1 {
		t.Fatal("approved after expiry")
	}
	if code, _ := post(`{"minutes":5}`); code != 200 {
		t.Fatal("re-enable")
	}
	if code, _ := post(`{"minutes":0}`); code != 200 {
		t.Fatal("cancel")
	}
	fakeRev = 15
	e.srv.autoStep()
	if keysSent() != 1 {
		t.Fatal("approved after cancel")
	}
	post(`{"minutes":5}`)
	e.do(t, "POST", "/v1/panic", opts{id: "w", key: e.write, body: `{"confirm":"panic"}`})
	if len(e.srv.auto.m) != 0 {
		t.Fatal("panic must clear auto-approve")
	}
}

func TestApprovableIsStrict(t *testing.T) {
	for _, c := range []struct {
		label string
		ok    bool
	}{{"Yes", true}, {"Yes (y)", true}, {"Yes, and don't ask again", false}, {"Yes, allow all edits", false}, {"No", false}} {
		p := &pending{Kind: "command", Risk: &risk{Level: "low"}, Options: []option{{"1", c.label}, {"2", "No"}}}
		if approvable(p) != c.ok {
			t.Errorf("%q: want %v", c.label, c.ok)
		}
	}
	if approvable(&pending{Kind: "edit", Risk: &risk{Level: "low"}, Options: []option{{"1", "Yes"}, {"2", "No"}}}) {
		t.Error("only commands are approvable")
	}
	if approvable(nil) {
		t.Error("nil")
	}
}
