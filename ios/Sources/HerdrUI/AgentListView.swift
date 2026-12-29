import BridgeKit
import SwiftUI

public struct AgentListView: View {
    @Environment(AppModel.self) private var model
    @State private var showSettings = false
    @State private var showNew = false
    @State private var templates: [DispatchTemplate] = []

    public init() {}

    private func group(_ s: Set<AgentStatus>) -> [Agent] { model.inbox.sorted(model.agents.filter { s.contains($0.agentStatus) }) }
    private var blockedCount: Int { group([.blocked]).count }

    public var body: some View {
        List {
            if case .offline(let msg) = model.link {
                Section { Label(msg, systemImage: "wifi.exclamationmark").foregroundStyle(.red) }
            }
            if let w = model.battery?.warning {
                Section { Label(w, systemImage: "battery.25percent").foregroundStyle(.orange) }
            }
            section("Needs you", .blocked, group([.blocked]))
            section("Done", .done, group([.done]))
            section("Working", .working, group([.working]))
            section("Idle", .idle, group([.idle, .unknown]))
            if !model.terminals.isEmpty {
                Section {
                    ForEach(model.terminals) { t in
                        NavigationLink(value: t) {
                            Label {
                                VStack(alignment: .leading) {
                                    Text(t.displayName)
                                    if let c = t.cwd { Text(c).font(.caption).foregroundStyle(.secondary).lineLimit(1).truncationMode(.head) }
                                }
                            } icon: { Image(systemName: "apple.terminal") }
                        }
                    }
                } header: { Text("Terminals · read-only") }
            }
        }
        .overlay {
            if model.loaded && model.agents.isEmpty && model.terminals.isEmpty {
                ContentUnavailableView("No agents running", systemImage: "terminal",
                                       description: Text("Start an agent in herdr on your computer. It shows up here."))
            } else if !model.loaded {
                if case .offline = model.link {
                    ContentUnavailableView {
                        Label("Can't reach your computer", systemImage: "bolt.horizontal.circle")
                    } description: {
                        Text("Check that the bridge is running and that Tailscale is connected.")
                    } actions: {
                        Button("Try again") { Task { await model.refresh() } }.buttonStyle(.borderedProminent)
                    }
                } else { ProgressView() }
            }
        }
        .navigationTitle("Agents")
        .navigationDestination(for: Agent.self) { AgentDetailView(agent: $0) }
        .navigationDestination(for: Terminal.self) { TerminalDetailView(terminal: $0) }
        .refreshable { await model.refresh(); await loadTemplates() }
        .task { await loadTemplates() }
        .toolbar {
            if !templates.isEmpty {
                ToolbarItem(placement: .primaryAction) {
                    Button { showNew = true } label: { Label("New agent", systemImage: "plus") }
                }
            }
            ToolbarItem(placement: .primaryAction) {
                Button { showSettings = true } label: { Label("Settings", systemImage: "gearshape") }
            }
        }
        .safeAreaInset(edge: .bottom) { ConnectionPill().padding(.bottom, 8) }
        .sensoryFeedback(.warning, trigger: blockedCount) { old, new in new > old }
        .alert("Esc not sent", isPresented: .init(get: { escError != nil }, set: { if !$0 { escError = nil } })) {} message: { Text(escError ?? "") }
        .sheet(isPresented: $showSettings) { NavigationStack { SettingsView() } }
        .sheet(isPresented: $showNew) { NewAgentSheet(templates: templates) }
    }

    @State private var escError: String?

    private func esc(_ pane: String) async {
        do { try await model.escape(pane) } catch { escError = (error as? LocalizedError)?.errorDescription ?? "Couldn't send Esc." }
    }

    /// Hidden unless the Mac opted in and has at least one template.
    private func loadTemplates() async {
        guard let client = model.client, let t = try? await client.dispatchTemplates() else { return }
        templates = t.available ? t.templates : []
    }

