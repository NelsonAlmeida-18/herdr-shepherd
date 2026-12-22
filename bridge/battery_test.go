package main

import (
	"errors"
	"testing"
	"time"
)

func TestParseBatt(t *testing.T) {
	pct, bat, ok := parseBatt("Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t14%; discharging; 1:10 remaining present: true")
	if pct != 14 || !bat || !ok {
		t.Fatal(pct, bat, ok)
	}
	if _, bat, _ := parseBatt("Now drawing from 'AC Power'\n -InternalBattery-0\t61%; charging"); bat {
		t.Fatal("AC read as battery")
	}
	if _, _, ok := parseBatt("Now drawing from 'AC Power'\n"); ok {
		t.Fatal("desktop Mac has no battery")
	}
}

func TestLowBat(t *testing.T) {
	pct, bat, busy, present, sleepErr := 50, true, true, false, error(nil)
	var notes []string
	slept, dimmed, restored := 0, 0, 0
	b := &lowBat{
		threshold: 25,
		read:      func() (int, bool, bool) { return pct, bat, true },
		busy:      func() bool { return busy },
		present:   func() bool { return present },
		notify:    func(title, _ string) { notes = append(notes, title) },
		dim:       func() { dimmed++ },
		restore:   func() { restored++ },
	}
	b.sleep = func() error { slept++; b.disabled = true; return sleepErr }
	step := func(p int) { pct = p; b.step() }

	step(40)
	if len(notes) != 0 || b.status()["state"] != "ok" {
		t.Fatal("alerted above the early band")
	}
	step(35)
	if len(notes) != 1 || dimmed != 1 || slept != 0 || b.status()["state"] != "low" {
		t.Fatal("expected early warning and display off", notes, dimmed)
	}
	step(30)
	if len(notes) != 1 {
		t.Fatal("early warning repeated")
	}
	step(25)
	if len(notes) != 2 || slept != 0 || b.status()["state"] != "waiting" {
		t.Fatal("expected one warning and no sleep while an agent is working", notes, slept)
	}
	step(24)
	if len(notes) != 2 || slept != 0 {
		t.Fatal("warned twice or slept while busy")
	}
	busy, present = false, true
	step(23)
	if slept != 0 {
		t.Fatal("slept on a Mac in use")
	}
	present = false
	step(22)
	if slept != 1 || len(notes) != 3 || b.status()["state"] != "asleep" {
		t.Fatal("expected sleep once agents finished", slept, notes)
	}
	step(21)
	if slept != 1 {
		t.Fatal("slept again after wake")
	}
	bat = false // plugged in
	step(21)
	if restored != 1 || b.disabled {
		t.Fatal("SleepDisabled not restored on re-arm")
	}
	bat, busy = true, true
	step(25) // straight into the low band: warns and waits
	if len(notes) != 4 {
		t.Fatal("not re-armed after charging", notes)
	}
	step(batFloor) // floor sleeps even though an agent is still working
	if slept != 2 {
		t.Fatal("floor did not force sleep")
	}
	b.state, sleepErr = batWaiting, errors.New("denied")
	step(4)
	if b.state != batWaiting {
		t.Fatal("failed sleep must retry")
	}
}

