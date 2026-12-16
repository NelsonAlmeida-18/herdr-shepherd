package main

import "testing"

func TestDetectPending(t *testing.T) {
	claude := "● Bash(rm -rf build)\n\n╭──────────────────────────╮\n│ Bash command             │\n│   rm -rf build           │\n│ Delete the build dir     │\n│ Do you want to proceed?  │\n│ ❯ 1. Yes                 │\n│   2. Yes, and don't ask  │\n│      again for rm        │\n│   3. No, tell Claude     │\n╰──────────────────────────╯\n  Esc to cancel"
	p := detectPending(claude)
	if p == nil || len(p.Options) != 3 {
		t.Fatalf("want 3 options, got %+v", p)
	}
	if p.Question != "Do you want to proceed?" || p.Options[0].Key != "1" || p.Options[2].Label != "No, tell Claude" {
		t.Errorf("bad parse: %+v", p)
	}
	if p.Context == "" {
		t.Error("expected the command as context")
	}
}

func TestDetectPendingRejects(t *testing.T) {
	cases := map[string]string{
		"plain output":             "building...\nall done\n$ ",
		"single numbered line":     "Steps:\n1. install\n$ ",
		"list not starting at 1":   "Pick:\n2. a\n3. b\n",
		"stale menu in scrollback": "Proceed?\n1. Yes\n2. No\na\nb\nc\nd\ne\nf\n$ ",
		"gap in numbering":         "Pick?\n1. a\n3. c\n",
	}
	for name, in := range cases {
		if p := detectPending(in); p != nil {
			t.Errorf("%s: expected nil, got %+v", name, p)
		}
	}
}

func TestDetectPendingBounds(t *testing.T) {
	long := ""
	for i := 0; i < 400; i++ {
		long += "x"
	}
	p := detectPending("Really?\n1. " + long + "\n2. No\n")
	if p == nil || len(p.Options[0].Label) > 120 {
		t.Fatalf("label not clipped: %+v", p)
	}
}
