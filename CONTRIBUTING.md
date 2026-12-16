# Contributing

- `bridge/`: Go daemon. `go test -race ./...` (end-to-end tests skip unless a real herdr socket exists).
- `ios/`: Swift package `BridgeKit` + `HerdrUI`; app project is generated: `cd ios/App && DEVELOPMENT_TEAM=<your team> xcodegen generate`.
- `android/`: Gradle project. `./gradlew :app:testDebugUnitTest :app:assembleDebug`.

Rules of the road:

1. Branch from `main`, open a PR, keep CI green. `main` is protected.
2. Anything that adds a bridge route or widens a phone's powers needs a note under "Security impact"
   in the PR and a test in `bridge/bridge_test.go` (auth, scope, rate limit, audit).
3. The wire format (signing string, JSON fields) is shared by Go, Swift and Kotlin. The Swift and
   Android tests emit a signed fixture that the Go tests verify; keep them in sync.
4. Never commit keys, pairing codes, audit logs, team IDs or personal hostnames.
