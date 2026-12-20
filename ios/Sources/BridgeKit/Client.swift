import Foundation

struct BluetoothLidReply: Decodable { let bluetoothLid: BluetoothLid; let battery: BatteryStatus? }

public struct BridgeClient: Sendable {
    public let base: URL
    let reader: any RequestSigner
    let writer: (any RequestSigner)?
    let session: URLSession

    public init(base: URL, reader: any RequestSigner, writer: (any RequestSigner)?) throws {
        try Self.checkBase(base)
        self.base = base; self.reader = reader; self.writer = writer
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 45 // SSE heartbeats arrive every 20s
        cfg.waitsForConnectivity = false
        cfg.httpCookieStorage = nil
        session = URLSession(configuration: cfg)
    }

    public var canWrite: Bool { writer != nil }

    /// https only (or loopback for local testing), no path prefix.
    static func checkBase(_ base: URL) throws {
        guard let host = base.host, base.path.isEmpty || base.path == "/" else { throw BridgeError.insecureURL }
        let loopback = ["localhost", "127.0.0.1", "::1"].contains(host)
        guard base.scheme == "https" || (base.scheme == "http" && loopback) else { throw BridgeError.insecureURL }
    }

    func request(_ method: String, _ path: String, query: [URLQueryItem] = [], body: Data = Data(), contentType: String = "application/json", timeout: TimeInterval? = nil,
                 signer: any RequestSigner, now: Date = Date(), nonce: String = UUID().uuidString.replacingOccurrences(of: "-", with: "")) async throws -> URLRequest {
        var c = URLComponents()
        c.percentEncodedPath = path
        c.queryItems = query.isEmpty ? nil : query
        let uri = c.percentEncodedPath + (c.percentEncodedQuery.map { "?" + $0 } ?? "")
        guard let url = URL(string: uri, relativeTo: base) else { throw BridgeError.insecureURL }
        let ts = Int(now.timeIntervalSince1970)
        let sig = try await signer.sign(signingString(method: method, requestURI: uri, ts: ts, nonce: nonce, body: body))
        var r = URLRequest(url: url)
        r.httpMethod = method
        if !body.isEmpty { r.httpBody = body; r.setValue(contentType, forHTTPHeaderField: "Content-Type") }
        if let timeout { r.timeoutInterval = timeout }
        r.setValue(signer.keyID, forHTTPHeaderField: "X-Key-Id")
        r.setValue(String(ts), forHTTPHeaderField: "X-Ts")
        r.setValue(nonce, forHTTPHeaderField: "X-Nonce")
        r.setValue(sig.base64EncodedString(), forHTTPHeaderField: "X-Sig")
        return r
    }

    private func send<T: Decodable>(_ req: URLRequest, as: T.Type) async throws -> T {
        let (data, resp): (Data, URLResponse)
        do { (data, resp) = try await session.data(for: req) } catch { throw BridgeError.offline(error.localizedDescription) }
        let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard code == 200 else { throw Self.map(code, data) }
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        return try d.decode(T.self, from: data)
    }

    static func map(_ code: Int, _ data: Data) -> BridgeError {
        let name = (try? JSONSerialization.jsonObject(with: data) as? [String: String])?["error"] ?? ""
        switch (code, name) {
        case (403, "autoapprove_disabled"): return .server("Auto-approve is off on your computer. Start the bridge with --allow-autoapprove to use it.")
        case (403, "dispatch_disabled"): return .server("Starting agents is off on your computer. Start the bridge with --allow-dispatch to use it.")
        case (404, "unknown_template"): return .server("That template no longer exists on your computer.")
        case (404, "no_such_turn"): return .server("That turn is no longer available.")
        case (429, "dispatch_limit"): return .server("Too many agents started this hour. Try again later.")
        case (415, _): return .server("Only PNG, JPEG, GIF and WebP images can be attached.")
        case (413, _) where name != "too_large": return .server("That image is too large (5 MB maximum).")
        case (403, "blocked_file"), (403, "outside_repo"): return .server("This file can't be shown (credentials or outside the repo).")
        case (401, _): return .unauthorized
        case (403, _): return .forbidden
        case (429, _): return .rateLimited
        case (_, "stale_screen"): return .staleScreen
        case (_, "agent_blocked"): return .agentBlocked
        case (404, "no_such_agent"), (404, "no_such_terminal"): return .notAnAgent
        case (404, "no_transcript"): return .server("The chat history isn't available for this agent yet (only Claude and Copilot sessions are supported).")
        case (404, "no_repo"): return .server("This agent's folder is not a git repository.")
        case (413, "too_large"): return .server("This file is too large to preview.")
        default: return .server(name.isEmpty ? "HTTP \(code)" : name)
        }
    }

