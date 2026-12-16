# iOS app

Not distributed through the App Store yet, so you build it yourself with your own (free) Apple ID. Needs Xcode 16+ and [XcodeGen](https://github.com/yonaskolb/XcodeGen) (`brew install xcodegen`).

```sh
cd ios/App
DEVELOPMENT_TEAM=<your 10-char team id> xcodegen generate
open HerdrMobileApp.xcodeproj      # pick your iPhone, press Run
```

Find the team id in Xcode → Settings → Accounts → your team. The first launch needs Settings → General → VPN & Device Management → trust your developer certificate.

- A free Apple ID certificate expires after **7 days**; rebuild to renew. A paid developer account lasts a year.
- The write key is created in the Secure Enclave and needs Face ID or a passcode, so the phone must have one set.
- Tests for the signing and client code: `cd ios && swift test`.

Layout: `Sources/BridgeKit` (signing, client, pairing), `Sources/HerdrUI` (SwiftUI screens), `App/` (Xcode app target).
