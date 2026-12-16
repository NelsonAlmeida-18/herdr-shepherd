import BridgeKit
import SwiftUI

/// The agent's saved conversation, read-only. Tool calls are folded into one line each.
struct ChatView: View {
    @Environment(AppModel.self) private var model
    let agent: Agent

    @State private var chat: Transcript?
    @State private var problem: String?
    @State private var limit = 60

    private enum Chunk: Identifiable {
        case say(ChatMessage)
        case tools([ChatMessage])
        var id: Int {
            switch self {
            case .say(let m): m.i
            case .tools(let ms): ms[0].i
            }
        }
    }

    private var chunks: [Chunk] {
        var out: [Chunk] = []
        for m in chat?.messages ?? [] {
            if m.role == "tool", case .tools(let t)? = out.last { out[out.count - 1] = .tools(t + [m]) }
            else { out.append(m.role == "tool" ? .tools([m]) : .say(m)) }
        }
        return out
    }

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 12) {
                if chat?.hasMore == true {
                    Button("Load earlier messages", systemImage: "arrow.up.to.line") { limit = min(limit + 60, 500) }
                        .font(.footnote).frame(maxWidth: .infinity)
                }
                ForEach(chunks) { c in
                    switch c {
                    case .say(let m): bubble(m)
                    case .tools(let ms): tools(ms)
                    }
                }
            }
            .padding(12)
        }
        .defaultScrollAnchor(.bottom)
        .background(Theme.ground)
        .overlay {
            if let problem, chat == nil { ContentUnavailableView(problem, systemImage: "bubble.left.and.exclamationmark.bubble.right") }
            else if chat == nil { ProgressView() }
            else if chat?.messages.isEmpty == true { ContentUnavailableView("No messages yet", systemImage: "bubble.left") }
        }
        .navigationTitle("Chat")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .task(id: limit) {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(2))
            }
        }
    }

    @ViewBuilder private func bubble(_ m: ChatMessage) -> some View {
        let mine = m.role == "user"
        HStack(spacing: 0) {
            if mine { Spacer(minLength: 40) }
            text(m.text)
                .padding(.horizontal, 14).padding(.vertical, 10)
                .background(mine ? Theme.tint.opacity(0.16) : Theme.card, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                .textSelection(.enabled)
            if !mine { Spacer(minLength: 40) }
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(mine ? "You said" : "Agent said")
    }

    private func tools(_ ms: [ChatMessage]) -> some View {
        DisclosureGroup {
            ForEach(ms) { m in
                Text(m.text).font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                    .lineLimit(2).frame(maxWidth: .infinity, alignment: .leading).padding(.top, 4)
            }
        } label: {
            Label(ms.count == 1 ? ms[0].text : "\(ms.count) tool calls", systemImage: "wrench.and.screwdriver")
                .font(.footnote).foregroundStyle(.secondary).lineLimit(1)
        }
        .padding(.horizontal, 4)
    }

    // ponytail: inline markdown only (bold, italic, code, links); lists and headings stay as plain lines.
    private func text(_ t: String) -> Text {
        let a = try? AttributedString(markdown: t, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))
        return Text(a ?? AttributedString(t))
    }

    private func load() async {
        guard let client = model.client else { return }
        do { chat = try await client.transcript(agent.paneId, limit: limit); problem = nil }
        catch { problem = (error as? LocalizedError)?.errorDescription ?? error.localizedDescription }
    }
}
