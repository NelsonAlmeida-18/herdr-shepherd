package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Low-battery safeguard. On battery power: at threshold+10 % warn the phones and turn the display off;
// at threshold % warn again, let working agents finish their current prompt, then sleep the Mac. It never
// sleeps the Mac while you are using it, and sleeps anyway at batFloor so a long run can't drain it dead.
// `pmset sleepnow` is refused while SleepDisabled is 1, so the fallback turns that off with sudo
// (see `sudo herdr-bridge install-guard`) and turns it back on when the Mac is charged or plugged in.
const batFloor = 5

var (
	batPctRe  = regexp.MustCompile(`(\d+)%`)
	batCellRe = regexp.MustCompile(`Battery Power`)
)

// parseBatt reads `pmset -g batt`; ok is false on Macs without a battery.
func parseBatt(out string) (pct int, onBattery, ok bool) {
	m := batPctRe.FindStringSubmatch(out)
	if m == nil {
		return 0, false, false
	}
	fmt.Sscan(m[1], &pct)
	return pct, batCellRe.MatchString(out), true
}

const (
	batOK      = iota
	batEarly   // warned at threshold+10
	batWaiting // warned at threshold, waiting for agents to finish
	batAsleep  // slept; latched until charged or plugged in
)

type lowBat struct {
	threshold int
	mu        sync.Mutex
	pct       int
	onBattery bool
	have      bool
	state     int
	disabled  bool // we turned SleepDisabled off, so we turn it back on
	read      func() (pct int, onBattery, ok bool)
	busy      func() bool
	present   func() bool
	notify    func(title, msg string)
	dim       func()
	sleep     func() error
	restore   func()
}

func (b *lowBat) step() {
	pct, bat, ok := b.read()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pct, b.onBattery, b.have = pct, bat, ok
	if !ok {
		return
	}
	early := b.threshold + 10
	if !bat || pct > early+5 { // +5 hysteresis so a 1% wobble doesn't re-arm
		if b.state != batOK && b.disabled {
			b.restore()
			b.disabled = false
		}
		b.state = batOK
		return
	}
	if b.state == batAsleep {
		return
	}
	if pct > b.threshold {
		if b.state == batOK && pct <= early {
			b.notify("Mac battery low", fmt.Sprintf("%d%% and not charging. The Mac will sleep at %d%% once agents are idle.", pct, b.threshold))
			b.state = batEarly
			if !b.present() {
				b.dim()
			}
		}
		return
	}
	if b.state < batWaiting {
		b.notify("Mac battery very low", fmt.Sprintf("%d%%. Agents will finish their current work, then the Mac sleeps.", pct))
		b.state = batWaiting
	}
	if b.present() || (b.busy() && pct > batFloor) {
		return
	}
	b.notify("Mac going to sleep", "Battery low and agents are idle. Plug in and wake it to continue.")
	if b.sleep() == nil {
		b.state = batAsleep
	}
}

func (b *lowBat) status() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.have {
		return map[string]any{"available": false}
	}
	return map[string]any{"available": true, "percent": b.pct, "on_battery": b.onBattery, "threshold": b.threshold, "state": []string{"ok", "low", "waiting", "asleep"}[b.state]}
}

func sudoPmset(args ...string) error {
	return exec.Command("sudo", append([]string{"-n", "/usr/bin/pmset"}, args...)...).Run()
}

func (s *server) lowBatLoop(b *lowBat, topic string, every time.Duration) {
	post := func(string, string, string, string) {}
	if topic != "" {
		post = httpPost(topic)
	}
	b.read = func() (int, bool, bool) { return parseBatt(run("pmset", "-g", "batt")) }
	b.present = func() bool { return macIdle() < presentWithin }
	b.notify = func(title, msg string) {
		s.log.Info("low_battery", "title", title)
		post(title, msg, "high", "")
	}
	b.dim = func() { exec.Command("pmset", "displaysleepnow").Run() }
	b.restore = func() { sudoPmset("disablesleep", "1") }
	b.sleep = func() error {
		if exec.Command("pmset", "sleepnow").Run() == nil {
			return nil
		}
		if sudoPmset("disablesleep", "0") == nil {
			b.disabled = true
		}
		return sudoPmset("sleepnow")
	}
	b.busy = func() bool {
		as, err := s.agents()
		if err != nil {
			return true // can't tell, so don't cut an agent off; batFloor still applies
		}
		for _, raw := range as {
			var x struct {
				Status string `json:"agent_status"`
			}
			if json.Unmarshal(raw, &x) == nil && x.Status == "working" {
				return true
			}
		}
		return false
	}
	for range time.Tick(every) {
		b.step()
	}
}

var sudoUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)

const sudoersPath = "/etc/sudoers.d/herdr-bridge"

// installGuardCmd lets the (unprivileged) bridge run exactly three pmset commands as root, nothing else.
// Run once: `sudo herdr-bridge install-guard` (`--remove` undoes it).
func installGuardCmd(args []string) {
	if os.Geteuid() != 0 {
		fatal(fmt.Errorf("run with sudo: sudo herdr-bridge install-guard"))
	}
	if len(args) > 0 && args[0] == "--remove" {
		must(os.Remove(sudoersPath))
		fmt.Println("removed", sudoersPath)
		return
	}
	user := os.Getenv("SUDO_USER")
	if !sudoUserRe.MatchString(user) {
		fatal(fmt.Errorf("run it through sudo from your own account (SUDO_USER=%q)", user))
	}
	rule := fmt.Sprintf("%s ALL=(root) NOPASSWD: /usr/bin/pmset sleepnow, /usr/bin/pmset disablesleep 0, /usr/bin/pmset disablesleep 1\n", user)
	tmp := sudoersPath + ".tmp"
	must(os.WriteFile(tmp, []byte(rule), 0o440))
	if out, err := exec.Command("/usr/sbin/visudo", "-cf", tmp).CombinedOutput(); err != nil {
		os.Remove(tmp)
		fatal(fmt.Errorf("sudoers check failed: %s", strings.TrimSpace(string(out))))
	}
	must(os.Rename(tmp, sudoersPath))
	fmt.Println("installed", sudoersPath, "- the bridge can now sleep the Mac at low battery even when sleep is disabled")
}
