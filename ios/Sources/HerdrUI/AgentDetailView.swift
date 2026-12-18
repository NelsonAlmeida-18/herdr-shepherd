import BridgeKit
import SwiftUI

struct AgentDetailView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var screen: Screen?
    @State private var updated = Date()
    @State private var problem: String?
    @State private var busy = false
    @State private var draft = ""
    @State private var confirmInterrupt = false
    @State private var sentCount = 0
    @State private var lines = 200
    @State private var dictation = Dictation()
    @State private var dictated = false

    private var current: Agent { model.agents.first { $0.id == agent.id } ?? agent }
    private var gone: Bool { !model.agents.contains { $0.id == agent.id } && model.loaded }

    var body: some View {
        ScrollView {
            ScreenCard(text: screen?.text ?? "", older: screen?.truncated == true && lines < ScreenCard.maxLines) { lines = ScreenCard.next(lines) }
        }
        .defaultScrollAnchor(.bottom)
        .background(Theme.ground)
        .overlay { if screen == nil && problem == nil { ProgressView() } }
        .safeAreaInset(edge: .top, spacing: 0) { statusStrip }
        .safeAreaInset(edge: .bottom, spacing: 0) { actionBar }
        .navigationTitle(current.displayName)
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task(id: agent.id) {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(current.agentStatus == .working ? 1 : 2))
            }
        }
        .toolbar {
            ToolbarItemGroup(placement: .primaryAction) {
                NavigationLink { ChatView(agent: agent) } label: { Label("Chat history", systemImage: "bubble.left.and.text.bubble.right") }
                NavigationLink { ChangesView(agent: agent) } label: { Label("Changes", systemImage: "plus.forwardslash.minus") }
            }
        }
        .sensoryFeedback(.success, trigger: sentCount)
        .onDisappear { dictation.stop() }
        .onChange(of: dictation.error) { _, e in if let e { problem = e } }
        .confirmationDialog("Interrupt this agent?", isPresented: $confirmInterrupt, titleVisibility: .visible) {
            Button("Send Ctrl-C", role: .destructive) { send(["ctrl+c"]) }
        } message: { Text("This stops what the agent is doing right now.") }
    }

    private var statusStrip: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                StatusPill(status: current.agentStatus)
                Spacer()
                TimelineView(.periodic(from: .now, by: 1)) { ctx in
                    let age = Int(ctx.date.timeIntervalSince(updated))
                    Text(age < 6 ? "Live" : "Updated \(age)s ago")
                        .font(.footnote).foregroundStyle(age < 15 ? Color.secondary : Color.orange)
                        .monospacedDigit()
                }
            }
            if gone { Label("This agent has exited.", systemImage: "xmark.octagon").font(.footnote).foregroundStyle(.red) }
            if let problem { Label(problem, systemImage: "exclamationmark.triangle.fill").font(.footnote).foregroundStyle(.red) }
        }
        .padding(.horizontal).padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.bar)
    }

    @ViewBuilder private var actionBar: some View {
        VStack(spacing: 12) {
            if model.client?.canWrite != true {
                Label("Read-only. Pair the write key in Settings to answer agents.", systemImage: "lock")
                    .font(.footnote).foregroundStyle(.secondary)
            } else {
                if current.agentStatus == .blocked { answerRow }
                // Dictation never sends by itself: one deliberate tap, after you have read what was heard.
                if dictated, !dictation.listening, !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    Button { send(text: draft) } label: {
                        Label("Send: \(draft)", systemImage: "paperplane.fill").lineLimit(1).frame(maxWidth: .infinity, minHeight: 32)
                    }.buttonStyle(.borderedProminent)
                }
                composer
                unlockChip
            }
        }
        .disabled(busy || screen == nil || gone)
        .padding(.horizontal).padding(.vertical, 12)
        .background(.bar)
    }

    /// Only offered while the agent is waiting: a stray key sent to an idle agent would be typed into its prompt.
    /// Uses the agent's own options when the bridge found a menu, so "Yes, and don't ask again" is reachable.
    @ViewBuilder private var answerRow: some View {
        if let p = screen?.prompt {
            VStack(alignment: .leading, spacing: 8) {
                if !p.question.isEmpty { Text(p.question).font(.subheadline.weight(.semibold)).lineLimit(4) }
                ForEach(Array(p.options.enumerated()), id: \.element.id) { i, o in
                    let label = HStack(alignment: .firstTextBaseline) {
                        Text(o.key).font(.body.monospacedDigit().weight(.semibold))
                        Text(o.label).multilineTextAlignment(.leading)
                        Spacer(minLength: 0)
                    }.frame(minHeight: 32)
                    if i == 0 {
                        Button { send([o.key]) } label: { label }.buttonStyle(.borderedProminent)
                    } else {
                        Button { send([o.key]) } label: { label }.buttonStyle(.bordered)
                    }
                }
            }
        } else {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) { answerButtons }
                VStack(spacing: 10) { answerButtons }
            }
        }
    }

    @ViewBuilder private var answerButtons: some View {
        Button { send(["n"]) } label: { Label("No", systemImage: "xmark").frame(maxWidth: .infinity, minHeight: 32) }
            .buttonStyle(.bordered)
            .accessibilityLabel("No, sends n")
        Button { send(["y"]) } label: { Label("Yes", systemImage: "checkmark").frame(maxWidth: .infinity, minHeight: 32) }
            .buttonStyle(.borderedProminent)
            .accessibilityLabel("Yes, sends y")
    }

    private var composer: some View {
        HStack(alignment: .bottom, spacing: 8) {
            keysMenu
            if current.agentStatus == .working {
                Button { confirmInterrupt = true } label: {
                    Label("Stop the agent", systemImage: "stop.circle.fill").labelStyle(.iconOnly).font(.title).foregroundStyle(.red)
                }
                .frame(minWidth: 44, minHeight: 44)
            }
            TextField("Message the agent", text: $draft, axis: .vertical)
                .lineLimit(1...4)
                .padding(.horizontal, 14).padding(.vertical, 10)
                .background(.fill.tertiary, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            if dictation.available {
                Button { dictation.toggle(base: draft) { draft = $0; dictated = true } } label: {
                    Label(dictation.listening ? "Stop dictating" : "Dictate", systemImage: dictation.listening ? "mic.fill" : "mic")
                        .labelStyle(.iconOnly).font(.title2)
                        .foregroundStyle(dictation.listening ? Color.red : Color.accentColor)
                        .symbolEffect(.pulse, isActive: dictation.listening)
                }
                .frame(minWidth: 44, minHeight: 44)
            }
            Button { send(text: draft) } label: {
                if busy { ProgressView() } else { Label("Send", systemImage: "arrow.up.circle.fill").labelStyle(.iconOnly).font(.largeTitle) }
            }
            .frame(minWidth: 44, minHeight: 44)
            .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
    }

    private var keysMenu: some View {
        Menu {
            Button("Return", systemImage: "return") { send(["enter"]) }
            Button("Escape", systemImage: "escape") { send(["esc"]) }
            Divider()
            ForEach(["1", "2", "3"], id: \.self) { k in Button("Choose \(k)", systemImage: "\(k).circle") { send([k]) } }
            Divider()
            Button("Up", systemImage: "arrow.up") { send(["up"]) }
            Button("Down", systemImage: "arrow.down") { send(["down"]) }
            Button("Tab", systemImage: "arrow.right.to.line") { send(["tab"]) }
            Divider()
            Button("Interrupt (Ctrl-C)", systemImage: "stop.circle", role: .destructive) { confirmInterrupt = true }
        } label: {
            Label("More keys", systemImage: "keyboard").labelStyle(.iconOnly).font(.title3)
                .frame(width: 44, height: 44)
        }
    }

    /// Shows the Face ID window the user opened, with a way to close it early.
    private var unlockChip: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let left = Int(AuthWindow.shared.remaining.rounded(.up))
            if left > 0 {
                Button { AuthWindow.shared.lockNow() } label: {
                    Label("Approvals unlocked \(left / 60):\(String(format: "%02d", left % 60)) · Lock", systemImage: "lock.open.fill")
                        .font(.caption.weight(.medium)).monospacedDigit()
                }
                .buttonStyle(.bordered).buttonBorderShape(.capsule).controlSize(.small)
                .id(ctx.date)
            }
        }
    }

    private func load() async {
        guard let client = model.client else { return }
        do {
            let s = try await client.screen(agent.paneId, lines: lines)
            screen = s; updated = Date()
            if problem != nil, !busy { problem = nil }
        } catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }

    private func send(_ keys: [String]? = nil, text: String? = nil) {
        guard let client = model.client, let rev = screen?.revision else { return }
        dictation.stop()
        busy = true; problem = nil
        Task {
            defer { busy = false }
            do {
                if let keys { try await client.sendKeys(keys, pane: agent.paneId, revision: rev) }
                if let text { try await client.prompt(text, pane: agent.paneId, revision: rev); draft = ""; dictated = false }
                sentCount += 1
            } catch let e as BridgeError where e == .staleScreen {
                problem = e.errorDescription
            } catch is CancellationError {
            } catch { problem = (error as? LocalizedError)?.errorDescription ?? "Face ID was cancelled or the request failed." }
            await load()
            await model.refresh()
        }
    }
}
