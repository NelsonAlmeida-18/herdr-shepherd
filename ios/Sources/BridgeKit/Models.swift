import Foundation

public enum AgentStatus: String, Codable, Sendable {
    case idle, working, blocked, done, unknown

    public init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = AgentStatus(rawValue: raw) ?? .unknown
    }
}

public struct Agent: Codable, Identifiable, Hashable, Sendable {
    public var id: String { paneId }
    public let paneId: String
    public let agent: String?
    public let agentStatus: AgentStatus
    public let displayAgent: String?
    public let title: String?
    public let cwd: String?
    public let workspaceId: String?

    public var displayName: String { displayAgent ?? agent ?? "Agent" }
    public var folder: String? { cwd.map { ($0 as NSString).lastPathComponent } }
}

/// A plain pane (shell, editor). Read-only: the bridge has no input route for it.
public struct Terminal: Codable, Identifiable, Hashable, Sendable {
    public var id: String { paneId }
    public let paneId: String
    public let cwd: String?
    public let title: String?

    public var displayName: String { (cwd.map { ($0 as NSString).lastPathComponent }).flatMap { $0.isEmpty ? nil : $0 } ?? "Terminal" }
}

public struct Screen: Codable, Sendable {
    public let paneId: String
    public let text: String
    public let truncated: Bool
    public let revision: UInt64
    public let prompt: Prompt?
}

/// The agent's own numbered menu, detected by the bridge. `key` is the digit to send.
public struct Prompt: Codable, Sendable {
    public let question: String
    public let context: String?
    public let options: [PromptOption]
    public let kind: String?
    public let command: String?
    public let risk: Risk?
}

public struct Risk: Codable, Hashable, Sendable {
    public let level: String
    public let tags: [String]?
}

public struct PromptOption: Codable, Identifiable, Hashable, Sendable {
    public var id: String { key }
    public let key: String
    public let label: String
}

