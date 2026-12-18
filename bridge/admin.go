package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// base strips the -read/-write suffix so a phone's key pair is revoked together.
func base(id string) string {
	return strings.TrimSuffix(strings.TrimSuffix(id, "-read"), "-write")
}

func (s *server) listDevices(w http.ResponseWriter, r *http.Request, _ []byte, d *device) map[string]any {
	ds, err := loadDevices(s.devices.path)
	if err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return nil
	}
	type out struct {
		ID    string `json:"id"`
		Scope string `json:"scope"`
		Self  bool   `json:"self"`
	}
	res := make([]out, 0, len(ds))
	for _, x := range ds {
		res = append(res, out{x.ID, x.Scope, base(x.ID) == base(d.ID)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": res})
	return nil
}

func (s *server) revokeDevice(w http.ResponseWriter, r *http.Request, _ []byte, d *device) map[string]any {
	id := r.PathValue("target")
	s.enrollMu.Lock()
	defer s.enrollMu.Unlock()
	ds, err := loadDevices(s.devices.path)
	if err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return nil
	}
	keep := ds[:0:0]
	var gone []string
	for _, x := range ds {
		if base(x.ID) == base(id) {
			gone = append(gone, x.ID)
		} else {
			keep = append(keep, x)
		}
	}
	if len(gone) == 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return nil
	}
	if err := writeDevices(s.devices.path, keep); err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return nil
	}
	s.devices.reset()
	writeJSON(w, http.StatusOK, map[string]any{"revoked": gone})
	return map[string]any{"revoked": gone}
}

// panic removes every device and any open pairing offer; re-pairing needs the Mac.
func (s *server) panic(w http.ResponseWriter, r *http.Request, body []byte, d *device) map[string]any {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if json.Unmarshal(body, &in) != nil || in.Confirm != "panic" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return nil
	}
	s.enrollMu.Lock()
	defer s.enrollMu.Unlock()
	if err := writeDevices(s.devices.path, []device{}); err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return nil
	}
	s.devices.reset()
	s.auto.clear()
	os.Remove(s.pairingPath)
	s.log.Warn("panic", "key", d.ID, "remote", r.RemoteAddr)
	writeJSON(w, http.StatusOK, map[string]any{"status": "all devices revoked"})
	return nil
}

// audit returns the newest entries, newest first. Only a bounded tail of the file is read.
func (s *server) audit(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 || n > 200 {
		n = 50
	}
	f, err := os.Open(s.auditPath)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"entries": []any{}})
		return nil
	}
	defer f.Close()
	const tail = 256 << 10
	st, _ := f.Stat()
	off := max(st.Size()-tail, 0)
	f.Seek(off, io.SeekStart)
	buf, _ := io.ReadAll(f)
	lines := bytes.Split(buf, []byte("\n"))
	if off > 0 && len(lines) > 0 {
		lines = lines[1:] // first line is probably cut
	}
	entries := []map[string]any{}
	for i := len(lines) - 1; i >= 0 && len(entries) < n; i-- {
		var e map[string]any
		if json.Unmarshal(lines[i], &e) != nil {
			continue
		}
		o := map[string]any{}
		for _, k := range []string{"time", "level", "msg", "key", "remote", "method", "path", "status", "revoked"} {
			if v, ok := e[k]; ok {
				o[k] = v
			}
		}
		entries = append(entries, o)
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
	return nil
}

func panicCmd(args []string) {
	path := filepath.Join(configDir(), "devices.json")
	must(writeDevices(path, []device{}))
	os.Remove(filepath.Join(configDir(), "pairing.json"))
	println("all devices revoked")
}
