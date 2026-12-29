import BridgeKit
import Foundation
import Observation
import SwiftUI

public enum Link: Equatable {
    case idle, connecting, live, offline(String)
    var label: String {
        switch self {
        case .idle: "Not connected"
        case .connecting: "Connecting"
        case .live: "Live"
        case .offline: "Offline"
        }
    }
}

@MainActor @Observable
public final class AppModel {
    public private(set) var client: BridgeClient?
    public private(set) var agents: [Agent] = []
    public private(set) var terminals: [Terminal] = []
    public private(set) var link: Link = .idle
    public private(set) var loaded = false
    public private(set) var hardwareBacked = true
    public private(set) var battery: BatteryStatus?
    @ObservationIgnored private var batteryAt = Date.distantPast
    /// Agent to open, handed in by a `herdrbridge://agent` link from a push alert.
    public var openPane: String?
    /// What each blocked agent is asking (last screen lines), so the list can show it without opening the agent.
    public private(set) var questions: [String: String] = [:]
    @ObservationIgnored private var questionFetchedAt: [String: Date] = [:]
    @ObservationIgnored private var loop: Task<Void, Never>?
    public private(set) var inbox: Inbox = {
        UserDefaults.standard.data(forKey: "inbox").flatMap { try? JSONDecoder().decode(Inbox.self, from: $0) } ?? Inbox()
    }() {
        didSet { UserDefaults.standard.set(try? JSONEncoder().encode(inbox), forKey: "inbox") }
    }

    public static let urlKey = "bridgeURL"

    public init() { configure() }

    /// Builds the client from stored URL + keys. Returns false when setup is incomplete.
    @discardableResult
    public func configure() -> Bool {
        guard let s = UserDefaults.standard.string(forKey: Self.urlKey), let url = URL(string: s),
              let r = try? KeyVault.signer(id: KeyVault.readID, createIfMissing: false) else { client = nil; return false }
        let w = try? KeyVault.signer(id: KeyVault.writeID, createIfMissing: false)
        hardwareBacked = r.isHardwareBacked && (w?.isHardwareBacked ?? true)
        client = try? BridgeClient(base: url, reader: r, writer: w)
        return client != nil
    }

    public func reset() {
        stop(); KeyVault.forget()
        UserDefaults.standard.removeObject(forKey: Self.urlKey)
        agents = []; terminals = []; loaded = false; client = nil
    }

    public func start() {
        guard loop == nil, let client else { return }
        link = .connecting
        loop = Task { [weak self] in
            var delay = 2.0
            while !Task.isCancelled {
                do {
                    for try await ev in client.events() {
                        guard let self else { return }
                        if ev == .opened { delay = 2; link = .live }
                        await refresh()
                    }
                    throw BridgeError.offline("Connection closed.")
                } catch {
                    if Task.isCancelled { return }
                    self?.link = .offline((error as? LocalizedError)?.errorDescription ?? error.localizedDescription)
                    if let e = error as? BridgeError, e == .unauthorized { return } // retrying can't fix it
                    try? await Task.sleep(for: .seconds(delay))
                    delay = min(delay * 2, 30)
                }
            }
        }
    }

    public func stop() { loop?.cancel(); loop = nil; link = .idle }

    public func refresh() async {
        guard let client else { return }
        do { agents = try await client.agents(); loaded = true
            inbox.update(agents)
            if case .offline = link { link = .live } } catch {
            link = .offline((error as? LocalizedError)?.errorDescription ?? error.localizedDescription)
            return
        }
        terminals = (try? await client.terminals()) ?? []
        if Date().timeIntervalSince(batteryAt) > 20 {
            batteryAt = Date()
            battery = try? await client.battery()
        }
        await refreshQuestions(client)
    }

    public func markRead(_ id: String) { if inbox.unread.contains(id) { inbox.markRead(id) } }
    public func togglePin(_ id: String) { inbox.togglePin(id) }

    /// Swipe action: Esc without opening the agent, so the revision is read just before sending.
    public func escape(_ pane: String) async throws {
        guard let client else { return }
        try await client.sendKeys(["esc"], pane: pane, revision: try await client.screen(pane, lines: 1).revision)
        await refresh()
    }

    private func refreshQuestions(_ client: BridgeClient) async {
        let blocked = agents.filter { $0.agentStatus == .blocked }.prefix(5)
        questions = questions.filter { q in blocked.contains { $0.id == q.key } }
        for a in blocked where Date().timeIntervalSince(questionFetchedAt[a.id] ?? .distantPast) > 2 {
            questionFetchedAt[a.id] = Date()
            if let s = try? await client.screen(a.paneId) { questions[a.id] = s.prompt.flatMap { $0.question.isEmpty ? nil : $0.question } ?? s.text.tail(2) }
        }
    }
}
