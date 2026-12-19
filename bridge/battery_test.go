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
	slept := 0
	b := &lowBat{
		threshold: 15,
		read:      func() (int, bool, bool) { return pct, bat, true },
		busy:      func() bool { return busy },
		present:   func() bool { return present },
		notify:    func(title, _ string) { notes = append(notes, title) },
		sleep:     func() error { slept++; return sleepErr },
	}
	step := func(p int) { pct = p; b.step() }

	step(30)
	if len(notes) != 0 {
		t.Fatal("alerted above threshold")
	}
	step(15)
	if len(notes) != 1 || slept != 0 {
		t.Fatal("expected one warning and no sleep while an agent is working", notes, slept)
	}
	step(14)
	if len(notes) != 1 || slept != 0 {
		t.Fatal("warned twice or slept while busy")
	}
	busy, present = false, true
	step(13)
	if slept != 0 {
		t.Fatal("slept on a Mac in use")
	}
	present = false
	step(12)
	if slept != 1 || len(notes) != 2 || b.state != 2 {
		t.Fatal("expected sleep once agents finished", slept, notes)
	}
	step(11)
	if slept != 1 {
		t.Fatal("slept again after wake")
	}
	bat = false // plugged in
	step(11)
	bat = true
	busy = true
	step(14)
	if len(notes) != 3 {
		t.Fatal("not re-armed after charging", notes)
	}
	step(batFloor) // floor sleeps even though an agent is still working
	if slept != 2 {
		t.Fatal("floor did not force sleep")
	}
	b.state, sleepErr = 1, errors.New("denied")
	step(4)
	if b.state != 1 {
		t.Fatal("failed sleep must retry")
	}
}
