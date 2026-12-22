package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Low-battery safeguard, tuned by how long the battery will last rather than by a fixed percent: it
// measures the drain rate while on battery and warns at about 90 min left, lets working agents finish at
// about 45 min left (never below the --low-battery percent), and sleeps the Mac anyway at about 10 min / 5 %.
// It also sleeps an idle Mac on battery (no working agents, nobody at the keyboard, no phone request for
// --idle-sleep) instead of letting it drain dead, warns when the Mac is plugged in but still draining, and
// reports plug/unplug. After any wake it stays up for a while so a phone can reconnect.
// `pmset sleepnow` is refused while SleepDisabled is 1, so the fallback turns that off with sudo
// (see `sudo herdr-bridge install-guard`) and turns it back on when the Mac is charged or plugged in.
const (
	batFloor     = 5
	batRateSpan  = 10 * time.Minute // evidence needed before the drain rate is trusted
	batKeepSpan  = time.Hour
	batSleepWait = 5 * time.Minute // between failed sleep attempts
)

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
	batEarly   // warned at ~90 min left
	batWaiting // warned at ~45 min left, waiting for agents to finish
	batAsleep  // slept; latched until charged, plugged in or woken
)

type batSample struct {
	t   time.Time
	pct int
}

type lowBat struct {
	threshold int
	idleAfter time.Duration // sleep an idle Mac on battery after this long; 0 disables
	grace     time.Duration // quiet time needed before a low-battery sleep, so a wake leaves a window to connect
	every     time.Duration // poll interval; a longer gap between polls means the Mac slept
	mu        sync.Mutex
	pct       int
	onBattery bool
	have      bool
	state     int
	disabled  bool // we turned SleepDisabled off, so we turn it back on
	rate      float64
	samples   []batSample
	sampBat   bool
	wokeAt    time.Time
	lastBusy  time.Time
	lastStep  time.Time
	retryAt   time.Time
	failed    bool
	acWarned  bool
	conf      bool // power source confirmed over two polls
	confSet   bool
	flip      int

	read    func() (pct int, onBattery, ok bool)
	busy    func() bool
	present func() bool
	phone   func() time.Time // last signed phone request
	notify  func(title, msg string)
	dim     func()
	sleep   func() error
	restore func()
	hold    func()
	now     func() time.Time
}

// limits returns the percents for the early warning, the wait-for-idle band and the forced sleep.
func (b *lowBat) limits() (early, low, floor int) {
	per := func(min float64) int { return int(math.Ceil(b.rate * min / 60)) }
	low = max(b.threshold, min(50, per(45)))
	early = max(b.threshold+10, min(60, per(90)), low+5)
	floor = max(batFloor, per(10))
	return
}

func (b *lowBat) left() string {
	if b.rate <= 0 {
		return ""
	}
	return fmt.Sprintf(" (about %d min left)", int(float64(b.pct)/b.rate*60))
}

func (b *lowBat) step() {
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	pct, bat, ok := b.read()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pct, b.onBattery, b.have = pct, bat, ok
	if !ok {
		return
	}
	if b.lastStep.IsZero() {
		b.wokeAt = now // starting up counts as a wake
	}
	if !b.lastStep.IsZero() && b.every > 0 && now.Sub(b.lastStep) > 3*b.every {
		b.wokeAt, b.samples = now, nil // the Mac slept: keep it up a while, and don't average over the gap
		if b.state == batAsleep {
			b.state = batOK
		}
		if b.hold != nil {
			b.hold()
		}
	}
	b.lastStep = now
	if len(b.samples) > 0 && b.sampBat != bat {
		b.samples = nil
	}
	b.sampBat = bat
	b.samples = append(b.samples, batSample{now, pct})
	for len(b.samples) > 1 && now.Sub(b.samples[0].t) > batKeepSpan {
		b.samples = b.samples[1:]
	}
	b.rate = 0
	if f, l := b.samples[0], b.samples[len(b.samples)-1]; l.t.Sub(f.t) >= batRateSpan && f.pct-l.pct >= 2 {
		b.rate = float64(f.pct-l.pct) / l.t.Sub(f.t).Hours()
	}
	present := b.present()

	if !b.confSet {
		b.conf, b.confSet = bat, true
	} else if bat != b.conf {
		if b.flip++; b.flip >= 2 { // two polls in a row, so a loose cable doesn't page you
			b.conf, b.flip = bat, 0
			if !present {
				if bat {
					b.notify("Mac unplugged", fmt.Sprintf("Running on battery at %d%%.", pct))
				} else {
					b.notify("Mac plugged in", fmt.Sprintf("Back on AC power at %d%%.", pct))
				}
			}
		}
	} else {
		b.flip = 0
	}

	early, low, floor := b.limits()
	if !bat {
		if b.state != batOK && b.disabled {
			b.restore()
			b.disabled = false
		}
		b.state, b.failed = batOK, false
		if b.rate == 0 {
			b.acWarned = false
		} else if !b.acWarned {
			b.acWarned = true
			b.notify("Mac plugged in but draining", fmt.Sprintf("%d%% and falling about %.0f%%/h on AC. The charger may be too weak for the load.", pct, b.rate))
		}
		return
	}
	b.acWarned = false
	if pct > early+5 && b.state != batAsleep { // +5 hysteresis so a 1% wobble doesn't re-arm
		b.state = batOK
	}
	if b.state == batAsleep {
		return
	}
	busy := b.busy()
	if busy {
		b.lastBusy = now
	}
	if pct <= early && pct > low && b.state == batOK {
		b.notify("Mac battery low", fmt.Sprintf("%d%%%s and not charging. The Mac will sleep once agents are idle.", pct, b.left()))
		b.state = batEarly
		if !present {
			b.dim()
		}
	}
	if pct <= low && b.state < batWaiting {
		b.notify("Mac battery very low", fmt.Sprintf("%d%%%s. Agents will finish their current work, then the Mac sleeps.", pct, b.left()))
		b.state = batWaiting
	}
	if present {
		return
	}
	var why string
	last := b.lastBusy
	if p := b.phoneAt(); p.After(last) {
		last = p
	}
	if b.wokeAt.After(last) {
		last = b.wokeAt
	}
	quiet := func(d time.Duration) bool { return now.Sub(last) >= d }
	switch {
	case pct <= floor:
		why = "Battery critical. Plug in and wake it to continue."
	case b.state == batWaiting && !busy && quiet(b.grace):
		why = "Battery low and agents are idle. Plug in and wake it to continue."
	case b.idleAfter > 0 && !busy && quiet(b.idleAfter):
		why = fmt.Sprintf("Idle on battery (%d%%) with no phone connected, so the Mac sleeps to save it. Wake it to continue.", pct)
	default:
		return
	}
	if now.Before(b.retryAt) {
		return
	}
	if !b.failed {
		b.notify("Mac going to sleep", why)
	}
	if b.sleep() == nil {
		b.state, b.failed = batAsleep, false
		return
	}
	if !b.failed {
		b.notify("Mac could not sleep", "Run `sudo herdr-bridge install-guard` once so the bridge can override disabled sleep.")
	}
	b.failed, b.retryAt = true, now.Add(batSleepWait)
}

