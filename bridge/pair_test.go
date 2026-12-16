package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func (e *env) offer(t *testing.T, token, scope string, ttl time.Duration) {
	b, _ := json.Marshal(pairing{Hash: hashToken(token), Exp: e.now.Add(ttl).Unix(), Scope: scope})
	if err := os.WriteFile(e.srv.pairingPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (e *env) enroll(t *testing.T, body string) (int, string) {
	resp, err := http.Post(e.ts.URL+"/v1/enroll", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 512)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, sb.String()
}

const tok = "0123456789abcdefghijkl"

func enrollBody(token, rid string, rk *ecdsa.PrivateKey, wid string, wk *ecdsa.PrivateKey) string {
	m := map[string]string{"token": token, "read_id": rid, "read_pub": pubB64(rk)}
	if wk != nil {
		m["write_id"], m["write_pub"] = wid, pubB64(wk)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func newKey() *ecdsa.PrivateKey { k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader); return k }

func TestEnrollHappyPathIsSingleUse(t *testing.T) {
	e := newEnv(t)
	e.offer(t, tok, scopeWrite, time.Minute)
	rk, wk := newKey(), newKey()
	code, body := e.enroll(t, enrollBody(tok, "p-read", rk, "p-write", wk))
	if code != 200 {
		t.Fatalf("enroll: %d %s", code, body)
	}
	if c, _ := e.do(t, "GET", "/v1/agents", opts{id: "p-read", key: rk}); c != 200 {
		t.Fatalf("new read key rejected: %d", c)
	}
	if c, _ := e.do(t, "POST", "/v1/agents/x/keys", opts{id: "p-write", key: wk, body: `{"keys":["enter"]}`}); c == 401 || c == 403 {
		t.Fatalf("new write key not accepted: %d", c)
	}
	if _, err := os.Stat(e.srv.pairingPath); err == nil {
		t.Fatal("pairing offer must be consumed")
	}
	if c, _ := e.enroll(t, enrollBody(tok, "p2-read", newKey(), "", nil)); c != 401 {
		t.Fatalf("token reuse must fail, got %d", c)
	}
}

func TestEnrollRefusals(t *testing.T) {
	e := newEnv(t)
	rk := newKey()
	if c, _ := e.enroll(t, enrollBody(tok, "p-read", rk, "", nil)); c != 401 {
		t.Fatalf("no open pairing must be 401, got %d", c)
	}
	e.offer(t, tok, scopeWrite, time.Minute)
	if c, _ := e.enroll(t, enrollBody("wrong-token-wrong-token", "p-read", rk, "", nil)); c != 401 {
		t.Fatalf("wrong token: %d", c)
	}
	if _, err := os.Stat(e.srv.pairingPath); err != nil {
		t.Fatal("a wrong guess must not burn the real offer")
	}
	e.now = e.now.Add(2 * time.Minute)
	if c, _ := e.enroll(t, enrollBody(tok, "p-read", rk, "", nil)); c != 401 {
		t.Fatalf("expired: %d", c)
	}
	if c, _ := e.enroll(t, "{not json"); c != 400 {
		t.Fatalf("bad json: %d", c)
	}
}

func TestEnrollBurnsTokenOnRejection(t *testing.T) {
	cases := map[string]struct {
		scope, body string
		want        int
	}{
		"read offer refuses write key": {scopeRead, enrollBody(tok, "p-read", newKey(), "p-write", newKey()), 403},
		"id collision":                 {scopeWrite, enrollBody(tok, "r", newKey(), "", nil), 409},
		"bad id":                       {scopeWrite, enrollBody(tok, "../etc", newKey(), "", nil), 400},
		"bad key":                      {scopeWrite, `{"token":"` + tok + `","read_id":"p-read","read_pub":"AAAA"}`, 400},
		"same id twice":                {scopeWrite, enrollBody(tok, "p-read", newKey(), "p-read", newKey()), 400},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.offer(t, tok, c.scope, time.Minute)
			if code, body := e.enroll(t, c.body); code != c.want {
				t.Fatalf("got %d %s, want %d", code, body, c.want)
			}
			if _, err := os.Stat(e.srv.pairingPath); err == nil {
				t.Fatal("offer must be burned after a valid token was presented")
			}
			if ds, _ := loadDevices(e.devFile); len(ds) != 2 {
				t.Fatalf("devices must be unchanged, got %d", len(ds))
			}
		})
	}
}

func TestEnrollReadOnlyOffer(t *testing.T) {
	e := newEnv(t)
	e.offer(t, tok, scopeRead, time.Minute)
	if c, b := e.enroll(t, enrollBody(tok, "p-read", newKey(), "", nil)); c != 200 {
		t.Fatalf("%d %s", c, b)
	}
}
