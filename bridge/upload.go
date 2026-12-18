package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	maxUpload    = 5 << 20
	maxUploads   = 50
	uploadMaxAge = 24 * time.Hour
)

// sniffImage decides the type from the bytes alone; the client never chooses the file name or extension.
func sniffImage(b []byte) (ext string) {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return ".png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return ".jpg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return ".gif"
	case len(b) > 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return ".webp"
	}
	return ""
}

// upload stores a phone photo in the bridge's own uploads folder and returns the path, so the user can
// reference it in a prompt. It is never placed in a repo, and only images are accepted.
func (s *server) upload(w http.ResponseWriter, r *http.Request, body []byte, _ *device) map[string]any {
	if _, ok := s.resolve(w, r); !ok {
		return nil
	}
	ext := sniffImage(body)
	if ext == "" || len(body) > maxUpload {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "not_an_image"})
		return nil
	}
	if err := os.MkdirAll(s.uploadDir, 0o700); err != nil {
		writeJSON(w, 500, map[string]string{"error": "store_failed"})
		return nil
	}
	var id [8]byte
	rand.Read(id[:])
	p := filepath.Join(s.uploadDir, time.Now().Format("20060102-150405")+"-"+hex.EncodeToString(id[:])+ext)
	if err := os.WriteFile(p, body, 0o600); err != nil {
		writeJSON(w, 500, map[string]string{"error": "store_failed"})
		return nil
	}
	pruneUploads(s.uploadDir, time.Now())
	writeJSON(w, 200, map[string]any{"path": p, "bytes": len(body)})
	return map[string]any{"bytes": len(body), "type": ext}
}

// pruneUploads keeps the folder small: nothing older than a day, at most maxUploads files.
func pruneUploads(dir string, now time.Time) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type f struct {
		p string
		t time.Time
	}
	var fs []f
	for _, e := range es {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
			fs = append(fs, f{filepath.Join(dir, e.Name()), fi.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t.After(fs[j].t) })
	for i, x := range fs {
		if i >= maxUploads || now.Sub(x.t) > uploadMaxAge {
			os.Remove(x.p)
		}
	}
}
