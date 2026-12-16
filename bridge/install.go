package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const launchLabel = "dev.herdrmobile.bridge"

func plistPath() string {
	return filepath.Join(os.Getenv("HOME"), "Library", "LaunchAgents", launchLabel+".plist")
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// installCmd registers a per-user launchd agent that starts at login and restarts until herdr's socket exists.
// `install [--keep-awake]` / `uninstall`. Extra flags are passed through to the daemon.
func installCmd(args []string) {
	exe, err := os.Executable()
	must(err)
	exe, err = filepath.EvalSymlinks(exe)
	must(err)

	dir := configDir()
	must(os.MkdirAll(dir, 0o700))
	devs := filepath.Join(dir, "devices.json")
	if _, err := os.Stat(devs); os.IsNotExist(err) {
		must(os.WriteFile(devs, []byte("[]\n"), 0o600))
	}

	var pa bytes.Buffer
	for _, a := range append([]string{exe}, args...) {
		fmt.Fprintf(&pa, "    <string>%s</string>\n", esc(a))
	}
	env := ""
	if p := os.Getenv("HERDR_SOCKET_PATH"); p != "" {
		env = fmt.Sprintf("  <key>EnvironmentVariables</key><dict><key>HERDR_SOCKET_PATH</key><string>%s</string></dict>\n", esc(p))
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array>
%s  </array>
%s  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>10</integer>
  <key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`, launchLabel, pa.String(), env, esc(filepath.Join(dir, "bridge.log")))

	must(os.MkdirAll(filepath.Dir(plistPath()), 0o755))
	must(os.WriteFile(plistPath(), []byte(plist), 0o600)) // may hold the ntfy topic
	must(os.Chmod(plistPath(), 0o600))                    // WriteFile keeps the mode of an existing file
	// bootout first so re-running install picks up changed flags
	exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), launchLabel)).Run()
	out, err := exec.Command("launchctl", "bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), plistPath()).CombinedOutput()
	if err != nil {
		fatal(fmt.Errorf("launchctl bootstrap: %v: %s", err, out))
	}
	fmt.Println("installed", plistPath())
	fmt.Println("next: tailscale serve --bg 7777   (then pair the phone; logs: " + filepath.Join(dir, "bridge.log") + ")")
}

func uninstallCmd() {
	exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), launchLabel)).Run()
	if err := os.Remove(plistPath()); err != nil && !os.IsNotExist(err) {
		fatal(err)
	}
	fmt.Println("uninstalled (devices and audit log kept in", configDir()+")")
}
