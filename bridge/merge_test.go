package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fakeGH(pr, threads string, prErr error) func(string, ...string) ([]byte, error) {
	return func(_ string, args ...string) ([]byte, error) {
		if args[0] == "pr" {
			return []byte(pr), prErr
		}
		if threads == "" {
			return nil, errors.New("boom")
		}
		return []byte(threads), nil
	}
}

const prJSON = `{"number":7,"title":"Add thing","url":"https://github.com/o/r/pull/7","state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","reviewDecision":"APPROVED",
"statusCheckRollup":[{"name":"build","status":"COMPLETED","conclusion":"SUCCESS"},{"context":"ci/x","state":"SUCCESS"}],"body":"- [x] done\n- [ ] docs"}`

func TestMergeStatus(t *testing.T) {
	threads := `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[{"isResolved":true},{"isResolved":false}]}}}}}`
	v, err := mergeStatus(fakeGH(prJSON, threads, nil), "/r")
	if err != nil {
		t.Fatal(err)
	}
	pr := v["pr"].(map[string]any)
	if pr["unresolved_threads"] != 1 || pr["open_todos"] != 1 || pr["ready"] != false {
		t.Fatalf("%+v", pr)
	}
	if b := pr["blockers"].([]string); len(b) != 2 {
		t.Fatalf("want 2 blockers, got %v", b)
	}

	clean := strings.Replace(prJSON, "- [ ] docs", "- [x] docs", 1)
	none := `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`
	v, _ = mergeStatus(fakeGH(clean, none, nil), "/r")
	if v["pr"].(map[string]any)["ready"] != true {
		t.Fatalf("should be ready: %+v", v)
	}
	// unknown thread state must never read as ready
	v, _ = mergeStatus(fakeGH(clean, "", nil), "/r")
	if v["pr"].(map[string]any)["ready"] != false {
		t.Fatal("unknown threads treated as ready")
	}
	failing := strings.Replace(clean, `"conclusion":"SUCCESS"`, `"conclusion":"FAILURE"`, 1)
	v, _ = mergeStatus(fakeGH(failing, none, nil), "/r")
	if v["pr"].(map[string]any)["ready"] != false || v["pr"].(map[string]any)["check_counts"].(map[string]int)["fail"] != 1 {
		t.Fatalf("%+v", v)
	}
	if v, err := mergeStatus(fakeGH("", "", errNoPR), "/r"); err != nil || v["pr"] != nil {
		t.Fatal("no PR should be pr:null", v, err)
	}
	if _, err := mergeStatus(fakeGH(strings.Replace(clean, "https://github.com/o/r/pull/7", "https://evil.example/x;rm", 1), none, nil), "/r"); err == nil {
		t.Fatal("bad url accepted")
	}
}

func TestMergeRoute(t *testing.T) {
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skip("no git", string(out))
	}
	fakeCwd = repo
	t.Cleanup(func() { fakeCwd = "/nonexistent" })
	e := newEnv(t)
	calls := 0
	e.srv.gh = func(d string, a ...string) ([]byte, error) {
		calls++
		return fakeGH(prJSON, "", nil)(d, a...)
	}
	get := func() (int, string) { return e.do(t, "GET", "/v1/agents/w1:p1/merge", opts{id: "r", key: e.read}) }
	code, body := get()
	if code != 200 || !strings.Contains(body, `"number":7`) {
		t.Fatal(code, body)
	}
	first := calls
	if get(); calls != first {
		t.Fatal("second call should be served from cache")
	}
	if code, _ := e.do(t, "GET", "/v1/agents/w2:p1/merge", opts{id: "r", key: e.read}); code != 404 {
		t.Fatal("non-agent pane", code)
	}
}
