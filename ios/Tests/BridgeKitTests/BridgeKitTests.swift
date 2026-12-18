import CryptoKit
import Foundation
import Testing
@testable import BridgeKit

@Suite struct BridgeKitTests {
    private func client(_ s: String = "https://mac.tailnet.ts.net") throws -> (BridgeClient, SoftwareSigner) {
        let signer = SoftwareSigner(keyID: "phone-write")
        return (try BridgeClient(base: URL(string: s)!, reader: signer, writer: signer), signer)
    }

    @Test func parsesUnifiedDiff() {
        let d = "diff --git a/x/a.txt b/x/a.txt\nindex 1..2 100644\n--- a/x/a.txt\n+++ b/x/a.txt\n@@ -1,2 +1,2 @@\n keep\n-old\n+new\n+more\ndiff --git a/b.md b/b.md\nnew file mode 100644\n--- /dev/null\n+++ b/b.md\n@@ -0,0 +1 @@\n+# hi"
        let f = parseDiff(d)
        #expect(f.map(\.path) == ["x/a.txt", "b.md"])
        #expect(f[0].additions == 2 && f[0].deletions == 1) // "---"/"+++" headers are not counted
        #expect(f[1].additions == 1 && f[1].deletions == 0)
    }

    @Test func rejectsInsecureOrPathedBase() throws {
        let s = SoftwareSigner(keyID: "r")
        for bad in ["http://mac.tailnet.ts.net", "http://192.168.1.2:7777", "https://x.ts.net/prefix", "ftp://x"] {
            #expect(throws: BridgeError.self, "\(bad)") { try BridgeClient(base: URL(string: bad)!, reader: s, writer: nil) }
        }
        _ = try BridgeClient(base: URL(string: "http://127.0.0.1:7777")!, reader: s, writer: nil)
    }

    @Test func errorMapping() {
        func m(_ c: Int, _ j: String) -> BridgeError { BridgeClient.map(c, Data(j.utf8)) }
        #expect(m(401, "") == .unauthorized)
        #expect(m(403, "") == .forbidden)
        #expect(m(409, #"{"error":"stale_screen"}"#) == .staleScreen)
        #expect(m(409, #"{"error":"agent_blocked"}"#) == .agentBlocked)
        #expect(m(404, #"{"error":"no_such_agent"}"#) == .notAnAgent)
        #expect(m(502, #"{"error":"herdr_unreachable"}"#) == .server("herdr_unreachable"))
    }

    @Test func unknownStatusDecodesSafely() throws {
        let j = #"{"agents":[{"pane_id":"w1:p1","agent":"claude","agent_status":"somethingnew","cwd":"/a/b/proj"}]}"#
        struct R: Decodable { let agents: [Agent] }
        let d = JSONDecoder(); d.keyDecodingStrategy = .convertFromSnakeCase
        let a = try d.decode(R.self, from: Data(j.utf8)).agents[0]
        #expect(a.agentStatus == .unknown)
        #expect(a.folder == "proj")
    }

