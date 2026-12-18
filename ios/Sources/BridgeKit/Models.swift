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
    public var untracked: Bool { status == "??" }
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
