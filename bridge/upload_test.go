package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpload(t *testing.T) {
	e := newEnv(t)
	e.srv.uploadDir = filepath.Join(t.TempDir(), "up")
	post := func(pane, body string, id string) (int, string) {
		k := e.write
		if id == "r" {
			k = e.read
		}
		return e.do(t, "POST", "/v1/agents/"+pane+"/upload", opts{id: id, key: k, body: body})
	}
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 100)
	code, body := post("w1:p1", png, "w")
	if code != 200 || !strings.Contains(body, ".png") {
		t.Fatal(code, body)
	}
	es, _ := os.ReadDir(e.srv.uploadDir)
	if len(es) != 1 {
		t.Fatal("file not stored")
	}
	if fi, _ := es[0].Info(); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if di, _ := os.Stat(e.srv.uploadDir); di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", di.Mode())
	}
	if code, _ := post("w1:p1", "<script>alert(1)</script>", "w"); code != 415 {
		t.Fatal("non-image accepted", code)
	}
	if code, _ := post("w1:p1", "#!/bin/sh\nrm -rf /", "w"); code != 415 {
		t.Fatal("script accepted", code)
	}
	if code, _ := post("w2:p1", png, "w"); code != 404 {
		t.Fatal("non-agent pane", code)
	}
	if code, _ := post("w1:p1", png, "r"); code != 401 {
		t.Fatal("read scope uploaded", code)
	}
	if code, _ := e.do(t, "POST", "/v1/agents/w1:p1/upload", opts{id: "nobody", key: e.write, body: png}); code != 401 {
		t.Fatal("unknown key", code)
	}
	if code, _ := post("w1:p1", "\xff\xd8\xff"+strings.Repeat("x", maxUpload), "w"); code == 200 {
		t.Fatal("oversize accepted")
	}
}

func TestPruneUploads(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := filepath.Join(dir, "old.png")
	os.WriteFile(old, []byte("x"), 0o600)
	os.Chtimes(old, now.Add(-48*time.Hour), now.Add(-48*time.Hour))
	for i := 0; i < maxUploads+5; i++ {
		p := filepath.Join(dir, "n"+string(rune('a'+i%26))+string(rune('a'+i/26))+".png")
		os.WriteFile(p, []byte("x"), 0o600)
	}
	pruneUploads(dir, now)
	es, _ := os.ReadDir(dir)
	if len(es) != maxUploads {
		t.Fatalf("want %d files, got %d", maxUploads, len(es))
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old file kept")
	}
}
