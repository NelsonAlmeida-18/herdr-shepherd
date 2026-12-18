package main

import (
	"regexp"
	"strings"
)

// risk is a hint for the person approving, not a security boundary. Only "low" is ever acted on
// automatically (see autoapprove.go), and it is an allowlist: anything not recognised is "medium".
type risk struct {
	Level string   `json:"level"` // low | medium | high
	Tags  []string `json:"tags,omitempty"`
}

var (
	cmdHeaderRe = regexp.MustCompile(`(?i)^(bash command|shell command|run shell command|run command|command)$`)
	editRe      = regexp.MustCompile(`(?i)\b(edit|create|write|overwrite|update|modify|delete)\b.*\b(file|files)\b|make this edit|create .+\?$`)

	highRisk = []struct {
		tag string
		re  *regexp.Regexp
	}{
		{"destructive", regexp.MustCompile(`(?i)(^|[\s;&|(])(rm|rmdir|shred|mkfs|dd|truncate|unlink)\s|git\s+(reset\s+--hard|clean|checkout\s+--|branch\s+-d|stash\s+(drop|clear))|drop\s+(table|database)|delete\s+from|>\s*/dev/`)},
		{"privileged", regexp.MustCompile(`(?i)(^|[\s;&|(])(sudo|su|doas|chmod|chown|launchctl|systemctl)\s`)},
		{"publishes", regexp.MustCompile(`(?i)git\s+push|--force|npm\s+publish|terraform\s+(apply|destroy)|kubectl\s+(apply|delete)|docker\s+push|gh\s+(pr\s+merge|release|repo\s+delete)`)},
		{"runs downloaded code", regexp.MustCompile(`(?i)(curl|wget)[^|\n]*\|\s*(sudo\s+)?(sh|bash|zsh|python)`)},
		{"touches secrets", regexp.MustCompile(`(?i)\.env\b|\.ssh\b|id_rsa|id_ed25519|\.aws\b|credentials|\.npmrc|\.netrc|\.pem\b|keychain`)},
	}
	medRisk = []struct {
		tag string
		re  *regexp.Regexp
	}{
		{"network", regexp.MustCompile(`(?i)(^|[\s;&|(])(curl|wget|ssh|scp|rsync|nc|ncat|telnet|ftp)\s`)},
		{"installs", regexp.MustCompile(`(?i)(npm|pnpm|yarn|pip3?|brew|go|cargo|gem|apt|apt-get)\s+(install|add|get)\b`)},
		{"runs scripts", regexp.MustCompile(`(?i)(^|[\s;&|(])(sh|bash|zsh|python3?|node|ruby|perl|make|npm\s+run|npx)\s`)},
	}

	shellMeta = regexp.MustCompile("[;&|<>`$(){}\\\\!\n\r]")

	readOnlyCmds = map[string]bool{"ls": true, "cat": true, "pwd": true, "head": true, "tail": true, "wc": true,
		"grep": true, "du": true, "df": true, "which": true, "whoami": true}
	readOnlyGit = map[string]bool{"status": true, "diff": true, "log": true, "show": true, "rev-parse": true, "ls-files": true}
	// flags that make an otherwise read-only git command write a file or run a program
	gitUnsafeFlag = []string{"--output", "--ext-diff", "--textconv", "--open-files-in-pager", "-O", "--no-index", "--exec"}
)

// commandOf returns the shell command a Bash-style prompt is asking about, taken from the last
// command header above the question. ok is false when the layout isn't the expected
// "header, command, optional one-line description" shape, so nothing unusual is trusted as read-only.
func commandOf(context string) (cmd string, ok bool) {
	lines := strings.Split(context, "\n")
	hdr := -1
	for i, l := range lines {
		if cmdHeaderRe.MatchString(strings.TrimSpace(l)) {
			hdr = i
		}
	}
	if hdr < 0 {
		return "", false
	}
	var rest []string
	for _, l := range lines[hdr+1:] {
		if t := strings.TrimSpace(l); t != "" {
			rest = append(rest, t)
		}
	}
	if len(rest) == 0 || len(rest) > 2 {
		return "", false
	}
	return rest[0], true
}

// readOnlyCommand is a strict allowlist: a single simple command, no shell syntax, no paths outside
// the working folder, no credential-looking arguments.
func readOnlyCommand(cmd string) bool {
	if cmd == "" || len(cmd) > 200 || shellMeta.MatchString(cmd) {
		return false
	}
	f := strings.Fields(cmd)
	for _, a := range f[1:] {
		if strings.HasPrefix(a, "/") || strings.HasPrefix(a, "~") || strings.Contains(a, "..") || secretPath(a) {
			return false
		}
	}
	switch {
	case f[0] == "git":
		if len(f) < 2 || !readOnlyGit[f[1]] {
			return false
		}
		for _, a := range f[2:] {
			for _, bad := range gitUnsafeFlag {
				if strings.HasPrefix(a, bad) {
					return false
				}
			}
		}
		return true
	case readOnlyCmds[f[0]]:
		return true
	}
	return false
}

func classify(p *pending) {
	var body []string
	for _, l := range strings.Split(p.Context, "\n") {
		if !cmdHeaderRe.MatchString(strings.TrimSpace(l)) {
			body = append(body, l)
		}
	}
	all := p.Question + "\n" + strings.Join(body, "\n")
	cmd, hasCmd := commandOf(p.Context)
	for _, o := range p.Options {
		if strings.Contains(strings.ToLower(o.Label), "keep planning") || strings.Contains(strings.ToLower(o.Label), "auto-accept") {
			p.Kind = "plan"
		}
	}
	switch {
	case p.Kind == "plan":
	case hasCmd:
		p.Kind = "command"
		p.Command = clip(cmd, 200)
	case editRe.MatchString(p.Question):
		p.Kind = "edit"
	default:
		p.Kind = "question"
	}
	r := &risk{Level: "medium"}
	for _, h := range highRisk {
		if h.re.MatchString(all) {
			r.Level = "high"
			r.Tags = append(r.Tags, h.tag)
		}
	}
	if r.Level != "high" {
		for _, m := range medRisk {
			if m.re.MatchString(all) {
				r.Tags = append(r.Tags, m.tag)
			}
		}
		if p.Kind == "command" && len(r.Tags) == 0 && readOnlyCommand(cmd) {
			r.Level, r.Tags = "low", []string{"read-only"}
		}
	}
	if p.Kind == "edit" && r.Level == "medium" {
		r.Tags = append(r.Tags, "edits files")
	}
	p.Risk = r
}
