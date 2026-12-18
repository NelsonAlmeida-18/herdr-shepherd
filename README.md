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
- Answer with the agent's **own options** ("Yes", "Yes, and don't ask again", "No") or type a message.
- Read the live screen, the chat history, the git diff and the files an agent changed (images, markdown, HTML with JS off).
- Dictate a message with the mic button. Recognition is on-device only (audio never leaves the phone) and after you stop speaking a one-tap **Send** button shows what was heard. Nothing is sent until you tap it.
- View non-agent terminals read-only.
- Get a push alert when an agent is blocked (optional, via [ntfy](https://ntfy.sh)).
- See paired devices and recent activity, revoke a phone, or hit **panic** to cut every device off.

It cannot start sessions or run commands. That is deliberate.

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
| iOS | Not on the App Store yet. Build it with your own free Apple ID, see [ios/README.md](ios/README.md). A free certificate lasts 7 days. |

Open the app, scan the QR code from `herdr-bridge pair`, confirm the computer. The phone creates its keys on-device and sends only the public halves.

## Security model

- **No inbound ports.** The bridge listens on loopback or a Tailscale address only; reachability comes from `tailscale serve`.
- **Every request is signed** (ECDSA P-256 over method, path, timestamp, nonce and body hash). Replays are refused.
- **Read and write keys.** Writing needs the write key, which is hardware-backed (iOS Secure Enclave with Face ID, Android Keystore with a biometric/PIN prompt). One unlock opens a short window you control (default 1 minute, max 5).
- **Allowlist only:** list, read, a fixed set of keys (enter, esc, y, n, tab, arrows, ctrl+c, 1–9) and text prompts. No shell, no spawn, no close.
- **Stale-screen guard:** an approval carries the screen revision you saw; if the agent moved on, it is refused.
- **Enrollment is host-initiated** (single-use QR, 5 minutes) and every action is audited. Prompts are logged as length and hash only.
- **Panic:** `herdr-bridge panic` (or the button in the app) revokes all devices at once.

Residual risks you should know about:

- An agent that was prompt-injected can *ask* you to approve something harmful. The stale-screen guard stops races, not persuasion.
- Redaction of secrets in terminal output is best-effort.
- Android's Keystore key stays usable for up to 5 minutes after any unlock (a platform limit), so "every action" is weaker than on iOS.
- Dictation needs an on-device speech model: on iOS, the dictation language downloaded in Settings → General → Keyboard; on Android 12+, an on-device recognizer (e.g. Google offline speech). Without one the mic button is hidden (Android) or explains why (iOS); the keyboard's own mic still works.
- Anyone on your tailnet who sees a QR within its 5 minutes can enroll. Use Tailscale ACLs and don't screen-share it.

Full findings, test results and what is not yet verified on real hardware: [docs/design-and-findings.md](docs/design-and-findings.md). Report vulnerabilities per [SECURITY.md](SECURITY.md).

## Common tasks

```sh
herdr-bridge install --keep-awake        # stop idle sleep while the bridge runs (macOS, off by default)
herdr-bridge install --ntfy https://ntfy.sh/<long-random-topic>   # push alerts; add --ntfy-finished for "done" too
herdr-bridge devices list                # paired devices
herdr-bridge devices rm --id <id>        # revoke one
herdr-bridge panic                       # revoke all
herdr-bridge uninstall                   # remove the launchd agent (devices and audit log are kept)
```

For alerts, install the ntfy app on your phone and subscribe to the same topic. The topic acts as a password, so make it long and random. Alerts contain only the agent name and folder, never screen content. Tapping one opens that agent in the app (nothing is answered from the notification itself). Alerts are skipped while you are using the Mac (keyboard or mouse input in the last minute, macOS only); add `--ntfy-always` to get them regardless.

Logs and state live in `~/.config/herdr-bridge/`. A closed lid on battery still sleeps the Mac; `--keep-awake` only holds on AC power.

## Development

```
bridge/    Go daemon            cd bridge && go test -race ./...
ios/       Swift package + app  cd ios && swift test
android/   Kotlin/Compose app   cd android && ./gradlew :app:testDebugUnitTest
```

CI runs all four jobs on every PR. Pushing a `v*` tag builds the bridge for macOS/Linux, signs the APK and publishes a release with notes. See [CONTRIBUTING.md](CONTRIBUTING.md).

Limits: iOS suspends background sockets, so live updates stop when the app is backgrounded (use ntfy for alerts). herdr upstream does not accept unsolicited PRs, which is why this is a sidecar.

MIT licensed.
