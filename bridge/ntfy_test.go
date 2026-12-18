package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestValidNtfyURL(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://ntfy.sh/0123456789abcdef0123":   true,
		"http://127.0.0.1:8080/0123456789abcdef": true,
		"http://ntfy.sh/0123456789abcdef0123":    false,
		"https://ntfy.sh/short":                  false,
		"https://ntfy.sh/0123456789abcdef?x=1":   false,
		"ntfy.sh/0123456789abcdef":               false,
	} {
		if (validNtfyURL(u) == nil) != ok {
			t.Errorf("%s: want ok=%v", u, ok)
		}
	}
}

func TestAlerter(t *testing.T) {
	status := "working"
	var got []string
	a := &alerter{finished: true,
		list: func() ([]json.RawMessage, error) {
			return []json.RawMessage{json.RawMessage(`{"pane_id":"w1:p1","agent":"claude","agent_status":"` + status + `","cwd":"/Users/x/api-service"}`)}, nil
		},
		post: func(title, msg, prio, click string) { got = append(got, title+"|"+msg+"|"+click) }}
	now := time.Now()
	a.poll(now) // seeds only
	a.poll(now)
	if len(got) != 0 {
		t.Fatalf("alerted without a change: %v", got)
	}
	status = "blocked"
	a.poll(now)
	a.poll(now) // unchanged: no repeat
	if len(got) != 1 || !strings.Contains(got[0], "claude in api-service") || !strings.HasSuffix(got[0], "herdrbridge://agent?p=w1%3Ap1") {
		t.Fatalf("blocked: %v", got)
	}
	idle := time.Second // at the Mac: skipped, then away: sent
	a.idle = func() time.Duration { return idle }
	status = "working"
	a.poll(now)
	status = "blocked"
	a.poll(now)
	if len(got) != 1 {
		t.Fatalf("alerted while present: %v", got)
	}
	idle = time.Hour
	status = "working"
	a.poll(now)
	status = "blocked"
	a.poll(now)
	if len(got) != 2 {
		t.Fatalf("away: %v", got)
	}
	a.idle = nil
	status = "working"
	a.poll(now)
	status = "idle"
	a.poll(now)
	got = got[:1] // keep the original script below unchanged
	status = "working"
	a.poll(now)
	status = "working"
	a.poll(now)
	status = "idle"
	a.poll(now)
	if len(got) != 2 || !strings.HasPrefix(got[1], "Agent finished") {
		t.Fatalf("finished: %v", got)
	}
	for i := 0; i < 30; i++ { // flapping is capped
		status = map[bool]string{true: "blocked", false: "working"}[i%2 == 0]
		a.poll(now)
	}
	if len(got) > 10 {
		t.Fatalf("rate cap: %d", len(got))
	}
}
