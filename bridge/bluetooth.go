package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Disconnect Bluetooth audio devices while the Mac's lid is closed, so earbuds fall back to the phone
// while the bridge keeps running. The capability is on in the Mac config (--bluetooth-lid, default true);
// whether it acts is a setting the phone toggles, default off, kept in <config>/settings.json.
// Only audio devices are touched, and only by the address macOS reports for them.
const btRetry = 10 * time.Second // earbuds auto-reconnect to a Mac that is still awake, so re-check while closed

var (
	btAddrRe   = regexp.MustCompile(`^[0-9A-Fa-f]{2}([:-][0-9A-Fa-f]{2}){5}$`)
	btAudioSet = map[string]bool{"Headset": true, "Headphones": true, "Speaker": true, "Loudspeaker": true, "Hands-Free": true, "Portable Audio": true, "Car Audio": true, "HiFi Audio": true, "Microphone": true}
)

type btDev struct{ Name, Addr string }

type btLid struct {
	mu      sync.Mutex
	enabled bool
	loaded  bool
	last    time.Time
	closed  bool

	lidClosed  func() bool
	audio      func() []btDev
	disconnect func(addr string) error
	helper     func() string // path of blueutil, "" when missing
}

func settingsPath() string { return filepath.Join(configDir(), "settings.json") }

func (b *btLid) load(path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.loaded {
		return
	}
	b.loaded = true
	var s struct {
		BluetoothLid bool `json:"bluetooth_lid"`
	}
	if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &s) == nil {
		b.enabled = s.BluetoothLid
	}
}

func (b *btLid) save(path string) error {
	raw, _ := json.Marshal(map[string]bool{"bluetooth_lid": b.enabled})
	return os.WriteFile(path, raw, 0o600)
}

func blueutilPath() string {
	for _, p := range []string{"/opt/homebrew/bin/blueutil", "/usr/local/bin/blueutil"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func lidClosedMac() bool {
	return strings.Contains(run("ioreg", "-r", "-k", "AppleClamshellState", "-d", "4"), `"AppleClamshellState" = Yes`)
}

// parseAudio picks the connected audio devices out of `system_profiler SPBluetoothDataType -json`.
func parseAudio(raw []byte) []btDev {
	var d struct {
		P []struct {
			Connected []map[string]struct {
				Addr  string `json:"device_address"`
				Minor string `json:"device_minorType"`
			} `json:"device_connected"`
		} `json:"SPBluetoothDataType"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return nil
	}
	var out []btDev
	for _, p := range d.P {
		for _, m := range p.Connected {
			for name, v := range m {
				if btAudioSet[v.Minor] && btAddrRe.MatchString(v.Addr) {
					out = append(out, btDev{name, v.Addr})
				}
			}
		}
	}
	return out
}

func newBtLid() *btLid {
	b := &btLid{lidClosed: lidClosedMac, helper: blueutilPath}
	b.audio = func() []btDev {
		out, _ := exec.Command("system_profiler", "SPBluetoothDataType", "-json").Output()
		return parseAudio(out)
	}
	b.disconnect = func(addr string) error {
		return exec.Command(b.helper(), "--disconnect", addr).Run()
	}
	return b
}

// step runs one poll; it returns the devices it disconnected.
func (b *btLid) step(now time.Time) []btDev {
	b.mu.Lock()
	on := b.enabled
	b.mu.Unlock()
	closed := b.lidClosed()
	if !on || !closed || b.helper() == "" {
		b.closed = closed
		return nil
	}
	if b.closed && now.Sub(b.last) < btRetry {
		return nil
	}
	b.closed, b.last = true, now
	var done []btDev
	for _, d := range b.audio() {
		if b.disconnect(d.Addr) == nil {
			done = append(done, d)
		}
	}
	return done
}

func (s *server) btLoop(every time.Duration) {
	for range time.Tick(every) {
		for _, d := range s.bt.step(s.now()) {
			s.log.Info("bt_disconnected_lid_closed", "device", d.Name)
		}
	}
}

func (s *server) settingsFile() string {
	if s.settingsPath != "" {
		return s.settingsPath
	}
	return settingsPath()
}

func (s *server) btStatus() map[string]any {
	if s.bt == nil {
		return map[string]any{"available": false, "enabled": false}
	}
	s.bt.load(s.settingsFile())
	s.bt.mu.Lock()
	defer s.bt.mu.Unlock()
	return map[string]any{"available": s.btAvailable && s.bt.helper() != "", "enabled": s.bt.enabled}
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request, _ []byte, _ *device) map[string]any {
	out := map[string]any{"bluetooth_lid": s.btStatus()}
	if s.lb != nil {
		out["battery"] = s.lb.status()
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *server) setSettings(w http.ResponseWriter, r *http.Request, body []byte, _ *device) map[string]any {
	var in struct {
		BluetoothLid *bool `json:"bluetooth_lid"`
	}
	if json.Unmarshal(body, &in) != nil || in.BluetoothLid == nil {
		writeJSON(w, 400, map[string]string{"error": "bad_settings"})
		return nil
	}
	if s.btStatus()["available"] != true {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "bluetooth_unavailable"})
		return nil
	}
	s.bt.mu.Lock()
	s.bt.enabled = *in.BluetoothLid
	err := s.bt.save(s.settingsFile())
	s.bt.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "store_failed"})
		return nil
	}
	writeJSON(w, 200, map[string]any{"bluetooth_lid": s.btStatus()})
	return map[string]any{"bluetooth_lid": *in.BluetoothLid}
}