    public func agents() async throws -> [Agent] {
        struct R: Decodable { let agents: [Agent] }
        return try await send(request("GET", "/v1/agents", signer: reader), as: R.self).agents
    }

    /// The last `limit` messages of the agent's saved conversation (max 500).
    public func transcript(_ pane: String, limit: Int = 60) async throws -> Transcript {
        try await send(request("GET", "/v1/agents/\(pane)/transcript", query: [.init(name: "limit", value: String(limit))], signer: reader), as: Transcript.self)
    }

    public func changes(_ pane: String) async throws -> Changes {
        try await send(request("GET", "/v1/agents/\(pane)/changes", signer: reader), as: Changes.self)
    }

    public func file(_ path: String, pane: String) async throws -> FileContent {
        try await send(request("GET", "/v1/agents/\(pane)/file", query: [.init(name: "path", value: path)], signer: reader), as: FileContent.self)
    }

    public func merge(_ pane: String) async throws -> PullRequest? {
        try await send(request("GET", "/v1/agents/\(pane)/merge", signer: reader), as: MergeStatus.self).pr
    }

    public func turns(_ pane: String) async throws -> Turns {
        try await send(request("GET", "/v1/agents/\(pane)/turns", signer: reader), as: Turns.self)
    }

    public func turnDiff(_ n: Int, pane: String) async throws -> TurnDiff {
        try await send(request("GET", "/v1/agents/\(pane)/turns/\(n)", signer: reader), as: TurnDiff.self)
    }

    public func autoApprove(_ pane: String) async throws -> AutoApproveStatus {
        try await send(request("GET", "/v1/agents/\(pane)/autoapprove", signer: reader), as: AutoApproveStatus.self)
    }

    /// 0 minutes cancels.
    public func setAutoApprove(minutes: Int, pane: String) async throws {
        try await write("/v1/agents/\(pane)/autoapprove", ["minutes": minutes])
    }

    public func bluetoothLid() async throws -> BluetoothLid {
        try await send(request("GET", "/v1/settings", signer: reader), as: BluetoothLidReply.self).bluetoothLid
    }

    /// nil when the bridge is older than the battery guard or the Mac has no battery.
    public func battery() async throws -> BatteryStatus? {
        try await send(request("GET", "/v1/settings", signer: reader), as: BluetoothLidReply.self).battery
    }

    public func setBluetoothLid(_ on: Bool) async throws -> BluetoothLid {
        guard let writer else { throw BridgeError.forbidden }
        let body = try JSONSerialization.data(withJSONObject: ["bluetooth_lid": on])
        return try await send(request("POST", "/v1/settings", body: body, signer: writer), as: BluetoothLidReply.self).bluetoothLid
    }

    public func notes(_ pane: String) async throws -> [SessionNote] {
        try await send(request("GET", "/v1/agents/\(pane)/notes", signer: reader), as: NotesReply.self).notes
    }

    public func addNote(_ text: String, pane: String) async throws -> [SessionNote] { try await editNotes(["text": text], pane) }
    public func deleteNote(_ id: String, pane: String) async throws -> [SessionNote] { try await editNotes(["delete": id], pane) }

    private func editNotes(_ json: [String: String], _ pane: String) async throws -> [SessionNote] {
        guard let writer else { throw BridgeError.forbidden }
        let body = try JSONSerialization.data(withJSONObject: json)
        return try await send(request("POST", "/v1/agents/\(pane)/notes", body: body, signer: writer), as: NotesReply.self).notes
    }