func (b *lowBat) phoneAt() time.Time {
	if b.phone == nil {
		return time.Time{}
	}
	return b.phone()
}

func (b *lowBat) status() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.have {
		return map[string]any{"available": false}
	}
	m := map[string]any{"available": true, "percent": b.pct, "on_battery": b.onBattery, "threshold": b.threshold, "state": []string{"ok", "low", "waiting", "asleep"}[b.state]}
	if b.rate > 0 && b.onBattery {
		m["eta_min"] = int(float64(b.pct) / b.rate * 60)
	}
	return m
}

func sudoPmset(args ...string) error {
	return exec.Command("sudo", append([]string{"-n", "/usr/bin/pmset"}, args...)...).Run()
}

func (s *server) lowBatLoop(b *lowBat, topic string, every time.Duration) {
	post := func(string, string, string, string) {}
	if topic != "" {
		post = httpPost(topic)
	}
	b.every = every
	b.read = func() (int, bool, bool) { return parseBatt(run("pmset", "-g", "batt")) }
	b.present = func() bool { return macIdle() < presentWithin }
	b.phone = func() time.Time { return time.Unix(0, s.lastReq.Load()) }
	b.notify = func(title, msg string) {
		s.log.Info("low_battery", "title", title)
		post(title, msg, "high", "")
	}
	b.dim = func() { exec.Command("pmset", "displaysleepnow").Run() }
	b.restore = func() { sudoPmset("disablesleep", "1") }
	b.hold = func() { // a scheduled wake is a dark wake that macOS ends in seconds; hold it open so the phone can connect
		go exec.Command("caffeinate", "-i", "-t", strconv.Itoa(int((b.idleAfter+b.grace).Seconds())+60)).Run()
	}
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
			return true // can't tell, so don't cut an agent off; the floor still applies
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

var (
	sudoUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
	checkinRe  = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

const sudoersPath = "/etc/sudoers.d/herdr-bridge"

// installGuardCmd lets the (unprivileged) bridge run exactly three pmset commands as root, nothing else.
// Run once: `sudo herdr-bridge install-guard [--checkin HH:MM]` (`--remove` undoes it). --checkin also
// schedules a daily wake (pmset repeat, wakes from sleep and hibernation, even on battery) so a sleeping Mac
// is reachable for a while at a time you pick; `--remove --checkin` cancels it (and any other repeat schedule).
func installGuardCmd(args []string) {
	if os.Geteuid() != 0 {
		fatal(fmt.Errorf("run with sudo: sudo herdr-bridge install-guard"))
	}
	var remove bool
	checkin := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--remove":
			remove = true
		case "--checkin":
			if i++; i < len(args) {
				checkin = args[i]
			}
			if !checkinRe.MatchString(checkin) {
				fatal(fmt.Errorf("--checkin wants a 24h time like 08:00"))
			}
		default:
			fatal(fmt.Errorf("unknown argument %q", args[i]))
		}
	}
	if remove {
		must(os.Remove(sudoersPath))
		fmt.Println("removed", sudoersPath)
		if checkin != "" {
			must(exec.Command("/usr/bin/pmset", "repeat", "cancel").Run())
			fmt.Println("cancelled the daily wake")
		}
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
	if checkin != "" {
		if out, err := exec.Command("/usr/bin/pmset", "repeat", "wakeorpoweron", "MTWRFSU", checkin+":00").CombinedOutput(); err != nil {
			fatal(fmt.Errorf("pmset repeat failed: %s", strings.TrimSpace(string(out))))
		}
		fmt.Println("the Mac will wake every day at", checkin, "and stay up for a few minutes so the phone can connect")
	}
	fmt.Println("installed", sudoersPath, "- the bridge can now sleep the Mac at low battery even when sleep is disabled")
}
