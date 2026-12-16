package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"rsc.io/qr"
)

// pairing is a single-use, short-lived enrollment offer written by `herdr-bridge pair`.
// Only the hash of the token is stored. While no unexpired file exists, /v1/enroll refuses everything.
type pairing struct {
	Hash  string `json:"hash"` // hex sha256 of the token
	Exp   int64  `json:"exp"`
	Scope string `json:"scope"` // highest scope this pairing may grant
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func readPairing(path string, now time.Time) (*pairing, error) {
	if err := checkPrivate(path); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p pairing
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if now.Unix() > p.Exp {
		os.Remove(path)
		return nil, fmt.Errorf("expired")
	}
	return &p, nil
}

type enrollReq struct {
	Token    string `json:"token"`
	ReadID   string `json:"read_id"`
	ReadPub  string `json:"read_pub"`
	WriteID  string `json:"write_id"`
	WritePub string `json:"write_pub"`
}

// enroll is the only unauthenticated endpoint. It is inert unless the host ran `herdr-bridge pair` in the last few minutes.
func (s *server) enroll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	now := s.now()
	deny := func(why string) {
		s.log.Warn("enroll_failed", "remote", r.RemoteAddr, "why", why)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
	if !s.enrollRate.allow(now) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}
	var in enrollReq
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.enrollMu.Lock()
	defer s.enrollMu.Unlock()
	p, err := readPairing(s.pairingPath, now)
	if err != nil {
		deny("no_open_pairing")
		return
	}
	if len(in.Token) < 16 || len(in.Token) > 64 || subtle.ConstantTimeCompare([]byte(hashToken(in.Token)), []byte(p.Hash)) != 1 {
		deny("bad_token")
		return
	}
	// The token is valid from here on; it is burned even if the rest fails, so it can never be retried.
	os.Remove(s.pairingPath)
	bad := func(msg string, code int) {
		s.log.Warn("enroll_rejected", "remote", r.RemoteAddr, "why", msg)
		writeJSON(w, code, map[string]string{"error": msg})
	}
	if !idRe.MatchString(in.ReadID) {
		bad("bad_id", 400)
		return
	}
	if _, err := parsePub(in.ReadPub); err != nil {
		bad("bad_key", 400)
		return
	}
	add := []device{{ID: in.ReadID, Scope: scopeRead, Pub: in.ReadPub}}
	if in.WritePub != "" {
		if p.Scope != scopeWrite {
			bad("scope_not_allowed", 403)
			return
		}
		if !idRe.MatchString(in.WriteID) || in.WriteID == in.ReadID {
			bad("bad_id", 400)
			return
		}
		if _, err := parsePub(in.WritePub); err != nil {
			bad("bad_key", 400)
			return
		}
		add = append(add, device{ID: in.WriteID, Scope: scopeWrite, Pub: in.WritePub})
	}
	ds, err := loadDevices(s.devices.path)
	if err != nil {
		bad("server_error", 500)
		return
	}
	for _, d := range ds {
		for _, n := range add {
			if d.ID == n.ID {
				bad("already_paired", 409)
				return
			}
		}
	}
	if err := writeDevices(s.devices.path, append(ds, add...)); err != nil {
		bad("server_error", 500)
		return
	}
	ids := make([]string, len(add))
	for i, d := range add {
		ids[i] = d.ID
	}
	s.log.Info("enrolled", "remote", r.RemoteAddr, "ids", ids)
	writeJSON(w, http.StatusOK, map[string]any{"status": "paired", "ids": ids})
}

func writeDevices(path string, ds []device) error {
	b, _ := json.MarshalIndent(ds, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// tailnetURL asks the local Tailscale for this machine's MagicDNS name.
func tailnetURL() (string, error) {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return "", fmt.Errorf("tailscale not available (%v); pass --url", err)
	}
	var st struct{ Self struct{ DNSName string } }
	if json.Unmarshal(out, &st) != nil || st.Self.DNSName == "" {
		return "", fmt.Errorf("no MagicDNS name found; pass --url")
	}
	return "https://" + strings.TrimSuffix(st.Self.DNSName, "."), nil
}

func pairCmd(args []string) {
	fs := flag.NewFlagSet("pair", flag.ExitOnError)
	path := fs.String("pairing", filepath.Join(configDir(), "pairing.json"), "pairing offer file")
	devs := fs.String("devices", filepath.Join(configDir(), "devices.json"), "devices file")
	scope := fs.String("scope", scopeWrite, "highest scope the phone may get: read|write")
	ttl := fs.Duration("ttl", 5*time.Minute, "how long the QR code stays valid (max 15m)")
	base := fs.String("url", "", "address the phone will use (default: this machine's Tailscale name)")
	text := fs.Bool("text", false, "also print the pairing code as text")
	fs.Parse(args)
	if *scope != scopeRead && *scope != scopeWrite {
		fatal(fmt.Errorf("--scope must be read or write"))
	}
	if *ttl <= 0 || *ttl > 15*time.Minute {
		fatal(fmt.Errorf("--ttl must be between 1s and 15m"))
	}
	if *base == "" {
		u, err := tailnetURL()
		must(err)
		*base = u
	}
	if u, err := url.Parse(*base); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		fatal(fmt.Errorf("--url must be an http(s) address"))
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	exp := time.Now().Add(*ttl)
	b, _ := json.Marshal(pairing{Hash: hashToken(token), Exp: exp.Unix(), Scope: *scope})
	must(os.MkdirAll(filepath.Dir(*path), 0o700))
	tmp := *path + ".tmp"
	must(os.WriteFile(tmp, b, 0o600))
	must(os.Rename(tmp, *path))

	code := "herdrbridge://pair?u=" + url.QueryEscape(*base) + "&t=" + token
	q, err := qr.Encode(code, qr.M)
	must(err)
	fmt.Print(renderQR(q))
	fmt.Printf("\nScan with the Herdr app (Pair → Scan QR code). Valid until %s, single use, grants %s access.\n", exp.Format("15:04:05"), *scope)
	if *text {
		fmt.Println("Pairing code:", code)
	}
	fmt.Println("Waiting for the phone… (Ctrl-C cancels)")

	cancel := make(chan os.Signal, 1)
	signal.Notify(cancel, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP) // closing the popup must also withdraw the offer
	for {
		select {
		case <-cancel:
			os.Remove(*path)
			fmt.Println("\ncancelled, pairing offer removed")
			return
		case <-time.After(time.Second):
		}
		if _, err := os.Stat(*path); err != nil {
			fmt.Println("Phone paired. Devices:")
			ds, err := loadDevices(*devs)
			must(err)
			for _, d := range ds {
				fmt.Println(" ", d.ID, d.Scope)
			}
			return
		}
		if time.Now().After(exp) {
			os.Remove(*path)
			fmt.Println("expired, nothing was paired")
			os.Exit(1)
		}
	}
}

// renderQR draws two QR rows per terminal line with half blocks, on a white quiet zone so it scans on dark terminals.
func renderQR(c *qr.Code) string {
	const quiet = 2
	n := c.Size + 2*quiet
	black := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.Black(x, y)
	}
	var sb strings.Builder
	for y := 0; y < n; y += 2 {
		for x := 0; x < n; x++ {
			top, bot := black(x, y), black(x, y+1)
			switch {
			case top && bot:
				sb.WriteString("\x1b[30;47m█\x1b[0m")
			case top:
				sb.WriteString("\x1b[30;47m▀\x1b[0m")
			case bot:
				sb.WriteString("\x1b[30;47m▄\x1b[0m")
			default:
				sb.WriteString("\x1b[30;47m \x1b[0m")
			}
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
