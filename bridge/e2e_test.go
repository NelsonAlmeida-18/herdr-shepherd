package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Integration against a real herdr: HERDR_E2E_SOCK=<socket> with a "claude" agent in w1:p1 printing "Allow? (y/n)".
func TestRealHerdr(t *testing.T) {
	sock := os.Getenv("HERDR_E2E_SOCK")
	if sock == "" {
		t.Skip("HERDR_E2E_SOCK not set")
	}
	e := newEnv(t)
	e.srv.h = herdr{sock}
	e.srv.log = slog.New(slog.NewJSONHandler(io.Discard, nil))

	step := func() { e.now = e.now.Add(2 * time.Second) }
	step()
	code, body := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read})
	if code != 200 || !strings.Contains(body, `"pane_id":"w1:p1"`) {
		t.Fatal(code, body)
	}
	code, body = e.do(t, "GET", "/v1/agents/w1:p1/screen", opts{id: "r", key: e.read})
	var scr struct {
		Text     string
		Revision uint64
	}
	json.Unmarshal([]byte(body), &scr)
	if code != 200 || !strings.Contains(scr.Text, "Allow? (y/n)") {
		t.Fatal(code, body)
	}
	t.Logf("screen rev=%d", scr.Revision)

	step()
	if code, body = e.do(t, "POST", "/v1/agents/w1:p1/keys", opts{id: "w", key: e.write, body: `{"keys":["n"],"revision":999999}`}); code != 409 {
		t.Fatalf("stale not rejected: %d %s", code, body)
	}
	step()
	if code, body = e.do(t, "POST", "/v1/agents/w1:p1/keys", opts{id: "w", key: e.write, body: `{"keys":["y"]}`}); code != 200 {
		t.Fatalf("keys: %d %s", code, body)
	}
	time.Sleep(500 * time.Millisecond)
	step()
	_, body = e.do(t, "GET", "/v1/agents/w1:p1/screen", opts{id: "r", key: e.read})
	if !strings.Contains(body, "got:[y]") {
		t.Fatalf("keypress did not reach the agent: %s", body)
	}
	step()
	if code, _ = e.do(t, "POST", "/v1/agents/w9:p9/keys", opts{id: "w", key: e.write, body: `{"keys":["y"]}`}); code != 404 {
		t.Fatalf("unknown pane: %d", code)
	}

	// SSE through the bridge against real herdr; creating a pane must be relayed and end the stream.
	bin := os.Getenv("HERDR_E2E_BIN")
	if bin == "" {
		return
	}
	step()
	req := e.signedGet(t, "/v1/events", "r", e.read)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(err, resp)
	}
	defer resp.Body.Close()
	time.Sleep(300 * time.Millisecond)
	out, err := exec.Command(bin, "pane", "split", "w1:p1", "--direction", "down").Output()
	if err != nil {
		t.Fatal(err)
	}
	var sp struct {
		Result struct {
			Pane struct {
				PaneID string `json:"pane_id"`
			} `json:"pane"`
		} `json:"result"`
	}
	json.Unmarshal(out, &sp)
	defer exec.Command(bin, "pane", "close", sp.Result.Pane.PaneID).Run()
	done := make(chan string)
	go func() { b, _ := io.ReadAll(resp.Body); done <- string(b) }()
	select {
	case b := <-done:
		if !strings.Contains(b, "pane_created") {
			t.Fatalf("no pane_created relayed: %q", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not end after pane_created")
	}
}
