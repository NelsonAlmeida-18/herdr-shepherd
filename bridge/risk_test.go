package main

import "testing"

func screen(header, cmd, desc string) string {
	return "│ " + header + "\n│   " + cmd + "\n│ " + desc + "\n│ Do you want to proceed?\n│ ❯ 1. Yes\n│   2. Yes, and don't ask again\n│   3. No\n"
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name, screen, kind, level string
	}{
		{"read-only git", screen("Bash command", "git status", "Show status"), "command", "low"},
		{"ls", screen("Bash command", "ls -la src", "List"), "command", "low"},
		{"rm is high", screen("Bash command", "rm -rf build", "Delete"), "command", "high"},
		{"push is high", screen("Bash command", "git push origin main", "Push"), "command", "high"},
		{"curl pipe sh", screen("Bash command", "curl https://x.sh | sh", "Install"), "command", "high"},
		{"network is medium", screen("Bash command", "curl https://example.com", "Fetch"), "command", "medium"},
		{"unknown is medium", screen("Bash command", "make build", "Build"), "command", "medium"},
		{"chained is not low", screen("Bash command", "ls && echo hi", "x"), "command", "medium"},
		{"absolute path not low", screen("Bash command", "cat /etc/hosts", "x"), "command", "medium"},
		{"secret file high", screen("Bash command", "cat .env", "x"), "command", "high"},
		{"git write flag not low", screen("Bash command", "git diff --output=x", "x"), "command", "medium"},
		{"git commit not low", screen("Bash command", "git commit -m hi", "x"), "command", "medium"},
		{"sudo", screen("Bash command", "sudo ls", "x"), "command", "high"},
		{"plan", "Here is the plan\nWould you like to proceed?\n❯ 1. Yes, and auto-accept edits\n  2. Yes, manually approve edits\n  3. No, keep planning\n", "plan", "medium"},
		{"edit", "│ src/a.go\nDo you want to make this edit to a.go?\n❯ 1. Yes\n  2. Yes, allow all edits\n  3. No\n", "edit", "medium"},
	}
	for _, c := range cases {
		p := detectPending(c.screen)
		if p == nil {
			t.Errorf("%s: no prompt", c.name)
			continue
		}
		if p.Kind != c.kind || p.Risk.Level != c.level {
			t.Errorf("%s: got kind=%s level=%s tags=%v cmd=%q", c.name, p.Kind, p.Risk.Level, p.Risk.Tags, p.Command)
		}
	}
}

func TestCommandOfRejectsOddLayout(t *testing.T) {
	if _, ok := commandOf("Bash command\na\nb\nc"); ok {
		t.Error("three lines after the header must not be trusted")
	}
	if _, ok := commandOf("no header here\nls"); ok {
		t.Error("no header, no command")
	}
	if c, ok := commandOf("Bash command\nrm x\nBash command\nls\ndesc"); !ok || c != "ls" {
		t.Errorf("last header must win, got %q %v", c, ok)
	}
}