    public func dispatchTemplates() async throws -> DispatchTemplates {
        try await send(request("GET", "/v1/dispatch/templates", signer: reader), as: DispatchTemplates.self)
    }

    /// Creates a worktree and starts the agent, which takes up to ~40 s.
    public func dispatch(template: String, prompt: String) async throws -> DispatchResult {
        guard let writer else { throw BridgeError.forbidden }
        let body = try JSONSerialization.data(withJSONObject: ["template": template, "prompt": prompt])
        return try await send(request("POST", "/v1/dispatch", body: body, timeout: 90, signer: writer), as: DispatchResult.self)
    }

    /// `paths` is capped at 200 by the bridge.
    public func setViewed(_ paths: [String], viewed: Bool, pane: String) async throws {
        try await write("/v1/agents/\(pane)/viewed", ["paths": paths, "viewed": viewed])
    }

    /// The signature covers the sha256 of the raw image bytes, like any other body.
    public func upload(_ image: Data, pane: String) async throws -> Upload {
        guard let writer else { throw BridgeError.forbidden }
        return try await send(request("POST", "/v1/agents/\(pane)/upload", body: image, contentType: "application/octet-stream", timeout: 90, signer: writer), as: Upload.self)
    }

    public func terminals() async throws -> [Terminal] {
        struct R: Decodable { let terminals: [Terminal] }
        return try await send(request("GET", "/v1/terminals", signer: reader), as: R.self).terminals
    }

    /// Scrollback is capped at 2000 lines by the bridge.
    public func screen(_ pane: String, lines: Int = 200, terminal: Bool = false) async throws -> Screen {
        try await send(request("GET", "/v1/\(terminal ? "terminals" : "agents")/\(pane)/screen", query: [.init(name: "lines", value: String(lines))], signer: reader), as: Screen.self)
    }

    /// `revision` binds the action to the screen the user actually looked at.
    public func sendKeys(_ keys: [String], pane: String, revision: UInt64) async throws {
        try await write("/v1/agents/\(pane)/keys", ["keys": keys, "revision": revision])
    }

    public func prompt(_ text: String, pane: String, revision: UInt64) async throws {
        try await write("/v1/agents/\(pane)/prompt", ["text": text, "revision": revision])
    }

    public func devices() async throws -> [DeviceInfo] {
        struct R: Decodable { let devices: [DeviceInfo] }
        return try await send(request("GET", "/v1/devices", signer: reader), as: R.self).devices
    }

    public func audit(limit: Int = 50) async throws -> [AuditEntry] {
        struct R: Decodable { let entries: [AuditEntry] }
        return try await send(request("GET", "/v1/audit", query: [URLQueryItem(name: "limit", value: String(limit))], signer: reader), as: R.self).entries
    }

    /// Removes the device and its read/write sibling.
    public func revoke(_ id: String) async throws {
        try await write("/v1/devices/\(id)", method: "DELETE")
    }

    /// Revokes every device. Re-pairing needs the computer.
    public func panic() async throws {
        try await write("/v1/panic", ["confirm": "panic"])
    }

    private func write(_ path: String, _ json: [String: Any]? = nil, method: String = "POST") async throws {
        guard let writer else { throw BridgeError.forbidden }
        struct R: Decodable {}
        let body = try json.map { try JSONSerialization.data(withJSONObject: $0) } ?? Data()
        _ = try await send(request(method, path, body: body, signer: writer), as: R.self)
    }

    public enum Event: Sendable { case opened, changed }

    /// Each (re)connect is freshly signed. The stream finishes when the connection drops.
    public func events() -> AsyncThrowingStream<Event, Error> {
        AsyncThrowingStream { cont in
            let task = Task {
                do {
                    let req = try await request("GET", "/v1/events", signer: reader)
                    let (bytes, resp) = try await session.bytes(for: req)
                    let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
                    guard code == 200 else { throw Self.map(code, Data()) }
                    cont.yield(.opened)
                    for try await line in bytes.lines where line.hasPrefix("data:") { cont.yield(.changed) }
                    cont.finish()
                } catch { cont.finish(throwing: error) }
            }
            cont.onTermination = { _ in task.cancel() }
        }
    }
}
