package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// presentWithin is how recently you must have touched the Mac's keyboard or mouse for an alert to be skipped.
const presentWithin = 60 * time.Second

var hidIdle = regexp.MustCompile(`"HIDIdleTime" = (\d+)`)

// macIdle returns how long the Mac has had no keyboard/mouse input; a huge value when unknown, so alerts are never lost.
func macIdle() time.Duration {
	if runtime.GOOS != "darwin" {
		return 24 * time.Hour
	}
	out, err := exec.Command("ioreg", "-c", "IOHIDSystem", "-d", "4").Output()
	if m := hidIdle.FindSubmatch(out); err == nil && m != nil {
		if ns, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil {
			return time.Duration(ns)
		}
	}
	return 24 * time.Hour
}

// validNtfyURL requires https (http only for loopback tests) and a long, unguessable topic:
// on a public ntfy server the topic is the only secret.
func validNtfyURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.RawQuery != "" {
		return fmt.Errorf("--ntfy must be a plain URL like https://ntfy.sh/<topic>")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) {
		return fmt.Errorf("--ntfy must use https")
	}
	if len(path.Base(u.Path)) < 16 {
		return fmt.Errorf("--ntfy topic must be at least 16 characters (e.g. `openssl rand -hex 12`)")
	}
	return nil
}

type alerter struct {
	topic    string
	finished bool
	list     func() ([]json.RawMessage, error)
	post     func(title, msg, prio, click string)
	idle     func() time.Duration // nil: never treat the user as present
	seen     map[string]string
	sent     []time.Time
}

// poll compares agent statuses with the previous poll. Payloads carry only the agent name and project
// folder, never screen content. The first poll just records state, so a restart doesn't alert.
func (a *alerter) poll(now time.Time) {
	as, err := a.list()
	if err != nil {
		return
	}
	first := a.seen == nil
	next := map[string]string{}
	for _, raw := range as {
		var x struct {
			PaneID string `json:"pane_id"`
			Agent  string `json:"agent"`
			Status string `json:"agent_status"`
			Cwd    string `json:"cwd"`
		}
		if json.Unmarshal(raw, &x) != nil || x.PaneID == "" {
			continue
		}
		next[x.PaneID] = x.Status
		prev, known := a.seen[x.PaneID]
		if first || !known || prev == x.Status {
			continue
		}
		who := strings.TrimSpace(x.Agent + " in " + clipText(path.Base(x.Cwd), 40))
		click := "herdrbridge://agent?p=" + url.QueryEscape(x.PaneID) // opens the agent; nothing is answered from the notification
		switch {
		case x.Status == "blocked":
			a.send(now, "Agent needs you", who+" is waiting for your answer", "high", click)
		case a.finished && prev == "working" && (x.Status == "idle" || x.Status == "done"):
			a.send(now, "Agent finished", who+" finished", "default", click)
		}
	}
	a.seen = next
}

func clipText(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "")
	}
	return s
}

// send caps alerts at 10 per minute so a flapping agent can't spam the phone.
func (a *alerter) send(now time.Time, title, msg, prio, click string) {
	if a.idle != nil && a.idle() < presentWithin {
		return // you are at the Mac and can see it
	}
	keep := a.sent[:0]
	for _, t := range a.sent {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	a.sent = keep
	if len(a.sent) >= 10 {
		return
	}
	a.sent = append(a.sent, now)
	a.post(title, msg, prio, click)
}

func httpPost(topic string) func(title, msg, prio, click string) {
	c := &http.Client{Timeout: 10 * time.Second}
	return func(title, msg, prio, click string) {
		req, err := http.NewRequest("POST", topic, strings.NewReader(msg))
		if err != nil {
			return
		}
		req.Header.Set("Title", title)
		req.Header.Set("Priority", prio)
		req.Header.Set("Tags", "robot")
		req.Header.Set("Click", click)
		if resp, err := c.Do(req); err == nil {
			resp.Body.Close()
		}
	}
}

func (s *server) watch(topic string, finished, always bool, every time.Duration) {
	a := &alerter{topic: topic, finished: finished, list: s.agents, post: httpPost(topic)}
	if !always {
		a.idle = macIdle
	}
	for range time.Tick(every) {
		a.poll(s.now())
	}
}
