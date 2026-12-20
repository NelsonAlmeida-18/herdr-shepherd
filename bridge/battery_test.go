package main

import (
	"errors"
	"testing"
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
