package main

import "testing"

func TestDoctorParsers(t *testing.T) {
	if parseTailscaleState(`{"BackendState":"Stopped"}`) != "Stopped" || parseTailscaleState("Tailscale is stopped.") != "unknown" {
		t.Fatal("tailscale state")
	}
	if !serveForwards("https://mac.ts.net (tailnet only)\n|-- / proxy http://127.0.0.1:7777", "127.0.0.1:7777") || serveForwards("No serve config", "127.0.0.1:7777") || serveForwards("proxy http://127.0.0.1:8080", "127.0.0.1:7777") {
		t.Fatal("serve status")
	}
	ac, off := powerFacts("Now drawing from 'AC Power'", " SleepDisabled\t\t1\n sleep 10")
	if !ac || !off {
		t.Fatal("ac / disabled", ac, off)
	}
	ac, off = powerFacts("Now drawing from 'Battery Power'", " sleep                10\n displaysleep 2")
	if ac || off {
		t.Fatal("battery", ac, off)
	}
}

func TestDoctorFindings(t *testing.T) {
	e := newEnv(t)
	f := doctor("127.0.0.1:1", e.devFile, e.srv.h.sock)
	got := map[string]string{}
	for _, x := range f {
		got[x.name] = x.level
	}
	if got["herdr"] == "" || got["bridge"] != "fail" || got["devices"] == "" {
		t.Fatal(f)
	}
}
