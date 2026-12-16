# Security

herdr-shepherd lets a phone answer prompts for coding agents on your computer, so its security
posture is the product. The model is in the README ("Security model"): Tailscale-only transport,
per-device ECDSA keys held in the phone's secure hardware, read/write scopes, request signing with
replay protection, a method allowlist toward herdr, redaction, and an audit log.

## Reporting a vulnerability

Please do **not** open a public issue. Use GitHub's private reporting:
**Security → Report a vulnerability** on this repository. I aim to reply within 72 hours.

Useful reports include: any way to reach the bridge without a valid signature, to escalate a read
key to write, to read files outside the repo root or secret files, to replay a signed request, or to
make the bridge run a command it should not.

## Supported versions

Only the latest release receives fixes.
