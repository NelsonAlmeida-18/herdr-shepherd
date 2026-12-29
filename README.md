<p align="center"><img src="brand/logo.svg" width="96" alt="herdr shepherd logo"></p>

# herdr shepherd

Watch and answer your [herdr](https://github.com/herdrdev/herdr) coding agents from your phone, without exposing your computer to the internet.

A small sidecar daemon (`herdr-bridge`) talks to herdr's local socket and serves a signed, allowlisted API over [Tailscale](https://tailscale.com). Native iOS and Android apps connect to it. herdr itself is not modified.

```
phone app ──HTTPS over Tailscale──▶ herdr-bridge (loopback) ──unix socket 0600──▶ herdr
```

<p align="center">
  <img src="ios/screenshots/ui-list.png" width="200" alt="Agent list">
  <img src="ios/screenshots/ui-detail-blocked.png" width="200" alt="Answering an agent">
  <img src="android/screenshots/answer-options.png" width="200" alt="Android: the agent's own options">
</p>

## What you can do

- See every agent and which ones need you, with the question they are asking.
- Work through an **Inbox**: needs you, done, working, idle; unread dots; swipe right to pin or mark read, swipe left to send Esc.
- Answer with the agent's **own options** ("Yes", "Yes, and don't ask again", "No") or type a message, with an always-visible key bar (Esc, Tab, arrows, Enter, 1-3, Ctrl-C).
- Read the live screen, the chat history, the git diff and the files an agent changed (images, markdown, HTML with JS off).
- Dictate a message with the mic button. Recognition is on-device only (audio never leaves the phone) and after you stop speaking a one-tap **Send** button shows what was heard. Nothing is sent until you tap it.
- **Review like a PR:** tick files off as reviewed, comment on a diff line (sent to the agent as a prompt), browse what each agent turn changed, and see a merge-readiness card (CI, unresolved review threads, open to-dos) for the branch's pull request.
- **Risk-labelled prompts:** plan, command and edit cards with a risk badge; high-risk "Yes" needs a second confirmation. Voice quick replies ("yes", "second option") show a Send button, never auto-send.
- Attach a photo to a message (it is saved in the bridge's own folder and referenced by path).
- Chat history for Claude, Codex and Copilot agents.
- View non-agent terminals read-only.
- Get a push alert when an agent is blocked (optional, via [ntfy](https://ntfy.sh)).
- See paired devices and recent activity, revoke a phone, or hit **panic** to cut every device off.

Two things are **off unless you opt in on the Mac**: timed auto-approve of low-risk prompts (`--allow-autoapprove`) and starting new agents from the phone (`--allow-dispatch`, from templates you write). Neither can be turned on from the phone. The phone can never run a shell command or pick a path.

## Install

**1. Host (macOS or Linux), with Tailscale already running**

```sh
curl -fsSL https://raw.githubusercontent.com/NelsonAlmeida-18/herdr-shepherd/main/install.sh | sh
tailscale serve --bg 7777
herdr-bridge pair
```

The script downloads the release for your platform, verifies its SHA-256, installs `~/.local/bin/herdr-bridge` and, on macOS, starts it at login. Pass flags through with `sh -s -- --keep-awake`. Prefer to read it first: [install.sh](install.sh).

**2. Phone**

| Platform | How |
|---|---|
| Android | Download `herdr-shepherd_vX.Y.Z.apk` from [Releases](../../releases), allow installs from your browser, open it. Updates install over the top (same signing key). |
| iOS | Not on the App Store. Easiest: install [AltStore](https://altstore.io) (or SideStore) and add the source `https://github.com/NelsonAlmeida-18/herdr-shepherd/releases/latest/download/altstore.json`. Every release ships an unsigned `.ipa`; AltStore signs it with your own free Apple ID, refreshes it before the 7-day certificate expires and offers each new version as an update. Or build it yourself with Xcode, see [ios/README.md](ios/README.md). |

Open the app, scan the QR code from `herdr-bridge pair`, confirm the computer. The phone creates its keys on-device and sends only the public halves.

## Security model

- **No inbound ports.** The bridge listens on loopback or a Tailscale address only; reachability comes from `tailscale serve`.
- **Every request is signed** (ECDSA P-256 over method, path, timestamp, nonce and body hash). Replays are refused.
- **Read and write keys.** Writing needs the write key, which is hardware-backed (iOS Secure Enclave with Face ID, Android Keystore with a biometric/PIN prompt). One unlock opens a short window you control (default 1 minute, max 5).
- **Allowlist only:** list, read, a fixed set of keys (enter, esc, y, n, tab, arrows, ctrl+c, 1–9), text prompts and image upload. No shell and no close. Spawning exists only as the opt-in template dispatch below.
- **Stale-screen guard:** an approval carries the screen revision you saw; if the agent moved on, it is refused.
- **Enrollment is host-initiated** (single-use QR, 5 minutes) and every action is audited. Prompts are logged as length and hash only.
- **Panic:** `herdr-bridge panic` (or the button in the app) revokes all devices at once.

Residual risks you should know about:

- An agent that was prompt-injected can *ask* you to approve something harmful. The stale-screen guard stops races, not persuasion.
- Redaction of secrets in terminal output is best-effort.
- The risk label is a heuristic read from the screen text. Only a strict read-only allowlist is ever "low"; everything unrecognised is "medium". It is a hint, not a security boundary, and auto-approve (opt-in) acts only on "low" after re-checking the screen immediately before pressing the key.
- Per-turn checkpoints write unreferenced git objects into the repos your agents work in (never the index or working tree). `--no-turns` turns them off.
- Android's Keystore key stays usable for up to 5 minutes after any unlock (a platform limit), so "every action" is weaker than on iOS.
- Dictation needs an on-device speech model: on iOS, the dictation language downloaded in Settings → General → Keyboard; on Android 12+, an on-device recognizer (e.g. Google offline speech). Without one the mic button is hidden (Android) or explains why (iOS); the keyboard's own mic still works.
- Anyone on your tailnet who sees a QR within its 5 minutes can enroll. Use Tailscale ACLs and don't screen-share it.

Full findings, test results and what is not yet verified on real hardware: [docs/design-and-findings.md](docs/design-and-findings.md). Report vulnerabilities per [SECURITY.md](SECURITY.md).

## Common tasks

```sh
herdr-bridge install --keep-awake        # stop idle sleep while the bridge runs (macOS, off by default)
herdr-bridge install --ntfy https://ntfy.sh/<long-random-topic>   # push alerts; add --ntfy-finished for "done" too
herdr-bridge doctor                      # check herdr, the daemon, devices, Tailscale (running AND serving) and sleep
herdr-bridge install --allow-autoapprove # let the phone arm timed auto-approve of low-risk read-only prompts (off by default)
herdr-bridge install --allow-dispatch    # let the phone start agents from ~/.config/herdr-bridge/templates.json (off by default)
herdr-bridge devices list                # paired devices
herdr-bridge devices rm --id <id>        # revoke one
herdr-bridge panic                       # revoke all
herdr-bridge uninstall                   # remove the launchd agent (devices and audit log are kept)
```

For alerts, install the ntfy app on your phone and subscribe to the same topic. The topic acts as a password, so make it long and random. Alerts contain only the agent name and folder, never screen content. Tapping one opens that agent in the app (nothing is answered from the notification itself). Alerts are skipped while you are using the Mac (keyboard or mouse input in the last minute, macOS only); add `--ntfy-always` to get them regardless.

### Starting agents from the phone (opt-in)

Write `~/.config/herdr-bridge/templates.json` on the Mac, then install with `--allow-dispatch`:

```json
[{"name": "fix", "repo": "/Users/me/dev/app", "agent": "claude", "args": ["--permission-mode", "plan"]}]
```

The phone picks a template name and writes a prompt; the repo, agent and arguments always come from this file (re-read on every request). Each dispatch creates a new git worktree + branch `shepherd/<time>` through herdr, starts the agent and sends the prompt. One at a time, 20 per hour, every dispatch audit-logged (never the prompt text). herdr may ask you to trust a repository on the Mac first.

### Session notes

Each agent has a **Notes** page on the phone for things you want to remember (a failing test, what to check later). They live on the Mac in `~/.config/herdr-bridge/notes.json`; add or list them there with `herdr-bridge notes add --pane w2:p1 "text"`, `herdr-bridge notes [--pane w2:p1]`, `herdr-bridge notes rm --pane w2:p1 ID`. Notes are only stored; nothing reads them to the agent.

### Low-battery safeguard

A Mac kept awake with the lid closed runs its battery flat, because macOS has no reason to sleep. The bridge watches the battery and acts on **time left**, not a fixed percent: it measures the drain rate on battery and warns your phones (push needs `--ntfy`; the apps show the state from `GET /v1/settings`, with `eta_min`) at about 90 minutes left, and turns the display off. At about 45 minutes left (never below `--low-battery`, default 25 percent) it warns again, lets agents that are **working** finish their current prompt, then sleeps the Mac. At about 10 minutes (5% at the least) it sleeps regardless. It never sleeps the Mac while you are using it (keyboard/mouse in the last minute). `--low-battery 0` disables the guard.

Also on battery: with no working agent, nobody at the keyboard and no phone request for `--idle-sleep` (default 15m, `0` disables), the Mac sleeps to save the battery instead of draining it for no one; keeping the app open counts as a phone request. After any wake (and at bridge start) it stays up for that long so a phone can reconnect. It warns when the Mac is **plugged in but still draining** (weak charger, heavy load), and when it is unplugged or plugged back in. A failed sleep is retried every 5 minutes and warned about once.

`pmset sleepnow` is refused while `SleepDisabled` is 1 (Vorssaint-style keep-awake, `pmset disablesleep 1`). Run once: `sudo herdr-bridge install-guard`. It writes `/etc/sudoers.d/herdr-bridge`, validated with `visudo -cf`, letting your user run exactly `pmset sleepnow` and `pmset disablesleep 0|1` as root, nothing else. The bridge turns SleepDisabled off to sleep and back on when you charge or plug in. `--remove` undoes it; `herdr-bridge doctor` shows whether it is installed. Once it has slept the Mac on battery, nothing can wake it remotely: open the lid or plug in. To make it reachable anyway, `sudo herdr-bridge install-guard --checkin 08:00` also schedules a daily wake (`pmset repeat`, which wakes from sleep and hibernation even on battery; it replaces any repeat schedule you already have, and `--remove --checkin` cancels it). Unverified live: that a lid-closed dark wake stays up long enough for Tailscale to reconnect.

### Bluetooth devices and the lid

Closing the lid doesn't stop earbuds (or controllers, keyboards, mice) from staying connected to a Mac that is kept awake. `brew install blueutil`, and the app gets a setting **Disconnect Bluetooth when the lid closes** (off by default; the Mac config allows it, `--bluetooth-lid=false` removes it). When on, the bridge disconnects connected **audio devices and gamepads** when it sees the lid closed, and **keyboards, mice and trackpads** too unless an external display is attached (a closed-lid clamshell setup, where you're still typing). Phones, tablets and computers are never touched. It re-checks every 10 s while closed because devices auto-reconnect. They are not re-connected for you when the lid opens; they reconnect as usual. Unverified: macOS may ask Bluetooth permission for the launchd-run bridge the first time.

### Sleep and the lid

Logs and state live in `~/.config/herdr-bridge/`. The bridge cannot keep a sleeping Mac reachable. `--keep-awake` blocks *idle* sleep and only holds on AC power; closing the lid still sleeps a MacBook unless an external display is attached (clamshell mode) or sleep is disabled system-wide (`sudo pmset -a disablesleep 1`, your choice). On battery with the lid closed the phone will lose it. Tailscale must also be running and serving the bridge: `herdr-bridge doctor` checks both.

## Development

```
bridge/    Go daemon            cd bridge && go test -race ./...
ios/       Swift package + app  cd ios && swift test
android/   Kotlin/Compose app   cd android && ./gradlew :app:testDebugUnitTest
```

CI runs all four jobs on every PR. Pushing a `v*` tag builds the bridge for macOS/Linux, signs the APK and publishes a release with notes. See [CONTRIBUTING.md](CONTRIBUTING.md).

Limits: iOS suspends background sockets, so live updates stop when the app is backgrounded (use ntfy for alerts). herdr upstream does not accept unsolicited PRs, which is why this is a sidecar.

MIT licensed.
