package main

import (
	"crypto/ecdsa"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const profilerJSON = `{"SPBluetoothDataType":[{"device_connected":[
{"Buds":{"device_address":"6C:D3:EE:3B:16:86","device_minorType":"Headset"}},
{"Keys":{"device_address":"DA:6B:14:91:8D:63","device_minorType":"Keyboard"}},
{"Evil":{"device_address":"x; rm -rf /","device_minorType":"Headphones"}}],
"device_not_connected":[{"Other":{"device_address":"00:BB:43:B5:BC:B7","device_minorType":"Headphones"}}]}]}`

func TestParseDevices(t *testing.T) {
	got := parseDevices([]byte(profilerJSON))
	if len(got) != 2 || got[0].Name != "Buds" || got[0].Input || got[1].Name != "Keys" || !got[1].Input {
		t.Fatal("only connected audio and input devices with a valid address:", got)
	}
}

func TestBtLidStep(t *testing.T) {
	closed := false
	var cut []string
	b := &btLid{enabled: true, loaded: true, helper: func() string { return "/bin/true" },
		lidClosed:  func() bool { return closed },
		devices:    func() []btDev { return []btDev{{"Buds", "6C:D3:EE:3B:16:86", false}} },
		external:   func() bool { return false },
		disconnect: func(a string) error { cut = append(cut, a); return nil }}
	now := time.Now()
	if b.step(now); len(cut) != 0 {
		t.Fatal("lid open must do nothing")
	}
	closed = true
	if b.step(now); len(cut) != 1 {
		t.Fatal("lid closed must disconnect", cut)
	}
	if b.step(now.Add(2 * time.Second)); len(cut) != 1 {
		t.Fatal("must wait between retries")
	}
	if b.step(now.Add(11 * time.Second)); len(cut) != 2 {
		t.Fatal("must retry while closed (earbuds reconnect)", cut)
	}
	b.enabled = false
	if b.step(now.Add(30 * time.Second)); len(cut) != 2 {
		t.Fatal("disabled must do nothing")
	}
	b.enabled, closed = true, false
	b.step(now.Add(40 * time.Second))
	closed = true
	if b.step(now.Add(41 * time.Second)); len(cut) != 3 {
		t.Fatal("a new close acts immediately", cut)
	}
	b.helper = func() string { return "" }
	if b.step(now.Add(100 * time.Second)); len(cut) != 3 {
		t.Fatal("no helper must do nothing")
	}
}

func TestBtLidKeepsInputInClamshell(t *testing.T) {
	ext := true
	var cut []string
	b := &btLid{enabled: true, loaded: true, helper: func() string { return "/bin/true" },
		lidClosed: func() bool { return true },
		devices: func() []btDev {
			return []btDev{{"Buds", "6C:D3:EE:3B:16:86", false}, {"Keys", "DA:6B:14:91:8D:63", true}}
		},
		external:   func() bool { return ext },
		disconnect: func(a string) error { cut = append(cut, a); return nil }}
	now := time.Now()
	if b.step(now); len(cut) != 1 || cut[0] != "6C:D3:EE:3B:16:86" {
		t.Fatal("external display: only the audio device goes", cut)
	}
	ext = false
	if b.step(now.Add(11 * time.Second)); len(cut) != 3 {
		t.Fatal("no external display: input devices go too", cut)
	}
}

func TestSettingsAPI(t *testing.T) {
	e := newEnv(t)
	e.srv.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	post := func(key string, body string) (int, string) {
		e.now = e.now.Add(10 * time.Second)
		return e.do(t, "POST", "/v1/settings", opts{id: key, key: keyFor(e, key), body: body})
	}
	_, body := e.do(t, "GET", "/v1/settings", opts{id: "r", key: e.read})
	if !strings.Contains(body, `"available":false`) {
		t.Fatal("unavailable without the capability", body)
	}
	if code, _ := post("w", `{"bluetooth_lid":true}`); code != 409 {
		t.Fatal("must refuse when unavailable", code)
	}

	e.srv.bt = newBtLid()
	e.srv.bt.helper = func() string { return "/x/blueutil" }
	e.srv.btAvailable = true
	_, body = e.do(t, "GET", "/v1/settings", opts{id: "r", key: e.read})
	if !strings.Contains(body, `"available":true`) || !strings.Contains(body, `"enabled":false`) {
		t.Fatal("default must be off:", body)
	}
	if code, _ := post("r", `{"bluetooth_lid":true}`); code != 403 {
		t.Fatal("read scope must not change settings", code)
	}
	if code, _ := post("w", `{"bluetooth_lid":"yes"}`); code != 400 {
		t.Fatal("bad value", code)
	}
	if code, body := post("w", `{"bluetooth_lid":true}`); code != 200 || !strings.Contains(body, `"enabled":true`) {
		t.Fatal(code, body)
	}
	if raw, _ := os.ReadFile(e.srv.settingsPath); !strings.Contains(string(raw), "true") {
		t.Fatal("must persist")
	}
	b := newBtLid()
	b.load(e.srv.settingsPath)
	if !b.enabled {
		t.Fatal("must reload after a restart")
	}
}

func keyFor(e *env, id string) *ecdsa.PrivateKey {
	if id == "r" {
		return e.read
	}
	return e.write
}