public struct DeviceInfo: Codable, Identifiable, Hashable, Sendable {
    public var id: String
    public let scope: String
    public let `self`: Bool
    /// Both keys of one phone share this name.
    public var name: String { id.replacingOccurrences(of: #"-(read|write)$"#, with: "", options: .regularExpression) }
}

public struct AuditEntry: Codable, Identifiable, Hashable, Sendable {
    public var id: String { (time ?? "") + (key ?? "") + (path ?? "") + msg }
    public let time: String?
    public let msg: String
    public let key: String?
    public let method: String?
    public let path: String?
    public let status: Int?
}

public enum BridgeError: Error, Equatable, LocalizedError {
    case unauthorized, forbidden, staleScreen, rateLimited, notAnAgent, agentBlocked
    case server(String), offline(String), insecureURL, pairingRejected, alreadyPaired(String, String?)

    public var errorDescription: String? {
        switch self {
        case .pairingRejected: "This code is invalid, expired or already used. Run the pair command on your computer again."
        case .alreadyPaired(let r, let w): "This computer already has keys named \(r). Remove them there (herdr-bridge devices rm --id \(r)\(w.map { " / --id \($0)" } ?? "")) and scan a fresh code."
        case .unauthorized: "The bridge rejected this device. Re-pair it on your computer."
        case .forbidden: "This device has read-only access."
        case .staleScreen: "The screen changed. Review it and try again."
        case .rateLimited: "Too many requests. Wait a moment."
        case .notAnAgent: "That pane is no longer running an agent."
        case .agentBlocked: "The agent is waiting on a prompt. Answer it with the key buttons."
        case .server(let c): "Bridge error: \(c)"
        case .offline(let m): "Can't reach the bridge. \(m)"
        case .insecureURL: "Use an https:// address (Tailscale Serve) or localhost."
        }
    }
}

public struct ChangedFile: Codable, Hashable, Sendable {
    public let path: String
    public let status: String
    /// Review checklist state kept by the bridge; resets when the file changes again.
    public let viewed: Bool
    public var untracked: Bool { status == "??" }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decode(String.self, forKey: .path)
        status = try c.decode(String.self, forKey: .status)
        viewed = try c.decodeIfPresent(Bool.self, forKey: .viewed) ?? false
    }
}

public struct Changes: Codable, Sendable {
    public let root: String
    public let branch: String
    public let files: [ChangedFile]
    public let diff: String
    public let truncated: Bool
}

public struct FileContent: Codable, Sendable {
    public let path: String
    public let size: Int
    public let kind: String // text | image | binary
    public let text: String?
    public let base64: String?
}

public struct DiffLine: Hashable, Sendable {
    public enum Kind: Sendable { case add, del, hunk, context, meta }
    public let kind: Kind
    public let text: String
}

public struct FileDiff: Identifiable, Hashable, Sendable {
    public var id: String { path }
    public let path: String
    public let lines: [DiffLine]
    public var additions: Int { lines.filter { $0.kind == .add }.count }
    public var deletions: Int { lines.filter { $0.kind == .del }.count }
}

/// Splits a unified `git diff` into per-file sections.
public func parseDiff(_ text: String) -> [FileDiff] {
    var out: [FileDiff] = []
    var path: String?, lines: [DiffLine] = [], inHunk = false
    func flush() { if let p = path { out.append(FileDiff(path: p, lines: lines)) } }
    for raw in text.split(separator: "\n", omittingEmptySubsequences: false) {
        let l = String(raw)
        if l.hasPrefix("diff --git ") {
            flush(); lines = []; inHunk = false
            path = l.components(separatedBy: " b/").last ?? l
        } else if l.hasPrefix("@@") { inHunk = true; lines.append(DiffLine(kind: .hunk, text: l))
        } else if inHunk, l.hasPrefix("+") { lines.append(DiffLine(kind: .add, text: l))
        } else if inHunk, l.hasPrefix("-") { lines.append(DiffLine(kind: .del, text: l))
        } else if inHunk { lines.append(DiffLine(kind: .context, text: l))
        } else if path != nil, !l.isEmpty { lines.append(DiffLine(kind: .meta, text: l)) }
    }
    flush()
    return out
}

public struct ChatMessage: Codable, Identifiable, Hashable, Sendable {
    public var id: Int { i }
    public let i: Int
    public let role: String // user | assistant | tool
    public let text: String
    public let ts: String?
}

public struct Transcript: Codable, Sendable {
    public let agent: String
    public let total: Int
    public let hasMore: Bool
    public let messages: [ChatMessage]
}

/// Go's RFC 3339 times carry up to nanoseconds, which ISO8601DateFormatter can't parse.
public func bridgeDate(_ s: String) -> Date? {
    let t = s.replacingOccurrences(of: #"\.\d+"#, with: "", options: .regularExpression)
    guard let d = ISO8601DateFormatter().date(from: t), d.timeIntervalSince1970 > 0 else { return nil }
    return d
}

public struct PullRequest: Decodable, Hashable, Sendable {
    public struct Check: Decodable, Hashable, Sendable {
        public let name: String
        public let state: String // pass | fail | pending | skipped
    }
    public enum Readiness: Sendable { case ready, blocked, unconfirmed }

    public let number: Int
    public let title: String
    public let url: String
    public let state: String
    public let draft: Bool
    public let checks: [Check]
    public let checkCounts: [String: Int]?
    /// -1 when the bridge could not ask GitHub.
    public let unresolvedThreads: Int
    public let openTodos: Int
    public let blockers: [String]?
    public let ready: Bool

    public func count(_ state: String) -> Int { checkCounts?[state] ?? checks.filter { $0.state == state }.count }
    public var threadsKnown: Bool { unresolvedThreads >= 0 }
    /// Never "ready" while the review threads are unknown, whatever the bridge says.
    public var readiness: Readiness {
        if !blockers.orEmpty.isEmpty { return .blocked }
        return ready && threadsKnown ? .ready : .unconfirmed
    }
    public var reasons: [String] { blockers.orEmpty + (threadsKnown ? [] : ["Couldn't check review threads"]) }
}

private extension Optional where Wrapped == [String] { var orEmpty: [String] { self ?? [] } }

/// `pr` is nil when the branch has no pull request.
public struct MergeStatus: Decodable, Sendable { public let pr: PullRequest? }

public struct Turn: Decodable, Identifiable, Hashable, Sendable {
    public var id: Int { n }
    public let n: Int
    public let started: String
    public let ended: String?
    public let files: Int
    public let running: Bool
    public var startedAt: Date? { bridgeDate(started) }
}

public struct Turns: Decodable, Sendable {
    public let turns: [Turn] // newest first
    public let running: Bool
}

public struct TurnDiff: Decodable, Sendable {
    public let n: Int
    public let diff: String
    public let truncated: Bool
}

public struct DispatchTemplate: Decodable, Identifiable, Hashable, Sendable {
    public var id: String { name }
    public let name: String
    public let agent: String
    public let repo: String
}

public struct DispatchTemplates: Decodable, Sendable {
    public let available: Bool
    public let templates: [DispatchTemplate]
}

public struct DispatchResult: Decodable, Sendable {
    public let status: String
    public let pane: String
    public let branch: String
}

public struct BluetoothLid: Decodable, Sendable, Equatable {
    public let available: Bool
    public let enabled: Bool
}

/// The Mac's battery guard: `state` is ok | low | waiting | asleep.
public struct BatteryStatus: Decodable, Sendable, Equatable {
    public let available: Bool
    public let percent: Int?
    public let onBattery: Bool?
    public let threshold: Int?
    public let state: String?
    public var warning: String? {
        guard available, onBattery == true, let p = percent, let t = threshold, state != "ok" else { return nil }
        return state == "low" ? "Mac battery \(p)%. It will sleep at \(t)% once agents are idle."
                              : "Mac battery \(p)%. Sleeping as soon as agents finish."
    }
}

public struct SessionNote: Decodable, Sendable, Identifiable, Equatable {
    public let id: String
    public let time: String
    public let text: String
    public let from: String
    public var date: Date? { bridgeDate(time) }
}

struct NotesReply: Decodable { let notes: [SessionNote] }

public struct AutoApproveStatus: Decodable, Sendable {
    public let available: Bool
    public let enabled: Bool
    public let until: String?
    public let approved: Int?
    public var untilDate: Date? { until.flatMap(bridgeDate) }
}

public struct Upload: Decodable, Sendable {
    public let path: String
    public let bytes: Int
}
