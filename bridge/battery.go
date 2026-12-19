package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"time"
)

// Low-battery safeguard: at --low-battery percent on battery power, push a notice to the phones, let
// working agents finish their current prompt, then put the Mac to sleep. It never sleeps the Mac while
// you are using it, and sleeps anyway at batFloor so a long run can't drain the battery dead.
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

type lowBat struct {
	threshold int
	state     int // 0 normal, 1 warned and waiting for agents, 2 asleep (latched until charged or plugged in)
	read      func() (pct int, onBattery, ok bool)
	busy      func() bool
	present   func() bool
	notify    func(title, msg string)
	sleep     func() error
}

func (b *lowBat) step() {
	pct, bat, ok := b.read()
	if !ok {
		return
	}
	if !bat || pct > b.threshold+5 { // +5 hysteresis so 15/16/15 doesn't re-arm
		b.state = 0
		return
	}
	if pct > b.threshold || b.state == 2 {
		return
	}
	if b.state == 0 {
		b.notify("Mac battery low", fmt.Sprintf("%d%%. Agents will finish their current work, then the Mac sleeps.", pct))
		b.state = 1
	}
	if b.present() || (b.busy() && pct > batFloor) {
		return
	}
	b.notify("Mac going to sleep", "Battery low and agents are idle. Plug in and wake it to continue.")
	if b.sleep() == nil {
		b.state = 2
	}
}

func (s *server) lowBatLoop(threshold int, topic string, every time.Duration) {
	post := func(string, string, string, string) {}
	if topic != "" {
		post = httpPost(topic)
	}
	b := &lowBat{
		threshold: threshold,
		read:      func() (int, bool, bool) { return parseBatt(run("pmset", "-g", "batt")) },
		present:   func() bool { return macIdle() < presentWithin },
		notify: func(title, msg string) {
			s.log.Info("low_battery", "title", title)
			post(title, msg, "high", "")
		},
		sleep: func() error { return exec.Command("pmset", "sleepnow").Run() },
		busy: func() bool {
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
		},
	}
	for range time.Tick(every) {
		b.step()
	}
}
