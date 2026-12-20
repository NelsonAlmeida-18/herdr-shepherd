package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type finding struct{ level, name, detail string } // level: ok | warn | fail

func run(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out)
}

func tailscaleBin() string {
	for _, p := range []string{"tailscale", "/usr/local/bin/tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"} {
		if b, err := exec.LookPath(p); err == nil {
			return b
		}
	}
	return ""
}

func parseTailscaleState(statusJSON string) string {
	var s struct{ BackendState string }
	if json.Unmarshal([]byte(statusJSON), &s) != nil || s.BackendState == "" {
		return "unknown"
	}
	return s.BackendState
}

func serveForwards(out, listen string) bool {
	port := listen[strings.LastIndex(listen, ":")+1:]
	return strings.Contains(out, "127.0.0.1:"+port) || strings.Contains(out, "localhost:"+port)
}

var sleepDisabledRe = regexp.MustCompile(`SleepDisabled\s+1`)

// powerFacts reads `pmset -g batt` and `pmset -g`: whether we are on AC, and whether sleep is disabled system-wide.
func powerFacts(batt, settings string) (onAC, sleepDisabled bool) {
	return strings.Contains(batt, "AC Power"), sleepDisabledRe.MatchString(settings)
}

func doctor(listen, devices, sock string) []finding {
	var f []finding
	add := func(level, name, detail string) { f = append(f, finding{level, name, detail}) }

	if err := checkSocket(sock); err != nil {
		add("fail", "herdr", err.Error()+" (is herdr running?)")
	} else if _, err := (herdr{sock}).call("agent.list", struct{}{}); err != nil {
		add("fail", "herdr", "socket exists but did not answer: "+err.Error())
	} else {
		add("ok", "herdr", "socket answers")
	}

	c := &http.Client{Timeout: 3 * time.Second}
	if resp, err := c.Get("http://" + listen + "/v1/agents"); err != nil {
		add("fail", "bridge", "not listening on "+listen+" (herdr-bridge install, or start it)")
	} else {
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			add("ok", "bridge", "running on "+listen+", refuses unsigned requests")
		} else {
			add("fail", "bridge", fmt.Sprintf("unsigned request got HTTP %d, expected 401", resp.StatusCode))
		}
	}

	if ds, err := loadDevices(devices); err != nil {
		add("warn", "devices", "no device file yet; run `herdr-bridge pair`")
	} else if len(ds) == 0 {
		add("warn", "devices", "no paired phone; run `herdr-bridge pair`")
	} else {
		add("ok", "devices", fmt.Sprintf("%d paired", len(ds)))
	}

	if ts := tailscaleBin(); ts == "" {
		add("warn", "tailscale", "not found; the phone needs it (or another private route) to reach this Mac")
	} else {
		switch st := parseTailscaleState(run(ts, "status", "--json")); st {
		case "Running":
			if serveForwards(run(ts, "serve", "status"), listen) {
				add("ok", "tailscale", "running and serving "+listen)
			} else {
				add("fail", "tailscale", "running but not serving the bridge; run `tailscale serve --bg "+listen[strings.LastIndex(listen, ":")+1:]+"`")
			}
		default:
			add("fail", "tailscale", "state "+st+"; start Tailscale or the phone cannot connect")
		}
	}

	if _, err := exec.LookPath("pmset"); err == nil {
		onAC, off := powerFacts(run("pmset", "-g", "batt"), run("pmset", "-g"))
		switch {
		case off:
			add("ok", "sleep", "system sleep is disabled; the Mac stays reachable (lid-closed behaviour still depends on power/display)")
		case onAC:
			add("warn", "sleep", "on AC: idle sleep is blocked only while `--keep-awake` runs; closing the lid still sleeps the Mac unless an external display is attached (clamshell mode)")
		default:
			add("warn", "sleep", "on battery: the Mac WILL sleep when idle or when the lid closes, and the phone loses it; plug in and use --keep-awake, or leave the lid open")
		}
	}
	if blueutilPath() == "" {
		add("warn", "bluetooth", "blueutil not installed: the lid-closed Bluetooth disconnect setting is unavailable (brew install blueutil)")
	} else {
		add("ok", "bluetooth", "blueutil found; the phone can turn on disconnecting audio devices when the lid closes")
	}
	if _, _, ok := parseBatt(run("pmset", "-g", "batt")); ok {
		if exec.Command("sudo", "-n", "-l", "/usr/bin/pmset", "disablesleep", "0").Run() == nil {
			add("ok", "low-battery", "sleep guard installed: the Mac can be put to sleep at low battery even with sleep disabled")
		} else {
			add("warn", "low-battery", "cannot override disabled sleep; run `sudo herdr-bridge install-guard` or the Mac may run its battery flat")
		}
	}
	return f
}

func doctorCmd(args []string) {
	listen, sock := "127.0.0.1:7777", defaultSocket()
	devices := filepath.Join(configDir(), "devices.json")
	bad := false
	for _, x := range doctor(listen, devices, sock) {
		mark := map[string]string{"ok": "ok  ", "warn": "warn", "fail": "FAIL"}[x.level]
		fmt.Printf("%s  %-10s %s\n", mark, x.name, x.detail)
		bad = bad || x.level == "fail"
	}
	if bad {
		os.Exit(1)
	}
}
