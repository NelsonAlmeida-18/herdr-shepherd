package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// version is stamped at release time: -ldflags "-X main.version=v1.2.3".
var version = "dev"

func configDir() string {
	return filepath.Join(os.Getenv("HOME"), ".config", "herdr-bridge")
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "devices" {
		devicesCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "notes" {
		notesCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "install-guard" {
		installGuardCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "doctor" {
		doctorCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "panic" {
		panicCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "pair" {
		pairCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "install" {
		installCmd(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		fmt.Println("herdr-bridge", version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "uninstall" {
		uninstallCmd()
		return
	}
	fs := flag.NewFlagSet("herdr-bridge", flag.ExitOnError)
	addr := fs.String("listen", "127.0.0.1:7777", "listen address (loopback or Tailscale IP)")
	unsafeBind := fs.Bool("unsafe-bind", false, "allow non-loopback, non-Tailscale bind")
	sock := fs.String("socket", defaultSocket(), "herdr unix socket")
	devs := fs.String("devices", filepath.Join(configDir(), "devices.json"), "authorized devices file (mode 600)")
	pairingPath := fs.String("pairing", filepath.Join(configDir(), "pairing.json"), "pairing offer file written by `herdr-bridge pair`")
	auditPath := fs.String("audit", filepath.Join(configDir(), "audit.log"), "audit log file")
	cert := fs.String("tls-cert", "", "optional TLS certificate")
	key := fs.String("tls-key", "", "optional TLS key")
	keepAwake := fs.Bool("keep-awake", false, "prevent idle sleep while the bridge runs (macOS caffeinate; off by default)")
	noTerminals := fs.Bool("no-terminals", false, "do not expose non-agent panes (shells, editors) as read-only terminals")
	ntfy := fs.String("ntfy", "", "push alerts to this ntfy topic URL when an agent needs you (https://ntfy.sh/<unguessable-topic>)")
	ntfyDone := fs.Bool("ntfy-finished", false, "also alert when an agent finishes")
	ntfyAlways := fs.Bool("ntfy-always", false, "alert even while you are using this Mac (default: skip alerts after keyboard/mouse input in the last minute)")
	noTurns := fs.Bool("no-turns", false, "do not record per-turn checkpoints (they write unreferenced objects into the repos your agents work in)")
	allowAuto := fs.Bool("allow-autoapprove", false, "let a paired phone turn on timed auto-approve of low-risk (read-only command) prompts; off unless you opt in here")
	allowDispatch := fs.Bool("allow-dispatch", false, "let a paired phone start agents in new git worktrees from the templates in "+templatesPath()+"; off unless you opt in here")
	btLidFlag := fs.Bool("bluetooth-lid", true, "allow the phone to turn on disconnecting Bluetooth audio devices while the lid is closed (needs `brew install blueutil`; the phone setting itself starts off)")
	idleSleep := fs.Duration("idle-sleep", 15*time.Minute, "on battery power, sleep the Mac after this long with no working agents, nobody at the keyboard and no phone request; 0 disables (needs the install-guard sudoers rule while sleep is disabled)")
	lowBattery := fs.Int("low-battery", 25, "at this battery percent on battery power, let working agents finish, then sleep the Mac (warns at +10%; push alerts need --ntfy); 0 disables")
	fs.Parse(os.Args[1:])
	if *ntfy != "" {
		must(validNtfyURL(*ntfy))
	}

	must(checkBind(*addr, *unsafeBind))
	must(checkSocket(*sock))
	if _, err := loadDevices(*devs); err != nil {
		fatal(err)
	}
	os.MkdirAll(filepath.Dir(*auditPath), 0o700)
	af, err := os.OpenFile(*auditPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	must(err)
	s := &server{
		h: herdr{*sock}, devices: &deviceStore{path: *devs}, now: time.Now,
		log:      slog.New(slog.NewJSONHandler(af, nil)),
		authFail: newBucket(0.2, 10), reads: map[string]*bucket{}, writes: map[string]*bucket{},
		auditPath: *auditPath, noTerminals: *noTerminals, pairingPath: *pairingPath, enrollRate: newBucket(0.5, 5), allowAuto: *allowAuto, allowDispatch: *allowDispatch, bt: newBtLid(), btAvailable: *btLidFlag,
		reviews: reviewStore{path: filepath.Join(configDir(), "reviewed.json")}, notes: noteStore{path: filepath.Join(configDir(), "notes.json")}, tt: newTurnTracker(),
		uploadDir: filepath.Join(configDir(), "uploads"),
	}
	srv := &http.Server{
		Addr: *addr, Handler: s.routes(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 8 << 10,
	}
	if !*noTurns {
		go s.trackTurns(3 * time.Second)
	}
	if *allowAuto {
		go s.autoLoop(2 * time.Second)
	}
	if *btLidFlag {
		s.bt.load(s.settingsFile())
		go s.btLoop(2 * time.Second)
	}
	if *ntfy != "" {
		go s.watch(*ntfy, *ntfyDone, *ntfyAlways, 3*time.Second)
	}
	if *lowBattery > 0 {
		s.lb = &lowBat{threshold: *lowBattery, idleAfter: *idleSleep, grace: 2 * time.Minute}
		go s.lowBatLoop(s.lb, *ntfy, 30*time.Second)
	}
	if *keepAwake {
		// caffeinate exits by itself when this process does; -i blocks idle sleep, -s also blocks system sleep on AC power.
		must(exec.Command("caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid())).Start())
	}
	fmt.Fprintln(os.Stderr, "herdr-bridge listening on", *addr)
	if *cert != "" {
		fatal(srv.ListenAndServeTLS(*cert, *key))
	}
	fatal(srv.ListenAndServe())
}

func defaultSocket() string {
	if p := os.Getenv("HERDR_SOCKET_PATH"); p != "" {
		return p
	}
	return filepath.Join(os.Getenv("HOME"), ".config", "herdr", "herdr.sock")
}

// checkSocket ensures we only talk to a socket owned by us and closed to other users.
func checkSocket(p string) error {
	st, err := os.Stat(p)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s is not a socket", p)
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) != os.Geteuid() {
		return fmt.Errorf("%s is not owned by the current user", p)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s is accessible by group/others", p)
	}
	c, err := net.DialTimeout("unix", p, time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}

func devicesCmd(args []string) {
	fs := flag.NewFlagSet("devices", flag.ExitOnError)
	path := fs.String("devices", filepath.Join(configDir(), "devices.json"), "devices file")
	id := fs.String("id", "", "device id")
	scope := fs.String("scope", scopeRead, "read|write")
	pub := fs.String("pub", "", "base64 SPKI DER P-256 public key")
	if len(args) == 0 {
		fatal(fmt.Errorf("usage: devices add|rm|list [flags]"))
	}
	fs.Parse(args[1:])
	var ds []device
	if _, err := os.Stat(*path); err == nil {
		ds, err = loadDevices(*path)
		must(err)
	}
	switch args[0] {
	case "list":
		for _, d := range ds {
			fmt.Println(d.ID, d.Scope)
		}
		return
	case "add":
		if *id == "" {
			fatal(fmt.Errorf("--id required"))
		}
		_, err := parsePub(*pub)
		must(err)
		for _, d := range ds {
			if d.ID == *id {
				fatal(fmt.Errorf("device %q exists", *id))
			}
		}
		ds = append(ds, device{ID: *id, Scope: *scope, Pub: *pub})
	case "rm":
		out := ds[:0]
		for _, d := range ds {
			if d.ID != *id {
				out = append(out, d)
			}
		}
		ds = out
	default:
		fatal(fmt.Errorf("unknown command %q", args[0]))
	}
	b, _ := json.MarshalIndent(ds, "", "  ")
	must(os.MkdirAll(filepath.Dir(*path), 0o700))
	tmp := *path + ".tmp"
	must(os.WriteFile(tmp, b, 0o600))
	must(os.Rename(tmp, *path))
}

func must(err error) {
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
