package main

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHerdr speaks the herdr NDJSON protocol for the methods the bridge uses.
type fakeHerdr struct {
	mu     sync.Mutex
	calls  []string
	events chan string
}

func startFake(t *testing.T) (string, *fakeHerdr) {
	dir, _ := os.MkdirTemp("/tmp", "hb")
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "h.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(sock, 0o600)
	f := &fakeHerdr{events: make(chan string, 4)}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return sock, f
}

func (f *fakeHerdr) serve(c net.Conn) {
	defer c.Close()
	line, _ := bufio.NewReader(c).ReadBytes('\n')
	var req struct {
		ID     string          `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	json.Unmarshal(line, &req)
	f.mu.Lock()
	f.calls = append(f.calls, req.Method+" "+string(req.Params))
	f.mu.Unlock()
	reply := func(result string) { fmt.Fprintf(c, `{"id":%q,"result":%s}`+"\n", req.ID, result) }
	switch req.Method {
	case "agent.list":
		reply(`{"type":"agent_list","agents":[{"pane_id":"w1:p1","cwd":` + strconv.Quote(fakeCwd) + `,"agent":` + strconv.Quote(fakeAgent) + `,"agent_session":{"kind":"id","value":` + strconv.Quote(fakeSession) + `},"agent_status":"blocked","workspace_id":"w1","tab_id":"w1:t1","terminal_id":"t1","focused":true,"revision":1},{"pane_id":"w1:p2","agent":null,"agent_status":"unknown","workspace_id":"w1","tab_id":"w1:t1","terminal_id":"t2","focused":false,"revision":1}]}`)
	case "agent.read":
		if fakeNotIdle && strings.Contains(string(req.Params), `"recent"`) {
			fmt.Fprintf(c, `{"id":%q,"error":{"code":"agent_not_idle","message":"agent is not idle"}}`+"\n", req.ID)
			return
		}
		if fakeReadText != "" {
			reply(`{"type":"pane_read","read":{"pane_id":"w1:p1","text":` + string(mustJSON(fakeReadText)) + `,"revision":` + strconv.Itoa(fakeRev) + `}}`)
			return
		}
		reply(`{"type":"pane_read","read":{"pane_id":"w1:p1","workspace_id":"w1","tab_id":"w1:t1","source":"recent","format":"text","text":"\u001b[31mhello\u001b[0m \u001b]0;evil\u0007 key sk-abcdefghijklmnopqrstuvwx\r\nAllow? (y/n)","revision":7,"truncated":false}}`)
	case "worktree.create":
		reply(`{"type":"worktree_created","workspace":{"workspace_id":"w9"},"worktree":{"path":"/x"}}`)
	case "agent.start":
		reply(`{"type":"agent_started","agent":{"pane_id":"w9:p1"},"argv":["claude"]}`)
	case "pane.list":
		if strings.Contains(string(req.Params), "w9") {
			reply(`{"type":"pane_list","panes":[{"pane_id":"w9:p1"}]}`)
			return
		}
		reply(`{"type":"pane_list","panes":[{"pane_id":"w1:p1","agent":"claude","cwd":"/a","terminal_title_stripped":"agent"},{"pane_id":"w2:p1","cwd":"/home/u","terminal_title_stripped":"zsh \u001b[31m"}]}`)
	case "pane.read":
		reply(`{"type":"pane_read","read":{"pane_id":"w2:p1","text":"$ ls\r\nexport TOKEN=sk-abcdefghijklmnopqrstuvwx","revision":0,"truncated":true}}`)
	case "agent.prompt", "agent.send_keys":
		reply(`{"type":"ok"}`)
	case "events.subscribe":
		// mirrors real herdr: status subscriptions require a pane_id
		var p struct {
			Subscriptions []map[string]string `json:"subscriptions"`
		}
		json.Unmarshal(req.Params, &p)
		for _, sub := range p.Subscriptions {
			if sub["type"] == "pane.agent_status_changed" && sub["pane_id"] == "" {
				fmt.Fprintf(c, `{"id":%q,"error":{"code":"invalid_request","message":"missing field pane_id"}}`+"\n", req.ID)
				return
			}
		}
		reply(`{"type":"subscription_started"}`)
		for e := range f.events {
			fmt.Fprintln(c, e)
		}
	default:
		fmt.Fprintf(c, `{"id":%q,"error":{"code":"unknown_method","message":"x"}}`+"\n", req.ID)
	}
}

func (f *fakeHerdr) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

type env struct {
	ts      *httptest.Server
	srv     *server
	fake    *fakeHerdr
	read    *ecdsa.PrivateKey
	write   *ecdsa.PrivateKey
	devFile string
	now     time.Time
}

func pubB64(k *ecdsa.PrivateKey) string {
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return base64.StdEncoding.EncodeToString(der)
}

func newEnv(t *testing.T) *env {
	sock, fake := startFake(t)
	e := &env{fake: fake, now: time.Now()}
	e.read, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	e.write, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	e.devFile = filepath.Join(t.TempDir(), "devices.json")
	e.writeDevices(t, []device{{ID: "r", Scope: "read", Pub: pubB64(e.read)}, {ID: "w", Scope: "write", Pub: pubB64(e.write)}})
	e.srv = &server{h: herdr{sock}, devices: &deviceStore{path: e.devFile}, now: func() time.Time { return e.now },
		log: slog.New(slog.NewJSONHandler(io.Discard, nil)), authFail: newBucket(100, 100), reads: map[string]*bucket{}, writes: map[string]*bucket{},
		auditPath: filepath.Join(filepath.Dir(e.devFile), "audit.log"), pairingPath: filepath.Join(filepath.Dir(e.devFile), "pairing.json"), enrollRate: newBucket(100, 100)}
	e.ts = httptest.NewServer(e.srv.routes())
	t.Cleanup(e.ts.Close)
	return e
}

func (e *env) writeDevices(t *testing.T, ds []device) {
	b, _ := json.Marshal(ds)
	os.WriteFile(e.devFile, b, 0o600)
	future := time.Now().Add(time.Duration(len(ds)+1) * time.Hour) // force mtime change
	os.Chtimes(e.devFile, future, future)
}

type opts struct {
	id       string
	key      *ecdsa.PrivateKey
	ts       time.Time
	nonce    string
	body     string // body sent; signature always covers signBody if set
	signBody *string
}

func (e *env) do(t *testing.T, method, path string, o opts) (int, string) {
	if o.nonce == "" {
		o.nonce = fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	if o.ts.IsZero() {
		o.ts = e.now
	}
	signed := o.body
	if o.signBody != nil {
		signed = *o.signBody
	}
	ts := fmt.Sprint(o.ts.Unix())
	d := sha256.Sum256(signingString(method, path, ts, o.nonce, []byte(signed)))
	sig, _ := ecdsa.SignASN1(rand.Reader, o.key, d[:])
	req, _ := http.NewRequest(method, e.ts.URL+path, strings.NewReader(o.body))
	req.Header.Set("X-Key-Id", o.id)
	req.Header.Set("X-Ts", ts)
	req.Header.Set("X-Nonce", o.nonce)
	req.Header.Set("X-Sig", base64.StdEncoding.EncodeToString(sig))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

var (
	fakeReadText string
	fakeNotIdle  bool
	fakeRev      = 7
	fakeCwd      = "/nonexistent"
	fakeAgent    = "claude"
	fakeSession  = "26e38f6d-6647-4f46-8a6d-fd3c17a795e8"
)

func TestReadAndSanitize(t *testing.T) {
	e := newEnv(t)
	code, body := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read})
	if code != 200 || !strings.Contains(body, "w1:p1") {
		t.Fatal(code, body)
	}
	code, body = e.do(t, "GET", "/v1/agents/w1:p1/screen?lines=50", opts{id: "r", key: e.read})
	if code != 200 {
		t.Fatal(code, body)
	}
	var out struct{ Text string }
	json.Unmarshal([]byte(body), &out)
	if out.Text != "hello  key [redacted]\nAllow? (y/n)" {
		t.Fatalf("unsanitized: %q", out.Text)
	}
}

func TestScreenFallsBackWhenAgentNotIdle(t *testing.T) {
	e := newEnv(t)
	fakeNotIdle = true
	t.Cleanup(func() { fakeNotIdle = false })
	code, body := e.do(t, "GET", "/v1/agents/w1:p1/screen", opts{id: "r", key: e.read})
	if code != 200 || !strings.Contains(body, "Allow?") {
		t.Fatal(code, body)
	}
}

func TestNotes(t *testing.T) {
	e := newEnv(t)
	post := func(body string) (int, string) {
		e.now = e.now.Add(2 * time.Second)
		return e.do(t, "POST", "/v1/agents/w1:p1/notes", opts{id: "w", key: e.write, body: body})
	}
	if code, body := post(`{"text":"  remember the flaky test  "}`); code != 200 || !strings.Contains(body, `"text":"remember the flaky test"`) || !strings.Contains(body, `"from":"phone"`) {
		t.Fatal(code, body)
	}
	for _, bad := range []string{`{}`, `{"text":"x","delete":"y"}`, `{"text":"   "}`, `{"text":"` + strings.Repeat("a", maxNoteLen+1) + `"}`} {
		if code, _ := post(bad); code != 400 {
			t.Fatalf("%.30s: %d", bad, code)
		}
	}
	if code, _ := e.do(t, "POST", "/v1/agents/w1:p1/notes", opts{id: "r", key: e.read, body: `{"text":"x"}`}); code != 403 {
		t.Fatal("read key wrote a note", code)
	}
	if code, _ := e.do(t, "POST", "/v1/agents/w9:p9/notes", opts{id: "w", key: e.write, body: `{"text":"x"}`}); code != 404 {
		t.Fatal("note on a non-agent pane", code)
	}
	_, body := e.do(t, "GET", "/v1/agents/w1:p1/notes", opts{id: "r", key: e.read})
	var got struct{ Notes []note }
	json.Unmarshal([]byte(body), &got)
	if len(got.Notes) != 1 {
		t.Fatal(body)
	}
	if code, body := post(`{"delete":"` + got.Notes[0].ID + `"}`); code != 200 || strings.Contains(body, "flaky") {
		t.Fatal(code, body)
	}
}

func TestNoteStorePersistsAcrossProcesses(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notes.json")
	a, b := &noteStore{path: p}, &noteStore{path: p}
	if err := a.add("k", "from the pc", "pc", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := b.list("k"); len(got) != 1 || got[0].From != "pc" {
		t.Fatal(got)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
}

func TestTerminalsAreReadOnly(t *testing.T) {
	e := newEnv(t)
	code, body := e.do(t, "GET", "/v1/terminals", opts{id: "r", key: e.read})
	if code != 200 || !strings.Contains(body, "w2:p1") || strings.Contains(body, "w1:p1") {
		t.Fatal("agent panes must not be listed as terminals", code, body)
	}
	code, body = e.do(t, "GET", "/v1/terminals/w2:p1/screen?lines=2000", opts{id: "r", key: e.read})
	if code != 200 || strings.Contains(body, "sk-abc") || !strings.Contains(body, "$ ls") {
		t.Fatal("redaction", code, body)
	}
	for _, p := range []string{"/v1/terminals/w1:p1/screen", "/v1/terminals/nope/screen"} {
		if code, _ := e.do(t, "GET", p, opts{id: "r", key: e.read}); code != 404 {
			t.Fatal(p, code)
		}
	}
	if code, _ := e.do(t, "GET", "/v1/terminals/w2:p1/screen?lines=2001", opts{id: "r", key: e.read}); code != 400 {
		t.Fatal("lines cap", code)
	}
	for _, p := range []string{"/v1/terminals/w2:p1/keys", "/v1/terminals/w2:p1/prompt", "/v1/agents/w2:p1/keys"} {
		body := `{"keys":["enter"],"text":"x"}`
		if code, _ := e.do(t, "POST", p, opts{id: "w", key: e.write, body: body}); code == 200 {
			t.Fatal("shell pane must not accept input", p)
		}
	}
	e.srv.noTerminals = true
	if code, body := e.do(t, "GET", "/v1/terminals/w2:p1/screen", opts{id: "r", key: e.read}); code != 404 {
		t.Fatal("opt-out", code, body)
	}
}

func TestAuthRejections(t *testing.T) {
	e := newEnv(t)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	body := `{"keys":["y"]}`
	evil := `{"keys":["enter"]}`
	cases := map[string]opts{
		"wrong key":     {id: "r", key: other},
		"unknown id":    {id: "nobody", key: e.read},
		"stale ts":      {id: "r", key: e.read, ts: e.now.Add(-time.Minute)},
		"future ts":     {id: "r", key: e.read, ts: e.now.Add(time.Minute)},
		"short nonce":   {id: "r", key: e.read, nonce: "abc"},
		"tampered body": {id: "w", key: e.write, body: evil, signBody: &body},
	}
	for name, o := range cases {
		path := "/v1/agents"
		method := "GET"
		if name == "tampered body" {
			path, method = "/v1/agents/w1:p1/keys", "POST"
		}
		if code, _ := e.do(t, method, path, o); code != 401 {
			t.Errorf("%s: got %d want 401", name, code)
		}
	}
	// no headers at all
	resp, _ := http.Get(e.ts.URL + "/v1/agents")
	if resp.StatusCode != 401 {
		t.Errorf("unsigned: %d", resp.StatusCode)
	}
	// replay
	o := opts{id: "r", key: e.read, nonce: "0123456789abcdef"}
	if c, _ := e.do(t, "GET", "/v1/agents", o); c != 200 {
		t.Fatal("first use", c)
	}
	if c, _ := e.do(t, "GET", "/v1/agents", o); c != 401 {
		t.Errorf("replay accepted: %d", c)
	}
	if strings.Contains(e.fake.sent(), "agent.send_keys") {
		t.Error("herdr reached by rejected request")
	}
}

func TestWriteControls(t *testing.T) {
	e := newEnv(t)
	post := func(key *ecdsa.PrivateKey, id, path, body string) int {
		e.now = e.now.Add(2 * time.Second) // let the write rate limiter refill
		c, _ := e.do(t, "POST", path, opts{id: id, key: key, body: body})
		return c
	}
	if c := post(e.read, "r", "/v1/agents/w1:p1/keys", `{"keys":["y"]}`); c != 403 {
		t.Errorf("read key wrote: %d", c)
	}
	for _, k := range []string{"ctrl+d", "ctrl+z", "esc[A", "f1", ""} {
		b, _ := json.Marshal(map[string]any{"keys": []string{k}})
		if c := post(e.write, "w", "/v1/agents/w1:p1/keys", string(b)); c != 400 {
			t.Errorf("key %q: %d", k, c)
		}
	}
	if c := post(e.write, "w", "/v1/agents/w1:p1/prompt", `{"text":"hi\u001b[2J"}`); c != 400 {
		t.Errorf("escape in prompt accepted: %d", c)
	}
	if c := post(e.write, "w", "/v1/agents/w1:p1/prompt", fmt.Sprintf(`{"text":%q}`, strings.Repeat("a", 4001))); c != 400 {
		t.Errorf("oversize prompt: %d", c)
	}
	// a plain shell pane (agent:null) and a made-up pane must be unreachable
	for _, p := range []string{"w1:p2", "w9:p9", "..%2f..%2fx"} {
		if c := post(e.write, "w", "/v1/agents/"+p+"/keys", `{"keys":["y"]}`); c != 404 {
			t.Errorf("target %s: %d", p, c)
		}
	}
	if strings.Contains(e.fake.sent(), "agent.send_keys") || strings.Contains(e.fake.sent(), "agent.prompt") {
		t.Fatalf("herdr was written to by a rejected request:\n%s", e.fake.sent())
	}
	if c := post(e.write, "w", "/v1/agents/w1:p1/keys", `{"keys":["y","enter"]}`); c != 200 {
		t.Fatalf("legit keys: %d", c)
	}
	if c := post(e.write, "w", "/v1/agents/w1:p1/prompt", `{"text":"continue"}`); c != 200 {
		t.Fatalf("legit prompt: %d", c)
	}
	if c := post(e.write, "w", "/v1/agents/w1:p1/keys", `{"keys":["y"],"revision":6}`); c != 409 {
		t.Errorf("stale revision accepted: %d", c)
	}
	if c := post(e.write, "w", "/v1/agents/w1:p1/keys", `{"keys":["n"],"revision":7}`); c != 200 {
		t.Errorf("current revision rejected: %d", c)
	}
	if strings.Count(e.fake.sent(), "agent.send_keys") != 2 { // legit y+enter and n; the stale one must not reach herdr
		t.Error("stale request reached herdr")
	}
	if !strings.Contains(e.fake.sent(), `"keys":["y","enter"]`) {
		t.Error("keys not forwarded")
	}
}

func TestWriteRateLimit(t *testing.T) {
	e := newEnv(t) // frozen clock: no refill
	var last int
	for i := 0; i < 7; i++ {
		last, _ = e.do(t, "POST", "/v1/agents/w1:p1/keys", opts{id: "w", key: e.write, body: `{"keys":["down"]}`})
	}
	if last != 429 {
		t.Errorf("write burst not limited: %d", last)
	}
}

func TestRevocationAndBadFile(t *testing.T) {
	e := newEnv(t)
	if c, _ := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read}); c != 200 {
		t.Fatal(c)
	}
	e.writeDevices(t, []device{{ID: "w", Scope: "write", Pub: pubB64(e.write)}})
	if c, _ := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read}); c != 401 {
		t.Errorf("revoked device still works: %d", c)
	}
	os.Chmod(e.devFile, 0o644)
	e.writeDevices(t, []device{{ID: "r", Scope: "read", Pub: pubB64(e.read)}})
	os.Chmod(e.devFile, 0o644)
	if c, _ := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read}); c != 401 {
		t.Errorf("world-readable device file accepted: %d", c)
	}

	// chmod alone doesn't change mtime; a previously loaded store must still fail closed
	os.Chmod(e.devFile, 0o600)
	if c, _ := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read}); c != 200 {
		t.Fatalf("restored file rejected: %d", c)
	}
	os.Chmod(e.devFile, 0o644)
	if c, _ := e.do(t, "GET", "/v1/agents", opts{id: "r", key: e.read}); c != 401 {
		t.Errorf("chmod-only loosening accepted: %d", c)
	}
}

func TestValidPromptRejectsInvisible(t *testing.T) {
	for _, bad := range []string{"a\u202eb", "a\u200bb", "a\U000E0041b", "a\x1bb", ""} {
		if validPrompt(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, ok := range []string{"hello\nworld", "👨\u200d👩 ok", "ação"} {
		if !validPrompt(ok) {
			t.Errorf("rejected %q", ok)
		}
	}
}

func (e *env) signedGet(t *testing.T, path, id string, key *ecdsa.PrivateKey) *http.Request {
	nonce := fmt.Sprintf("%016x", time.Now().UnixNano())
	ts := fmt.Sprint(e.now.Unix())
	d := sha256.Sum256(signingString("GET", path, ts, nonce, nil))
	sig, _ := ecdsa.SignASN1(rand.Reader, key, d[:])
	req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
	req.Header.Set("X-Key-Id", id)
	req.Header.Set("X-Ts", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Sig", base64.StdEncoding.EncodeToString(sig))
	return req
}

func TestSSE(t *testing.T) {
	e := newEnv(t)
	resp, err := http.DefaultClient.Do(e.signedGet(t, "/v1/events", "r", e.read))
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(err, resp)
	}
	defer resp.Body.Close()
	e.fake.events <- `{"event":"pane_agent_status_changed","data":{"pane_id":"w1:p1","agent_status":"blocked"}}`
	sc := bufio.NewScanner(resp.Body)
	deadline := time.After(3 * time.Second)
	got := make(chan string)
	go func() {
		for sc.Scan() {
			if strings.Contains(sc.Text(), "blocked") {
				got <- sc.Text()
				return
			}
		}
	}()
	select {
	case l := <-got:
		if !strings.HasPrefix(l, "data: ") {
			t.Fatal(l)
		}
	case <-deadline:
		t.Fatal("no event relayed")
	}
}

func TestCheckBind(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:1": true, "[::1]:1": true, "100.101.102.103:1": true, "[fd7a:115c:a1e0::1]:1": true,
		"0.0.0.0:1": false, "[::]:1": false, "192.168.1.5:1": false, "8.8.8.8:1": false, "localhost:1": false, ":7777": false,
	} {
		if err := checkBind(addr, false); (err == nil) != ok {
			t.Errorf("%s: err=%v want ok=%v", addr, err, ok)
		}
	}
}

func TestCleanScreen(t *testing.T) {
	in := "a\x1b[1;31mb\x1b[0m\x1b]8;;http://x\x07c\u202ed\x00e\rf\n-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\nAuthorization: Bearer abcdefghijklmnopqrstuvwxyz012345 ghp_" + strings.Repeat("a", 36)
	got := cleanScreen(in)
	for _, bad := range []string{"\x1b", "\u202e", "AAAA", "abcdefghijklmnopqrstuvwxyz012345", "ghp_"} {
		if strings.Contains(got, bad) {
			t.Errorf("leaked %q in %q", bad, got)
		}
	}
	if !bytes.HasPrefix([]byte(got), []byte("abcdef\n")) {
		t.Errorf("unexpected: %q", got)
	}
}

// testdata/{swift,android}_fixture.json are produced by the native clients (FIXTURE_OUT=... swift test / gradlew test).
func TestSwiftClientSignatureVerifies(t *testing.T) {
	verifyClientFixture(t, "testdata/swift_fixture.json")
}
func TestAndroidClientSignatureVerifies(t *testing.T) {
	verifyClientFixture(t, "testdata/android_fixture.json")
}

func verifyClientFixture(t *testing.T, file string) {
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Skip("no fixture")
	}
	var fx struct {
		Pub, ID, Method, URI, Nonce, Body, Sig string
		Ts                                     int64
	}
	json.Unmarshal(raw, &fx)
	dev := filepath.Join(t.TempDir(), "d.json")
	b, _ := json.Marshal([]device{{ID: fx.ID, Scope: "write", Pub: fx.Pub}})
	os.WriteFile(dev, b, 0o600)
	mk := func() *http.Request {
		r := httptest.NewRequest(fx.Method, fx.URI, strings.NewReader(fx.Body))
		r.Header.Set("X-Key-Id", fx.ID)
		r.Header.Set("X-Ts", fmt.Sprint(fx.Ts))
		r.Header.Set("X-Nonce", fx.Nonce)
		r.Header.Set("X-Sig", fx.Sig)
		return r
	}
	ds, nc := &deviceStore{path: dev}, &nonceCache{}
	if _, err := authenticate(mk(), []byte(fx.Body), ds, nc, time.Unix(fx.Ts, 0)); err != nil {
		t.Fatalf("Go rejected the client's signature: %v", err)
	}
	if _, err := authenticate(mk(), []byte(fx.Body+" "), ds, &nonceCache{}, time.Unix(fx.Ts, 0)); err == nil {
		t.Fatal("tampered body accepted")
	}
}

func TestChangesAndFiles(t *testing.T) {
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
	write(".env", "A=1\n")
	run("add", ".")
	run("commit", "-qm", "init")
	write("a.txt", "two\n")
	write(".env", "A=2\n")
	write("new.md", "# hi\n")
	os.Symlink("/etc/hosts", filepath.Join(repo, "link"))
	// a hostile repo config must not execute anything
	run("config", "core.fsmonitor", "touch "+filepath.Join(repo, "PWNED"))
	run("config", "diff.external", "touch "+filepath.Join(repo, "PWNED"))
	fakeCwd = repo
	t.Cleanup(func() { fakeCwd = "/nonexistent" })

	e := newEnv(t)
	get := func(p string) (int, string) { return e.do(t, "GET", p, opts{id: "r", key: e.read}) }
	code, body := get("/v1/agents/w1:p1/changes")
	if code != 200 || !strings.Contains(body, "a.txt") || !strings.Contains(body, "new.md") || !strings.Contains(body, "+two") {
		t.Fatal(code, body)
	}
	if strings.Contains(body, ".env") || strings.Contains(body, "A=2") {
		t.Fatal("secret file leaked into changes", body)
	}
	if _, err := os.Stat(filepath.Join(repo, "PWNED")); err == nil {
		t.Fatal("repo config executed a command")
	}
	if code, body = get("/v1/agents/w1:p1/file?path=new.md"); code != 200 || !strings.Contains(body, "# hi") {
		t.Fatal(code, body)
	}
	for p, want := range map[string]int{".env": 403, "../../../../../../../../etc/hosts": 403, "link": 403, "/etc/hosts": 400, "": 400, "nope.txt": 404, ".git/config": 403} {
		if code, body := get("/v1/agents/w1:p1/file?path=" + url.QueryEscape(p)); code != want {
			t.Fatalf("%q: got %d want %d: %s", p, code, want, body)
		}
	}
	if code, _ := get("/v1/agents/w2:p1/changes"); code != 404 {
		t.Fatal("non-agent pane", code)
	}

	post := func(p, b string) (int, string) { return e.do(t, "POST", p, opts{id: "w", key: e.write, body: b}) }
	viewedOf := func(path string) bool {
		_, b := get("/v1/agents/w1:p1/changes")
		var out struct {
			Files []changedFile `json:"files"`
		}
		json.Unmarshal([]byte(b), &out)
		for _, f := range out.Files {
			if f.Path == path {
				return f.Viewed
			}
		}
		t.Fatal("file missing", path)
		return false
	}
	if viewedOf("a.txt") {
		t.Fatal("viewed by default")
	}
	if code, b := post("/v1/agents/w1:p1/viewed", `{"paths":["a.txt","new.md"],"viewed":true}`); code != 200 {
		t.Fatal(code, b)
	}
	if !viewedOf("a.txt") || !viewedOf("new.md") {
		t.Fatal("tick not remembered")
	}
	write("a.txt", "three\n") // the agent edits it again: the tick must clear
	if viewedOf("a.txt") || !viewedOf("new.md") {
		t.Fatal("edit should clear only a.txt")
	}
	if code, _ := post("/v1/agents/w1:p1/viewed", `{"paths":[".env"],"viewed":true}`); code != 400 {
		t.Fatal("secret/unchanged path accepted", code)
	}
	if code, _ := post("/v1/agents/w1:p1/viewed", `{"paths":[],"viewed":true}`); code != 400 {
		t.Fatal("empty list accepted", code)
	}
	if code, _ := e.do(t, "POST", "/v1/agents/w1:p1/viewed", opts{id: "r", key: e.read, body: `{"paths":["new.md"],"viewed":false}`}); code != 403 {
		t.Fatal("read scope must not tick", code)
	}
	if code, _ := post("/v1/agents/w1:p1/viewed", `{"paths":["new.md"],"viewed":false}`); code != 200 || viewedOf("new.md") {
		t.Fatal("untick failed")
	}
	fakeCwd = t.TempDir()
	if code, _ := get("/v1/agents/w1:p1/changes"); code != 404 {
		t.Fatal("non-repo folder", code)
	}
}

func TestTranscript(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Cleanup(func() { fakeAgent, fakeSession = "claude", "26e38f6d-6647-4f46-8a6d-fd3c17a795e8" })
	proj := filepath.Join(home, ".claude", "projects", "-x")
	os.MkdirAll(proj, 0o755)
	claude := `{"type":"user","message":{"content":"fix the bug"},"timestamp":"t1"}
{"type":"user","isMeta":true,"message":{"content":"meta"}}
{"type":"user","message":{"content":"<system-reminder>x</system-reminder>"}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"secret thoughts"},{"type":"text","text":"Looking. key sk-abcdefghijklmnopqrstuvwx"},{"type":"tool_use","name":"Bash","input":{"command":"ls   -la","description":""}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"HUGE OUTPUT"}]}}
not json
{"type":"assistant","message":{"content":[{"type":"text","text":"Done."}]}}
`
	os.WriteFile(filepath.Join(proj, fakeSession+".jsonl"), []byte(claude), 0o600)
	e := newEnv(t)
	get := func(p string) (int, string) { return e.do(t, "GET", p, opts{id: "r", key: e.read}) }
	code, body := get("/v1/agents/w1:p1/transcript")
	if code != 200 || !strings.Contains(body, "fix the bug") || !strings.Contains(body, "Bash: ls -la") || !strings.Contains(body, "Done.") {
		t.Fatal(code, body)
	}
	for _, bad := range []string{"secret thoughts", "HUGE OUTPUT", "meta", "system-reminder", "sk-abc"} {
		if strings.Contains(body, bad) {
			t.Fatalf("%q leaked: %s", bad, body)
		}
	}
	code, body = get("/v1/agents/w1:p1/transcript?limit=2")
	var out struct {
		Total   int
		HasMore bool `json:"has_more"`
	}
	json.Unmarshal([]byte(body), &out)
	if code != 200 || !out.HasMore || out.Total != 4 || strings.Contains(body, "fix the bug") {
		t.Fatal("paging", code, body)
	}
	if code, _ = get("/v1/agents/w1:p1/transcript?limit=501"); code != 400 {
		t.Fatal("limit cap", code)
	}

	fakeSession = "../../../etc/passwd"
	if code, _ = get("/v1/agents/w1:p1/transcript"); code != 404 {
		t.Fatal("non-uuid session id must be rejected", code)
	}

	fakeAgent, fakeSession = "copilot", "d6b76fe3-5b4d-4c1d-876c-f082fdf3ab5b"
	dir := filepath.Join(home, ".copilot", "session-state", fakeSession)
	os.MkdirAll(dir, 0o755)
	cop := `{"type":"user.message","data":{"content":"hello","transformedContent":"<current_datetime>x</current_datetime> hello"}}
{"type":"tool.execution_start","data":{"toolName":"bash","arguments":{"command":"echo hi"}}}
{"type":"tool.execution_complete","data":{"result":{"content":"HUGE"}}}
{"type":"assistant.message","data":{"content":"Hi there"}}
`
	os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(cop), 0o600)
	code, body = get("/v1/agents/w1:p1/transcript")
	if code != 200 || !strings.Contains(body, "Hi there") || !strings.Contains(body, "bash: echo hi") || strings.Contains(body, "current_datetime") || strings.Contains(body, "HUGE") {
		t.Fatal(code, body)
	}
	fakeAgent, fakeSession = "codex", "019f708e-520b-7162-8ae9-7557ae29f72f"
	if code, _ = get("/v1/agents/w1:p1/transcript"); code != 404 {
		t.Fatal("codex without a rollout file", code)
	}
	cx := filepath.Join(home, ".codex", "sessions", "2026", "07", "17")
	os.MkdirAll(cx, 0o755)
	rollout := `{"type":"session_meta","payload":{"id":"x","base_instructions":"SECRET SYSTEM PROMPT"}}
{"type":"event_msg","timestamp":"t1","payload":{"type":"user_message","message":"copy the files"}}
{"type":"response_item","payload":{"type":"reasoning","encrypted_content":"ENCRYPTED"}}
{"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"ls   -la\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","output":"HUGE OUTPUT"}}
{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch PATCHBODY"}}
{"type":"event_msg","payload":{"type":"agent_message","message":"Done. key sk-abcdefghijklmnopqrstuvwx"}}
`
	os.WriteFile(filepath.Join(cx, "rollout-2026-07-17T15-50-03-"+fakeSession+".jsonl"), []byte(rollout), 0o600)
	code, body = get("/v1/agents/w1:p1/transcript")
	if code != 200 || !strings.Contains(body, "copy the files") || !strings.Contains(body, "exec_command: ls -la") || !strings.Contains(body, "apply_patch") || !strings.Contains(body, "Done.") {
		t.Fatal(code, body)
	}
	for _, bad := range []string{"SECRET SYSTEM PROMPT", "ENCRYPTED", "HUGE OUTPUT", "PATCHBODY", "sk-abc"} {
		if strings.Contains(body, bad) {
			t.Fatalf("codex: %q leaked: %s", bad, body)
		}
	}
}

func TestDeviceAdmin(t *testing.T) {
	e := newEnv(t)
	e.writeDevices(t, []device{
		{ID: "r", Scope: "read", Pub: pubB64(e.read)}, {ID: "w", Scope: "write", Pub: pubB64(e.write)},
		{ID: "ph-1a2b-read", Scope: "read", Pub: pubB64(e.read)}, {ID: "ph-1a2b-write", Scope: "write", Pub: pubB64(e.write)},
	})
	if c, b := e.do(t, "GET", "/v1/devices", opts{id: "r", key: e.read}); c != 200 || !strings.Contains(b, "ph-1a2b-write") || strings.Contains(b, "pub") {
		t.Fatalf("list: %d %s", c, b)
	}
	if c, _ := e.do(t, "DELETE", "/v1/devices/ph-1a2b-read", opts{id: "r", key: e.read}); c != 403 {
		t.Fatalf("read key must not revoke: %d", c)
	}
	if c, _ := e.do(t, "DELETE", "/v1/devices/nope", opts{id: "w", key: e.write}); c != 404 {
		t.Fatalf("unknown id: %d", c)
	}
	if c, b := e.do(t, "DELETE", "/v1/devices/ph-1a2b-read", opts{id: "w", key: e.write}); c != 200 || !strings.Contains(b, "ph-1a2b-write") {
		t.Fatalf("revoke pair: %d %s", c, b)
	}
	if _, b := e.do(t, "GET", "/v1/devices", opts{id: "r", key: e.read}); strings.Contains(b, "ph-1a2b") {
		t.Fatalf("still listed: %s", b)
	}
}

func TestPanic(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(e.srv.pairingPath, []byte("{}"), 0o600)
	if c, _ := e.do(t, "POST", "/v1/panic", opts{id: "r", key: e.read, body: `{"confirm":"panic"}`}); c != 403 {
		t.Fatalf("read key: %d", c)
	}
	if c, _ := e.do(t, "POST", "/v1/panic", opts{id: "w", key: e.write, body: `{}`}); c != 400 {
		t.Fatalf("missing confirm: %d", c)
	}
	if c, _ := e.do(t, "POST", "/v1/panic", opts{id: "w", key: e.write, body: `{"confirm":"panic"}`}); c != 200 {
		t.Fatalf("panic: %d", c)
	}
	for _, o := range []opts{{id: "w", key: e.write}, {id: "r", key: e.read}} {
		if c, _ := e.do(t, "GET", "/v1/agents", o); c != 401 {
			t.Fatalf("%s still authorised after panic: %d", o.id, c)
		}
	}
	if _, err := os.Stat(e.srv.pairingPath); err == nil {
		t.Fatal("pairing offer survived panic")
	}
}

func TestAuditTail(t *testing.T) {
	e := newEnv(t)
	if c, b := e.do(t, "GET", "/v1/audit", opts{id: "r", key: e.read}); c != 200 || !strings.Contains(b, "[]") {
		t.Fatalf("missing file: %d %s", c, b)
	}
	var sb strings.Builder
	for i := 0; i < 5; i++ {
		fmt.Fprintf(&sb, `{"time":"t%d","msg":"request","key":"r","path":"/v1/agents","status":200,"secret":"x"}`+"\n", i)
	}
	sb.WriteString("not json\n")
	os.WriteFile(e.srv.auditPath, []byte(sb.String()), 0o600)
	_, b := e.do(t, "GET", "/v1/audit?limit=2", opts{id: "r", key: e.read})
	if !strings.Contains(b, `"t4"`) || !strings.Contains(b, `"t3"`) || strings.Contains(b, `"t2"`) || strings.Contains(b, "secret") {
		t.Fatalf("tail/limit/allowlist: %s", b)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
