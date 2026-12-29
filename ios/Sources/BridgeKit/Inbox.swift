import Foundation

/// Which agents are unread or pinned. An agent turns unread when it newly becomes blocked or done;
/// opening it (or "mark read") clears it. The first sighting never counts, so a fresh launch is quiet.
public struct Inbox: Codable, Equatable, Sendable {
    public var unread: Set<String> = []
    public var pinned: Set<String> = []
    private var last: [String: AgentStatus] = [:]
    private enum CodingKeys: String, CodingKey { case unread, pinned } // `last` is rebuilt on launch

    public init() {}

    public mutating func update(_ agents: [Agent]) {
        let live = Set(agents.map(\.id))
        for a in agents {
            if let was = last[a.id], was != a.agentStatus, a.agentStatus == .blocked || a.agentStatus == .done { unread.insert(a.id) }
            last[a.id] = a.agentStatus
        }
        last = last.filter { live.contains($0.key) }
        unread.formIntersection(live); pinned.formIntersection(live)
    }

    public mutating func markRead(_ id: String) { unread.remove(id) }
    public mutating func togglePin(_ id: String) { if !pinned.insert(id).inserted { pinned.remove(id) } }

    /// Pinned first; the sort is stable, so the rest keep herdr's order.
    public func sorted(_ agents: [Agent]) -> [Agent] {
        agents.filter { pinned.contains($0.id) } + agents.filter { !pinned.contains($0.id) }
    }
}
