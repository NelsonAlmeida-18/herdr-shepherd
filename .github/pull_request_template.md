## What and why

## Security impact
<!-- Does this add a route, a key, a permission, or widen what a phone can do? If yes, say how it is scoped, rate limited and audited. -->

## Test plan
- [ ] `go test -race ./...` (bridge)
- [ ] `swift test` (ios) / `./gradlew :app:testDebugUnitTest` (android)
- [ ] Checked on a device or emulator (screenshots if UI)
