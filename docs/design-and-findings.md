# Design notes, validation and security findings

Historical engineering notes. The user-facing docs are in the [README](../README.md); some setup details here are superseded by it.

Control [herdr](https://github.com/herdrdev/herdr) agents from an iPhone without exposing the Mac.
Sidecar design: no changes to herdr itself.

```
iPhone (SwiftUI) ──HTTPS over Tailscale──▶ herdr-bridge (127.0.0.1 / tailnet IP) ──unix socket 0600──▶ herdr
```

- `bridge/` Go daemon (stdlib plus `rsc.io/qr`). `go test -race ./...`
- `ios/` Swift package: `BridgeKit` (signing, client), `HerdrUI` (SwiftUI), `HerdrMobile` (app entry).

## Setup

1. Host: `cd bridge && go build -o herdr-bridge .`
2. Pair the phone with a QR code: run `herdr-bridge pair` (or press `prefix`+`Alt`+`P` in herdr, after adding the keybinding below). In the app: Scan QR code → confirm the host → done. The phone generates its keys, sends only the public halves, and the bridge enrolls them.
   Manual fallback: the app's "Pair manually" prints `herdr-bridge devices add --id phone-read --scope read --pub <b64>` (and `phone-write --scope write`).
3. Run `./herdr-bridge install` (autostart, binds loopback), then `tailscale serve --bg 7777` for tailnet-only HTTPS. For a foreground run use `./herdr-bridge` instead.
4. Keep the Mac awake (optional, off by default): run the bridge with `--keep-awake` (spawns `caffeinate -i -s` tied to the bridge's lifetime; `-s` only holds on AC power; a closed lid on battery still sleeps). Or use `sudo pmset -a disablesleep 1`, or an always-on host.
5. iOS app target: create an Xcode iOS App, add `ios/` as a local package, show `HerdrUI.RootView()`.

### QR pairing

`herdr-bridge pair [--scope read|write] [--ttl 5m] [--url …] [--text]` writes a single-use offer (`~/.config/herdr-bridge/pairing.json`, mode 600, only the SHA-256 of a 128-bit token) and prints a QR code for `herdrbridge://pair?u=<https url>&t=<token>`. The URL defaults to this Mac's Tailscale name. It waits until the phone pairs, then lists the devices. Ctrl-C, SIGTERM or closing the popup withdraws the offer.

Inside herdr, add a popup keybinding to `~/.config/herdr/config.toml` (herdr's own custom-command feature, no herdr changes):

```toml
[[keys.command]]
key = "prefix+alt+p"
type = "popup"
command = "\"$HOME/.local/bin/herdr-bridge\" pair; printf '\\nPress Enter to close.'; read _"
description = "pair phone (QR)"
```

`POST /v1/enroll` is the only unauthenticated endpoint. It answers 401 to everything unless an unexpired offer exists, compares the token in constant time, is rate limited (0.5/s, burst 5), burns the offer as soon as a correct token is presented (even if the keys are then rejected), refuses to grant write keys from a `--scope read` offer, and refuses ids that already exist (no silent replacement). The QR itself is a secret for its 5-minute life: do not screen-share it.

### Running it

`herdr-bridge` is a separate process (herdr does not start it). One command makes it start at login and restart until herdr's socket exists:

```
./herdr-bridge install              # add --keep-awake to prevent sleep (off by default)
tailscale serve --bg 7777
./herdr-bridge uninstall            # removes the launchd agent; devices and audit log are kept
```

It writes `~/Library/LaunchAgents/dev.herdrmobile.bridge.plist` pointing at the binary's current path (move the binary, re-run `install`). Re-run `install` to change flags. Logs: `~/.config/herdr-bridge/bridge.log`. If herdr uses a custom socket, set `HERDR_SOCKET_PATH` when running `install`.

The app can only see and answer **existing** agent panes. It cannot start a session (by design: spawning processes remotely is the largest attack surface).

Revoke a phone: `herdr-bridge devices rm --id phone-write` (hot-reloaded, no restart).

## Security model

| Control | Detail |
|---|---|
| No inbound ports | Tailscale only; bridge refuses to bind anything but loopback/tailnet (`--unsafe-bind` to override) |
| Per-request signatures | ECDSA P-256 over method, path+query, timestamp (±30s), nonce, body hash. Replay-proof. |
| No standing enrollment | Keys are added by the host only: `devices add`, or a QR offer from `herdr-bridge pair` (see below). Devices file must be 0600; fails closed. |
| Read vs write keys | Write key is Secure Enclave, `biometryCurrentSet`. One Face ID check opens a configurable window (Settings → Approvals: every action / 30s / 1m / 2m / 5m, default 1m, max 5m); the window is in memory only and closes when the app leaves the foreground |
| Method allowlist | Only agent list/read/keys/prompt. No shell panes, no run/spawn/close. |
| Agent-only targets | Pane must be a detected agent; plain shells return 404 |
| Key allowlist | enter, esc, y, n, tab, arrows, ctrl+c, 1–9 |
| Prompt limits | ≤4000 B, no control chars |
| Stale-screen guard | Approvals carry the screen `revision` the user saw; 409 if changed |
| Output hygiene | ANSI/OSC/bidi stripped, best-effort secret redaction |
| Limits | rate limits per device, body/header caps, SSE caps and 1h lifetime |
| Audit | JSONL; prompts logged as length + hash only |

## UI judgment (Operate mode)

Design context was inferred from the brief; the `impeccable` init interview was **not** run and no PRODUCT.md/DESIGN.md exists.
Native iOS, one indigo tint, status = glyph + text (never color only). The list groups agents into "Needs you / Working / Idle" and shows the actual
question a blocked agent is asking. Yes / No appear **only** while the agent is blocked (no stray "y" into an idle prompt); other keys live in a keyboard menu;
Stop (Ctrl-C) confirms. App lock + privacy cover + Face ID approval window (configurable TTL). Screens: `ios/screenshots/ui-*.png` (light and dark).

## Validation

| Check | Result |
|---|---|
| Go unit/integration, `-race` | pass |
| Go verifies a request signed by the real Swift code | pass |
| Real herdr 0.9.5 e2e (list, screen, keys, stale 409, 404, SSE) | pass |
| Live adversarial suite vs running bridge + real herdr (68 checks: replay, tamper, scope, injection, shell-pane, DoS, revocation) | pass after fixes 10 and 11 |
| Real Swift `BridgeClient` live against the bridge (list, screen, stale, keys, 404, 403, 401, SSE) | pass |
| `swift build` / `swift test` (macOS) | pass (7 tests; the live one is opt-in via `BRIDGE_LIVE_DIR`) |
| iOS app builds (Xcode 27.2, iPhone 17 Simulator) | pass |
| Real iOS app in Simulator via XCUITest (`ios/App/UITests/LiveUITests.swift`): create keys → host enrolls them → connect → list agents → open agent → secret redacted → tap Yes + Return → both writes in audit log, agent received the key | pass |
| Face ID lock, Secure Enclave, `biometryCurrentSet` write gate, `tailscale serve`, real iPhone | **not verified** (Simulator limits, see 14–17) |
| Visual design (spacing, Dynamic Type, dark mode) | reviewed in Simulator: light, dark, accessibility-extra-large. Context inferred (no PRODUCT.md/DESIGN.md). Not checked on the real phone |

## Findings and residual risks

1. **Bridge bug ≈ RCE as you.** Approving/typing into an agent is code execution. Mitigated by allowlists, but keep the bridge small and updated.
2. **Approvals are human-judgment.** A prompt-injected agent can ask you to press `y`. Stale-screen binding stops races, not tricking.
3. **Redaction is best-effort.** Secrets in terminal output may reach the phone (over the tailnet only).
4. **Tailnet account compromise** exposes the bridge endpoint, but not the keys; use Tailscale ACLs to restrict to the phone and enable MFA.
5. **Stolen unlocked phone:** read key has no biometric (can view output). Write needs Face ID, except inside an already-open window (≤5 min, closed on backgrounding); choose "Every action" if that matters.
6. `biometryCurrentSet` invalidates the write key if Face ID enrollment changes; re-pair.
7. Simulators/devices without Secure Enclave fall back to a Keychain software key (UI warns).
8. Behind `tailscale serve` the audit log shows 127.0.0.1 as the remote address.
9. Fixed: real herdr rejected status subscriptions without `pane_id`; the bridge now subscribes per agent pane and ends the stream on a new pane/agent so the client reconnects.
10. Fixed (found live): `chmod`-loosening `devices.json` did not fail closed because reload keyed on mtime only. Perms are now checked on every request.
11. Fixed (found live): prompts accepted bidi/zero-width/tag characters. Now rejected (ZWJ allowed for emoji).
12. Fixed: audit log recorded the attacker-supplied `X-Key-Id` at full length; capped at 64 bytes. The audit log still has no rotation.
13. Info: Go's mux answers `..` paths with a 301 before auth; harmless. A flood of bad signatures gets 429 but does not lock out valid devices (verified with 300 bad requests).

14. Fixed (found live): after a failed key creation the Setup screen showed a raw error. It now says a passcode and Face ID/Touch ID are required for the write key.
15. Simulator limits: no Secure Enclave binding (the `biometryCurrentSet` flag is skipped under `#if targetEnvironment(simulator)` only; device builds are unchanged) and the Face ID sheet could not be completed by injected match events. The write-key biometric gate, the lock and the failed-match path are **unverified** and need a real iPhone.
16. Unverified hardening: `.accessibilityHidden(covered)` was added so VoiceOver cannot reach content behind the lock cover. The Simulator test could not discriminate with and without it (negative control passed), so it is defensive and not proven. Check with VoiceOver on a device.
17. The lock uses `.deviceOwnerAuthentication`: on a device with no passcode it auto-passes (Simulator behavior), and a device that later loses its passcode invalidates the write key.
18. Keychain access in the Simulator needs a signed build (unsigned gave -34018); the project uses ad-hoc signing for it. A real device needs your Apple Developer team.

19. QR pairing (new, verified): Go tests cover single use, expiry, wrong token not burning the offer, scope limits, id collisions, and bad ids/keys. The real Swift client paired against a real bridge and replay was refused. The terminal QR was decoded with CoreImage and matched byte for byte. The Simulator UI test pasted a code, saw the host confirmation and reached the agent list. **Unverified:** the camera scanner (the Simulator has no camera), on a real iPhone.
20. Residual: anyone on your tailnet who sees the QR or code within its 5 minutes can enroll their own keys. Keep the TTL short, don't screen-share it, and check `herdr-bridge devices list` afterwards. A second phone collides on the fixed ids `phone-read`/`phone-write`; remove the old keys first (`devices rm`). Another app registering the `herdrbridge://` scheme cannot receive the token because only the in-app scanner or a paste is accepted.
21. Dependency: `rsc.io/qr` (pure Go, no further deps) is the bridge's only non-stdlib dependency, used just to draw the QR.

22. Face ID window (new): the app authenticates once with `LAContext` and hands it to the Secure Enclave key (`authenticationContext:`) until the TTL expires. "Every action" uses the original per-signature path. Builds and the package tests pass; the window behaviour is **unverified**, it needs a real iPhone (the Simulator has no enclave binding).

## Live testing (Simulator)

Sandbox: herdr + stub agents + bridge on `127.0.0.1:7777` under `HOME=/tmp/hh`, plus a host watcher that regex-validates the commands the app prints and runs `herdr-bridge devices add` (app text is never executed). Per run: `simctl uninstall`, `simctl keychain reset`, restart the watcher, then
`cd ios/App && xcodegen generate && xcodebuild test -project HerdrMobileApp.xcodeproj -scheme HerdrMobileApp -destination "platform=iOS Simulator,id=<udid>"`.

## Restrictions

- iOS suspends background sockets: no live updates or push while backgrounded (APNs not built).
- Sleeping Mac is a host setting, not solved by the bridge.
- Upstream herdr auto-closes unsolicited PRs, so this stays a sidecar.
- `revision` may change on screen churn; a working agent can trigger frequent 409s (UI refetches).

23. Read-only terminals and history (new): `GET /v1/terminals` lists panes with no agent (shells, editors) and `GET /v1/terminals/{pane}/screen` reads them through the same redaction/sanitizing as agents. There is deliberately **no** keys/prompt route for them, and agent routes still reject non-agent panes (covered by `TestTerminalsAreReadOnly`). Shell output can still hold secrets the token patterns don't catch (env dumps, customer data): start the bridge with `--no-terminals` to turn this off. Scrollback is capped at 2000 lines (`?lines=`; the app loads 200, then "Load earlier history" x3), and the app polls every 1 s (working agents and terminals) or 2 s. This is text, not a screen mirror. The app change is compile-checked only.

24. Diffs and file viewer (new, read-only): `GET /v1/agents/{pane}/changes` (git status + unified diff of the agent's repo) and `GET /v1/agents/{pane}/file?path=` (text up to 512 KB, images up to 5 MB). Scope is the git repo of the agent's working folder (not `/` or `$HOME`); paths are resolved through symlinks and must stay inside it; credential-like files (`.env*`, keys, `.ssh`, `.git`, tfstate...) are never served or diffed. `git` runs with hooks, fsmonitor, external diff and textconv disabled, no system/global config, a 10 s timeout and a 1 MB cap (`TestChangesAndFiles` plants a hostile `core.fsmonitor`). Text is redacted like screens. Files whose contents are secrets but whose names look harmless are not caught. The app renders diffs natively, images, markdown (inline syntax only) and HTML with JavaScript off, all requests blocked by CSP and links never followed. Installed on the phone but not clicked through on it.

25. Chat transcripts (new, read-only): `GET /v1/agents/{pane}/transcript?limit=` (max 500, default 60) returns the agent's saved conversation, read from the session file herdr reports for that pane: Claude `~/.claude/projects/*/<id>.jsonl`, Copilot `~/.copilot/session-state/<id>/events.jsonl`. Other agents return 404 `no_transcript`. The session id must be a UUID (no path from the client is ever used), files must be regular and under 256 MB, and the parse is cached per file by size and mtime. Only user and assistant text and one-line tool summaries (name + description/command/path, 240 chars) are returned: thinking blocks, tool results and file contents are never forwarded. Text is redacted like screens. A command line in a tool summary can still contain a secret the patterns miss. Tested against the real Claude and Copilot sessions on this Mac (first parse about 130 ms); the app screen is installed but not clicked through on the phone.

26. Prompt risk and cards (new): the bridge classifies each blocked prompt as `kind` (command/edit/plan/question) with `risk` (high/medium/low). High is a denylist (destructive, privileged, publishing, runs downloaded code, secrets). Low is a strict allowlist of single read-only commands (`ls`, `cat`, `git status/diff/log/show`...) with no shell metacharacters, absolute or `..` paths, secret paths or unsafe git flags. Everything unrecognised is medium. This is **text heuristics on a screen**, tested against synthetic layouts only; real Claude/Codex prompt layouts may differ. It is a hint for the human, not a boundary.

27. Timed auto-approve (new, opt-in): `--allow-autoapprove` on the Mac enables `POST /v1/agents/{pane}/autoapprove {minutes 0..60}`. The loop presses `1` only when the agent is blocked, the prompt is a low-risk command whose option 1 is a plain "Yes", the screen revision was not already approved, and a second `agent.read` revision still matches just before the key is sent. Each approval is audited; `panic` clears every window. At most 5 panes. Residual: if the classifier is wrong the agent runs a command you did not see. Leave it off if that is unacceptable.

28. Review state, merge card, turn checkpoints (read-mostly): `POST .../viewed` stores a per-repo reviewed list in `reviewed.json` (0600; only currently-changed, non-secret files; a tick clears when that file's diff changes). `GET .../merge` runs read-only `gh pr view` / `gh api graphql` in the agent's repo (PR URL validated, 30 s cache); `unresolved_threads: -1` means unknown and is never shown as ready. `GET .../turns` records a snapshot of the working tree at the start and end of each agent turn through a private `GIT_INDEX_FILE` (the real index is untouched, tested); the diff between snapshots is served with secret files removed. Unverified: that `gh` authenticates under launchd (the token may live in the login keychain).

29. Image upload: `POST .../upload` takes raw bytes (max 5 MB), sniffs png/jpg/gif/webp, and stores them as `<config>/uploads/<time>-<random>.<ext>` (dir 0700, files 0600, pruned to 50 files / 24 h). The client never chooses the name. The route needs a known write-scope key id before the larger body is read.

30. Dispatch (new, opt-in, the riskiest surface): see the README. The phone controls only the template name and the prompt. Verified against the fake herdr only (spoofed templates, repo and agent kind are ignored; hourly cap; audit). Unverified against a live herdr (untrusted-repo prompt, agent start timeouts).

31. Claude hook events were considered and dropped: the alerter already polls agent status every 3 s, so hooks would add a second local IPC surface for a few seconds of latency.

32. Codex chat transcripts: read from `~/.codex/sessions/*/*/*/rollout-*-<id>.jsonl` (id validated as a UUID). Only user/assistant messages and one-line tool summaries are forwarded; reasoning, base instructions, patches and tool output are not. Unverified: that herdr's `agent_session` for a live Codex pane is that rollout id.
33. Bluetooth-on-lid-close: the bridge shells out to `blueutil` and `system_profiler` (fixed argv, address validated against a MAC regex, audio, gamepad and, unless an external display is attached, keyboard/mouse/trackpad minor types only; phones and computers never) and can only change state when the signed write scope flips the setting, which defaults to off. Only meaningful while the Mac stays awake with the lid closed. Unverified live: lid detection via `AppleClamshellState`, and whether macOS gates Bluetooth for the launchd-run bridge.
34. `agent_not_idle` on the screen view (root cause): herdr answers a long `agent.read` of source `recent` with `agent_not_idle` when the agent is full-screen (Claude, OpenCode) and is working, blocked or unknown, because it can only page that history by scrolling while idle. The bridge asked for 120 lines every time, so the phone failed exactly when an agent was blocked and needed an answer, and auto-approve could not read blocked prompts. Fix: on that code the bridge retries with `source: visible`. Herdr error codes are now logged (`herdr_error`) instead of vanishing into a bare 502.
35. Session notes: free text per agent session, stored in `<config>/notes.json` (0600, 2000 chars each, 200 per session, 100 sessions), keyed by herdr's session id (else the pane). Phone writes need the write key; the Mac can add with `herdr-bridge notes add --pane P TEXT`. Audit records the byte count, never the text. Notes are not fed to agents or summarised; that is deliberately deferred.
36. Low-battery safeguard (v1): the power log showed this Mac reaching about 2% battery on Dec 16, 17 and 19 because `SleepDisabled 1` stops macOS ever sleeping on its own. `battery.go` polls `pmset -g batt` every 30 s: warn + display off at threshold+10, warn at the threshold, wait until no agent is `working` (a blocked agent waits on a human), then sleep; 5% floor sleeps regardless; never sleeps a Mac in use; latched after sleeping. Live test (before this fix): `pmset sleepnow` as the user fails with error 0xe00002e2 and System Events sleep silently does nothing while SleepDisabled is 1. Fix: an optional sudoers drop-in (`install-guard`) allowing only `pmset sleepnow` and `pmset disablesleep 0|1`; a compromised bridge could at worst sleep the Mac or toggle sleep prevention. Chosen over a root daemon: smaller, reuses the tested state machine; downside is the guard dies with the bridge (launchd restarts it).
37. Battery management v2. Evidence from the power log (Dec 15): 80% to 69% to 30% to 16% in about 7 h, a drain of 10-18%/h under agent load, so a fixed percent is a poor proxy for time left. The guard now measures the rate (10 min of evidence, at least 2% drop, cleared on plug change or wake) and sets the bands from time left: warn at ~90 min, wait for idle at ~45 min (never below `--low-battery`), force sleep at ~10 min or 5%. It also: sleeps an idle Mac on battery after `--idle-sleep` with no working agent and no phone request (the cause of the dead batteries: an awake lid-closed Mac with nobody using it); warns when on AC but the percent falls; reports plug changes (confirmed over two polls); treats a gap of more than 3 polls as a wake and holds the Mac up with `caffeinate` so a phone can reconnect; backs off 5 min after a failed sleep and warns once (v1 would have re-sent "going to sleep" every 30 s without the sudoers rule). Optional daily wake: `install-guard --checkin HH:MM` runs `pmset repeat wakeorpoweron` as root, so no extra sudoers rule. Not verified live: sleeping and waking (needs the sudoers rule and a person at the Mac), and that a dark wake stays up long enough for Tailscale. Presence is the last signed request, so an app left open counts as watching.
38. iOS distribution without Xcode. A Shortcut cannot install an app, and a free Apple ID certificate expires every 7 days, so manual Xcode installs rot. The release workflow now builds an **unsigned** `.ipa` on a macOS runner (`CODE_SIGNING_ALLOWED=NO`, version and build number injected like the Android versionCode) and publishes `altstore.json` next to it (`ios/altstore-source.py`). The stable source URL is `releases/latest/download/altstore.json`; AltStore or SideStore re-signs with the user's own Apple ID, auto-refreshes and offers updates. Nothing secret is in CI: no signing identity, no Apple credentials. Limits: free accounts allow 3 sideloaded apps and 10 app IDs a week, and the AltStore refresh needs the phone to reach AltServer (Mac, same Wi-Fi) or SideStore's on-device loopback. Unverified: AltStore ingesting this source (needs a phone).

39. Upstream mobile apps (Dec 29 review). Herdr v2 ships a desktop app on `herdr-core` (`hc`) plus iOS and Android apps (App Store, Google Play) that reach `hc` over SSH. They cannot see Herdr TUI (0.9.x) agents, which is what this bridge targets. The phone apps' source is not published (only the TUI, core and desktop app are Apache-2.0). Their security model is shell-equivalent (an SSH key gives full terminal access, `hc` has no per-client permissions or audit), so the signed allowlisted API, write key, risk labels and panic stay a real difference. We reimplemented, not copied, two of their ideas: an always-visible key bar (only allowlisted keys, Ctrl-C confirms) and an Inbox (separate Done section, unread dots, pin, swipe Esc). The terminal view stays 1-2 s polling of redacted text, not a stream. Unverified: the new UI on a real phone.
