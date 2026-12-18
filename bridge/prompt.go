package main

import (
	"regexp"
	"strings"
)

// pending is what an agent is asking, lifted from the visible screen so the phone can show the real
// question and the agent's own choices instead of guessing y/n.
type pending struct {
	Question string   `json:"question"`
	Context  string   `json:"context,omitempty"`
	Options  []option `json:"options"`
	Kind     string   `json:"kind"`              // command | edit | plan | question
	Command  string   `json:"command,omitempty"` // the shell command, when Kind is command
	Risk     *risk    `json:"risk"`
}

type option struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

var optionRe = regexp.MustCompile(`^\s*(?:[❯>›»*●]\s*)?(\d{1,2})[.)]\s+(\S.*?)\s*$`)

const (
	maxFooterLines = 5  // non-empty lines tolerated after the last option (hints, borders)
	maxContext     = 12 // lines of surrounding context returned
)

func boxTrim(l string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│┃║╭╮╰╯─━┌┐└┘|"))
}

// detectPending finds the last numbered menu on screen. It returns nil when there is none, so the
// clients fall back to plain Yes/No.
func detectPending(text string) *pending {
	lines := strings.Split(text, "\n")
	last := -1
	footer := 0
	for i := len(lines) - 1; i >= 0; i-- {
		if optionRe.MatchString(boxTrim(lines[i])) {
			last = i
			break
		}
		if boxTrim(lines[i]) != "" {
			if footer++; footer > maxFooterLines {
				return nil
			}
		}
	}
	if last < 0 {
		return nil
	}
	var opts []option
	first := last
	for i := last; i >= 0; i-- {
		t := boxTrim(lines[i])
		m := optionRe.FindStringSubmatch(t)
		if m == nil {
			if t == "" || len(opts) == 0 {
				break
			}
			continue // wrapped label line: skip, the number line is what counts
		}
		opts = append([]option{{Key: m[1], Label: clip(m[2], 120)}}, opts...)
		first = i
	}
	if len(opts) < 2 || opts[0].Key != "1" || len(opts) > 9 {
		return nil
	}
	for i, o := range opts {
		if o.Key != string(rune('1'+i)) {
			return nil
		}
	}
	var above []string
	for i := first - 1; i >= 0 && len(above) < maxContext+3; i-- {
		if t := boxTrim(lines[i]); t != "" {
			above = append([]string{t}, above...)
		}
	}
	p := &pending{Options: opts}
	// The last line ending in "?" is the question; fall back to the nearest line.
	qi := len(above) - 1
	for i := len(above) - 1; i >= 0 && i >= len(above)-3; i-- {
		if strings.HasSuffix(above[i], "?") {
			qi = i
			break
		}
	}
	if qi >= 0 {
		p.Question = clip(above[qi], 300)
		ctx := above[:qi]
		if len(ctx) > maxContext {
			ctx = ctx[len(ctx)-maxContext:]
		}
		p.Context = clip(strings.Join(ctx, "\n"), 1500)
	}
	classify(p)
	return p
}