func TestLowBatTimeAware(t *testing.T) {
	clock := time.Unix(1_000_000, 0)
	pct, bat, busy, present := 80, true, false, false
	var notes []string
	slept, held := 0, 0
	var phone time.Time
	b := &lowBat{threshold: 25, idleAfter: 15 * time.Minute, every: time.Hour,
		read:    func() (int, bool, bool) { return pct, bat, true },
		busy:    func() bool { return busy },
		present: func() bool { return present },
		phone:   func() time.Time { return phone },
		notify:  func(title, _ string) { notes = append(notes, title) },
		dim:     func() {}, restore: func() {}, hold: func() { held++ },
		now: func() time.Time { return clock }}
	b.sleep = func() error { slept++; return nil }
	step := func(d time.Duration, p int) { clock = clock.Add(d); pct = p; b.step() }

	step(0, 80)
	step(5*time.Minute, 80)
	if slept != 0 {
		t.Fatal("idle sleep before the idle time")
	}
	phone = clock
	step(14*time.Minute, 79)
	if slept != 0 {
		t.Fatal("a phone request must hold the Mac awake")
	}
	step(2*time.Minute, 79)
	if slept != 1 || b.status()["state"] != "asleep" {
		t.Fatal("idle on battery with no phone must sleep", slept)
	}
	step(5*time.Hour, 70) // long gap: the Mac slept and was woken
	if held != 1 || b.status()["state"] != "ok" {
		t.Fatal("a wake must hold the Mac up and re-arm", held)
	}
	step(5*time.Minute, 70)
	if slept != 1 {
		t.Fatal("slept again inside the wake window")
	}

	// a fast drain (60 %/h) moves the bands up: waiting starts at 45 %, not 25 %
	b.samples, b.state, slept, notes = nil, batOK, 0, nil
	b.wokeAt, phone = clock, clock
	busy = true
	step(0, 70)
	for i := 1; i <= 5; i++ {
		step(5*time.Minute, 70-5*i) // 60 %/h
	}
	if b.rate < 50 || b.state < batWaiting {
		t.Fatal("expected the rate to widen the bands", b.rate, b.state, notes)
	}
	if e, _ := b.status()["eta_min"].(int); e <= 0 || e > 60 {
		t.Fatal("expected an ETA", b.status())
	}
}

func TestLowBatACDrainAndNotices(t *testing.T) {
	clock := time.Unix(1_000_000, 0)
	pct, bat := 60, false
	var notes []string
	b := &lowBat{threshold: 25, every: time.Hour,
		read:    func() (int, bool, bool) { return pct, bat, true },
		busy:    func() bool { return false },
		present: func() bool { return false },
		notify:  func(title, _ string) { notes = append(notes, title) },
		dim:     func() {}, restore: func() {}, hold: func() {}, sleep: func() error { return nil },
		now: func() time.Time { return clock }}
	step := func(d time.Duration, p int) { clock = clock.Add(d); pct = p; b.step() }
	step(0, 60)
	step(11*time.Minute, 60)
	if len(notes) != 0 {
		t.Fatal("steady AC must be quiet", notes)
	}
	step(time.Minute, 57)
	step(11*time.Minute, 54)
	step(time.Minute, 53)
	if len(notes) != 1 || notes[0] != "Mac plugged in but draining" {
		t.Fatal("expected one AC-drain warning", notes)
	}
	bat = true
	step(30*time.Second, 53)
	if len(notes) != 1 {
		t.Fatal("one poll is not a plug change")
	}
	step(30*time.Second, 53)
	if len(notes) != 2 || notes[1] != "Mac unplugged" {
		t.Fatal("expected unplugged notice", notes)
	}
}

func TestLowBatSleepFailureDoesNotSpam(t *testing.T) {
	clock := time.Unix(1_000_000, 0)
	var notes []string
	tries := 0
	b := &lowBat{threshold: 25, every: 30 * time.Second,
		read:    func() (int, bool, bool) { return 4, true, true },
		busy:    func() bool { return false },
		present: func() bool { return false },
		notify:  func(title, _ string) { notes = append(notes, title) },
		dim:     func() {}, restore: func() {}, hold: func() {},
		sleep: func() error { tries++; return errors.New("denied") },
		now:   func() time.Time { return clock }}
	for i := 0; i < 8; i++ {
		clock = clock.Add(30 * time.Second)
		b.step()
	}
	if tries != 1 {
		t.Fatal("must back off between sleep attempts", tries)
	}
	if n := len(notes); n > 4 {
		t.Fatal("notification spam", notes)
	}
}
