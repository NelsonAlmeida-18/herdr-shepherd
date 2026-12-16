package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ansi = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)

// Best-effort: catches common token shapes, not arbitrary secrets.
var secrets = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)` +
	`|\b(sk-[A-Za-z0-9_-]{20,}|gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|AKIA[0-9A-Z]{16}|xox[baprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})\b` +
	`|(?i:bearer\s+[A-Za-z0-9._~+/=-]{20,})`)

// cleanScreen removes escape sequences and control characters, then redacts token-like strings.
func cleanScreen(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	s = ansi.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r == '\r' {
			return -1
		}
		if unicode.IsControl(r) || r == '\u202e' || r == '\u2066' || r == '\u2067' || r == '\u2068' || r == '\u2069' || r == '\u202a' || r == '\u202b' || r == '\u202c' || r == '\u202d' {
			return -1 // incl. bidi overrides that can disguise text in the UI
		}
		return r
	}, s)
	return secrets.ReplaceAllString(s, "[redacted]")
}

var allowedKeys = map[string]bool{
	"enter": true, "esc": true, "y": true, "n": true, "tab": true, "shift+tab": true,
	"up": true, "down": true, "left": true, "right": true, "ctrl+c": true,
	"1": true, "2": true, "3": true, "4": true, "5": true, "6": true, "7": true, "8": true, "9": true,
}

const maxPromptBytes = 4000

// validPrompt rejects control characters (ESC etc.) that could be interpreted by the agent's terminal.
func validPrompt(s string) bool {
	if s == "" || len(s) > maxPromptBytes || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return false
		}
		// invisible format chars (bidi overrides, zero-width, tag chars); ZWJ stays for emoji
		if unicode.Is(unicode.Cf, r) && r != '\u200d' {
			return false
		}
	}
	return true
}