    @ViewBuilder private func section(_ title: String, _ status: AgentStatus, _ agents: [Agent]) -> some View {
        if !agents.isEmpty {
            Section {
                ForEach(agents) { a in
                    NavigationLink(value: a) {
                        AgentRow(agent: a, question: model.questions[a.id], unread: model.inbox.unread.contains(a.id), pinned: model.inbox.pinned.contains(a.id))
                    }
                    .swipeActions(edge: .leading) {
                        Button { model.togglePin(a.id) } label: {
                            model.inbox.pinned.contains(a.id) ? Label("Unpin", systemImage: "pin.slash") : Label("Pin", systemImage: "pin")
                        }.tint(.orange)
                        if model.inbox.unread.contains(a.id) {
                            Button { model.markRead(a.id) } label: { Label("Mark read", systemImage: "envelope.open") }.tint(.blue)
                        }
                    }
                    .swipeActions(edge: .trailing) {
                        if model.client?.canWrite == true {
                            Button { Task { await esc(a.id) } } label: { Label("Esc", systemImage: "escape") }.tint(.gray)
                        }
                    }
                }
            } header: {
                HStack {
                    Text(title)
                    Spacer()
                    Text("\(agents.count)").monospacedDigit()
                }
                .accessibilityElement(children: .combine)
            }
        }
    }
}

struct ConnectionPill: View {
    @Environment(AppModel.self) private var model

    private var color: Color {
        switch model.link {
        case .live: .green
        case .connecting: .orange
        case .offline: .red
        case .idle: .secondary
        }
    }
    private var host: String? {
        guard let h = UserDefaults.standard.string(forKey: AppModel.urlKey).flatMap(URL.init(string:))?.host() else { return nil }
        return h.first?.isNumber == true ? h : h.split(separator: ".").first.map(String.init) // keep IPs whole, shorten MagicDNS names
    }

    var body: some View {
        HStack(spacing: 8) {
            Circle().fill(color).frame(width: 8, height: 8)
            Text([model.link.label, host].compactMap { $0 }.joined(separator: " · "))
                .font(.footnote.weight(.medium)).foregroundStyle(.secondary)
        }
        .padding(.horizontal, 14).padding(.vertical, 8)
        .background(.regularMaterial, in: Capsule())
        .accessibilityElement(children: .combine)
    }
}

struct AgentRow: View {
    let agent: Agent
    let question: String?
    var unread = false
    var pinned = false

    private var subtitle: String { (agent.title?.isEmpty == false ? agent.title : agent.folder) ?? agent.paneId }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Circle().fill(unread ? Color.accentColor : .clear).frame(width: 8, height: 8).padding(.top, 8)
                .accessibilityHidden(true)
            StatusGlyph(status: agent.agentStatus)
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline) {
                    Text(agent.displayName).font(.headline)
                    if pinned { Image(systemName: "pin.fill").font(.caption).foregroundStyle(.orange).accessibilityLabel("Pinned") }
                    Spacer(minLength: 8)
                    if agent.agentStatus != .blocked {
                        Text(agent.agentStatus.label).font(.footnote).foregroundStyle(.secondary)
                    }
                }
                Text(subtitle).font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
                if agent.agentStatus == .blocked, let question, !question.isEmpty {
                    // What the agent is asking, so a glance is often enough to decide whether to open it.
                    Text(question)
                        .font(.system(.footnote, design: .monospaced))
                        .lineLimit(3)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(Color.orange.opacity(0.13), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                        .padding(.top, 2)
                }
                if agent.title?.isEmpty == false {
                    Text([agent.folder, agent.paneId].compactMap { $0 }.joined(separator: " · "))
                        .font(.caption).foregroundStyle(.tertiary).lineLimit(1)
                }
            }
        }
        .padding(.vertical, 4)
        .accessibilityElement(children: .combine)
        .accessibilityValue(unread ? "Unread" : "")
    }
}