    /// Emits a request signed by the real client code; bridge/auth_test verifies it with the Go implementation.
    @Test func signedRequestMatchesWireAndEmitsFixture() async throws {
        let (c, signer) = try client()
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let body = try JSONSerialization.data(withJSONObject: ["keys": ["y"], "revision": 7])
        let req = try await c.request("POST", "/v1/agents/w1:p1/keys", query: [.init(name: "a", value: "b c")], body: body,
                                      signer: signer, now: now, nonce: "0123456789abcdef0123456789abcdef")
        let url = try #require(req.url)
        let wire = URLComponents(url: url, resolvingAgainstBaseURL: true)!
        let uri = wire.percentEncodedPath + "?" + wire.percentEncodedQuery!
        #expect(uri == "/v1/agents/w1:p1/keys?a=b%20c")
        let sig = Data(base64Encoded: try #require(req.value(forHTTPHeaderField: "X-Sig")))!
        let msg = signingString(method: "POST", requestURI: uri, ts: 1_800_000_000, nonce: "0123456789abcdef0123456789abcdef", body: body)
        #expect(try signer.key.publicKey.isValidSignature(.init(derRepresentation: sig), for: msg))

        if let out = ProcessInfo.processInfo.environment["FIXTURE_OUT"] {
            let fx: [String: Any] = ["pub": signer.publicKeyBase64, "id": "phone-write", "method": "POST", "uri": uri, "ts": 1_800_000_000,
                                     "nonce": "0123456789abcdef0123456789abcdef", "body": String(data: body, encoding: .utf8)!,
                                     "sig": sig.base64EncodedString()]
            try JSONSerialization.data(withJSONObject: fx, options: [.sortedKeys, .prettyPrinted]).write(to: URL(fileURLWithPath: out))
        }
    }

    @Test func decodesPromptAndAdminPayloads() throws {
        let d = JSONDecoder(); d.keyDecodingStrategy = .convertFromSnakeCase
        let sc = try d.decode(Screen.self, from: Data(#"{"pane_id":"p","text":"t","truncated":false,"revision":3,"prompt":{"question":"Proceed?","options":[{"key":"1","label":"Yes"},{"key":"3","label":"No"}]}}"#.utf8))
        #expect(sc.prompt?.options.map(\.key) == ["1", "3"])
        #expect(try d.decode(Screen.self, from: Data(#"{"pane_id":"p","text":"t","truncated":false,"revision":3}"#.utf8)).prompt == nil)
        let dev = try d.decode(DeviceInfo.self, from: Data(#"{"id":"iphone-1a2b-write","scope":"write","self":true}"#.utf8))
        #expect(dev.name == "iphone-1a2b" && dev.`self`)
    }

    @Test func adminCallsUseTheWriteKey() async throws {
        let (c, w) = try client()
        let r = try await c.request("DELETE", "/v1/devices/iphone-1a2b-read", signer: w)
        #expect(r.httpMethod == "DELETE" && r.value(forHTTPHeaderField: "X-Key-Id") == "phone-write")
        let ro = try BridgeClient(base: URL(string: "https://x.ts.net")!, reader: w, writer: nil)
        await #expect(throws: BridgeError.forbidden) { try await ro.panic() }
        await #expect(throws: BridgeError.forbidden) { try await ro.revoke("x") }
    }

    @Test func pairingOfferParsing() {
        let t = "0123456789abcdefghijkl"
        let ok = "herdrbridge://pair?u=https%3A%2F%2Fmac.tailnet.ts.net&t=\(t)"
        #expect(PairingOffer.parse(ok)?.base.absoluteString == "https://mac.tailnet.ts.net")
        #expect(PairingOffer.parse(ok)?.token == t)
        #expect(PairingOffer.parse("  \(ok)\n") != nil)
        for bad in ["https://mac.tailnet.ts.net", "herdrbridge://other?u=https%3A%2F%2Fx.ts.net&t=\(t)",
                    "herdrbridge://pair?u=http%3A%2F%2Fevil.example&t=\(t)", "herdrbridge://pair?u=https%3A%2F%2Fx.ts.net%2Fp&t=\(t)",
                    "herdrbridge://pair?u=https%3A%2F%2Fx.ts.net&t=short", "herdrbridge://pair?u=https%3A%2F%2Fx.ts.net&t=\(t)%0A%0A%0A", "herdrbridge://pair?t=\(t)"] {
            #expect(PairingOffer.parse(bad) == nil, "\(bad)")
        }
    }

    /// Opt in with BRIDGE_PAIR_CODE (output of `herdr-bridge pair --text` against a bridge on 127.0.0.1:7777). Single use.
    @Test(.enabled(if: ProcessInfo.processInfo.environment["BRIDGE_PAIR_CODE"] != nil))
    func livePairing() async throws {
        let offer = try #require(PairingOffer.parse(ProcessInfo.processInfo.environment["BRIDGE_PAIR_CODE"]!))
        let r = SoftwareSigner(keyID: "qr-read"), w = SoftwareSigner(keyID: "qr-write")
        try await Pairing.enroll(offer, reader: r, writer: w)
        let c = try BridgeClient(base: offer.base, reader: r, writer: w)
        _ = try await c.agents()
        await #expect(throws: BridgeError.pairingRejected) { try await Pairing.enroll(offer, reader: r, writer: w) }
    }

    /// Drives the real client against a running bridge. Opt in with BRIDGE_LIVE_DIR (dir with phone-read.pem, phone-write.pem).
    @Test(.enabled(if: ProcessInfo.processInfo.environment["BRIDGE_LIVE_DIR"] != nil))
    func liveAgainstBridge() async throws {
        let dir = ProcessInfo.processInfo.environment["BRIDGE_LIVE_DIR"]!
        func load(_ n: String) throws -> SoftwareSigner {
            let pem = try String(contentsOfFile: "\(dir)/\(n).pem", encoding: .utf8)
            return SoftwareSigner(keyID: n, key: try P256.Signing.PrivateKey(pemRepresentation: pem))
        }
        let c = try BridgeClient(base: URL(string: "http://127.0.0.1:7777")!, reader: try load("phone-read"), writer: try load("phone-write"))
        let agents = try await c.agents()
        let a = try #require(agents.first { $0.agent == "claude" })
        let scr = try await c.screen(a.paneId)
        #expect(!scr.text.contains("sk-abcdef"))
        await #expect(throws: BridgeError.staleScreen) { try await c.sendKeys(["n"], pane: a.paneId, revision: scr.revision + 999) }
        try await c.sendKeys(["y", "enter"], pane: a.paneId, revision: scr.revision)
        try await Task.sleep(for: .seconds(1))
        #expect(try await c.screen(a.paneId).text.contains("got:[y]"))
        await #expect(throws: BridgeError.notAnAgent) { try await c.sendKeys(["y"], pane: "w1:p77", revision: 0) }
        let ro = try BridgeClient(base: URL(string: "http://127.0.0.1:7777")!, reader: try load("phone-read"), writer: try load("phone-read"))
        await #expect(throws: BridgeError.forbidden) { try await ro.sendKeys(["y"], pane: a.paneId, revision: 0) }
        let bogus = try BridgeClient(base: URL(string: "http://127.0.0.1:7777")!, reader: SoftwareSigner(keyID: "phone-read"), writer: nil)
        await #expect(throws: BridgeError.unauthorized) { _ = try await bogus.agents() }
        var it = c.events().makeAsyncIterator()
        _ = try await it.next()
    }
}

@Suite struct VoiceReplyTests {
    private let opts = [
        PromptOption(key: "1", label: "Yes"),
        PromptOption(key: "2", label: "Yes, and don't ask again for this command"),
        PromptOption(key: "3", label: "No, and tell the agent what to do differently"),
    ]

    @Test func affirmative() {
        #expect(matchSpokenOption("Yes!", options: opts)?.key == "1")
        #expect(matchSpokenOption("okay, go ahead", options: opts)?.key == "1")
    }

    @Test func negative() {
        #expect(matchSpokenOption("No.", options: opts)?.key == "3")
        #expect(matchSpokenOption("don’t", options: opts)?.key == "3")
    }

    @Test func numbers() {
        #expect(matchSpokenOption("option two", options: opts)?.key == "2")
        #expect(matchSpokenOption("number 3", options: opts)?.key == "3")
        #expect(matchSpokenOption("first", options: opts)?.key == "1")
        #expect(matchSpokenOption("option nine", options: opts) == nil)
    }

    @Test func persistentYesIsNeverSpokenYes() {
        let only = [PromptOption(key: "1", label: "Yes, allow all edits during this session"), PromptOption(key: "2", label: "No")]
        #expect(matchSpokenOption("yes", options: only) == nil)
    }

    @Test func ambiguousOrUnmatched() {
        #expect(matchSpokenOption("yes no", options: opts) == nil)
        #expect(matchSpokenOption("yes option two", options: opts) == nil)
        #expect(matchSpokenOption("one or two", options: opts) == nil)
        #expect(matchSpokenOption("", options: opts) == nil)
        #expect(matchSpokenOption("banana", options: opts) == nil)
    }

    @Test func promptDecodesOldAndNewBridges() throws {
        let old = #"{"question":"q","options":[{"key":"1","label":"Yes"}]}"#
        let new = #"{"question":"q","options":[],"kind":"command","command":"rm -rf x","risk":{"level":"high","tags":["delete"]}}"#
        #expect(try JSONDecoder().decode(Prompt.self, from: Data(old.utf8)).risk == nil)
        let p = try JSONDecoder().decode(Prompt.self, from: Data(new.utf8))
        #expect(p.kind == "command" && p.command == "rm -rf x" && p.risk == Risk(level: "high", tags: ["delete"]))
    }
}

@Suite struct DiffLinesTests {
    private let diff = "diff --git a/a.txt b/a.txt\nindex 1..2 100644\n--- a/a.txt\n+++ b/a.txt\n@@ -10,3 +20,4 @@ func f\n keep\n-old\n+new\n+more\n\\ No newline at end of file\n@@ -40 +50 @@\n-x\n+y"

    @Test func numbersLinesFromHunkHeaders() throws {
        let lines = try #require(parseDiff(diff).first).lines
        let refs = diffLineRefs(lines).map { $0.map { "\($0.number)\($0.isNew ? "n" : "o")" } }
        #expect(refs == [nil, nil, nil, nil, "20n", "11o", "21n", "22n", nil, nil, "40o", "50n"])
    }

    @Test func promptFormatAndSanitizing() {
        let line = DiffLine(kind: .add, text: "+let x = 1\u{202E}")
        let p = reviewCommentPrompt(path: "a/b.swift", ref: DiffLineRef(number: 7, isNew: true), line: line, comment: " why?\u{0}\nnot ok\u{7} ")
        #expect(p == "Review comment on a/b.swift line 7 (new):\n> let x = 1\nwhy?\nnot ok")
        #expect(reviewCommentPrompt(path: "p", ref: DiffLineRef(number: 1, isNew: false), line: line, comment: " \n") == nil)
    }

    @Test func promptClips() throws {
        let long = DiffLine(kind: .del, text: "-" + String(repeating: "a", count: 500))
        let p = try #require(reviewCommentPrompt(path: "p", ref: DiffLineRef(number: 1, isNew: false), line: long, comment: String(repeating: "b", count: 2000)))
        #expect(p.hasPrefix("Review comment on p line 1 (old):\n> " + String(repeating: "a", count: 200) + "\n" + String(repeating: "b", count: 1000)))
        #expect(p.count == "Review comment on p line 1 (old):\n> ".count + 200 + 1 + 1000)
    }
}
