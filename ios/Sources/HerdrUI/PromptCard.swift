import BridgeKit
import SwiftUI

struct RiskBadge: View {
    let risk: Risk
    var body: some View {
        Label(risk.summary, systemImage: risk.symbol)
            .font(.footnote.weight(.semibold))
            .foregroundStyle(risk.color)
            .padding(.horizontal, 10).padding(.vertical, 5)
            .background(risk.color.opacity(0.14), in: Capsule())
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(risk.summary)
    }
}

/// The agent's own permission or plan menu. High-risk approvals and spoken replies both need a deliberate second tap.
struct PromptCard: View {
    let prompt: Prompt
    let dictation: Dictation
    let send: ([String]) -> Void

    @State private var confirming: PromptOption?
    @State private var heard: String?
    @State private var armed = false
    @State private var finished = false

    private var signature: String { prompt.question + prompt.options.map { $0.key + $0.label }.joined() }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let risk = prompt.risk { RiskBadge(risk: risk) }
            content
            ForEach(Array(prompt.options.enumerated()), id: \.element.id) { i, o in
                let label = HStack(alignment: .firstTextBaseline) {
                    Text(o.key).font(.body.monospacedDigit().weight(.semibold))
                    Text(o.label).multilineTextAlignment(.leading)
                    Spacer(minLength: 0)
                }.frame(minHeight: 32)
                if i == 0 {
                    Button { choose(o) } label: { label }.buttonStyle(.borderedProminent)
                } else {
                    Button { choose(o) } label: { label }.buttonStyle(.bordered)
                }
            }
            if dictation.available { voiceReply }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onChange(of: signature) { heard = nil; armed = false; finished = false }
        .onChange(of: dictation.listening) { _, on in
            if !on, armed { armed = false; finished = true }
        }
        .confirmationDialog("Approve high-risk action?", isPresented: Binding(get: { confirming != nil }, set: { if !$0 { confirming = nil } }),
                            titleVisibility: .visible, presenting: confirming) { o in
            Button("Approve: \(o.label)", role: .destructive) { send([o.key]) }
        } message: { _ in
            Text([prompt.command ?? prompt.question, prompt.risk?.tags?.joined(separator: " · ")].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "\n"))
        }
    }

    @ViewBuilder private var content: some View {
        switch prompt.kind {
        case "plan":
            Text("Plan ready for review").font(.subheadline.weight(.semibold))
            if let plan = prompt.context, !plan.isEmpty {
                ScrollView {
                    Text(plan).font(.footnote).frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 180)
            }
        case "command":
            if !prompt.question.isEmpty { Text(prompt.question).font(.subheadline.weight(.semibold)).lineLimit(4) }
            if let c = prompt.command, !c.isEmpty {
                Text(c).font(.system(.footnote, design: .monospaced)).lineLimit(8).textSelection(.enabled)
                    .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                    .background(.fill.tertiary, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
        default:
            if !prompt.question.isEmpty { Text(prompt.question).font(.subheadline.weight(.semibold)).lineLimit(4) }
        }
    }

    @ViewBuilder private var voiceReply: some View {
        HStack {
            Button {
                heard = nil; finished = false; armed = true
                dictation.toggle(base: "") { heard = $0 }
            } label: {
                Label(dictation.listening ? "Stop listening" : "Answer by voice", systemImage: dictation.listening ? "mic.fill" : "mic")
                    .labelStyle(.iconOnly).font(.title2)
                    .foregroundStyle(dictation.listening ? Color.red : Color.accentColor)
                    .symbolEffect(.pulse, isActive: dictation.listening)
            }
            .frame(minWidth: 44, minHeight: 44)
            Text(dictation.listening ? "Listening…" : "Say yes, no, or an option number").font(.footnote).foregroundStyle(.secondary)
        }
        if finished, !dictation.listening {
            if let o = matchSpokenOption(heard ?? "", options: prompt.options) {
                Button { choose(o) } label: {
                    Label("Send: \(o.label)", systemImage: "paperplane.fill").lineLimit(1).frame(maxWidth: .infinity, minHeight: 32)
                }.buttonStyle(.borderedProminent)
            } else {
                Text("Didn't match an option").font(.footnote).foregroundStyle(.secondary)
            }
        }
    }

    private func choose(_ o: PromptOption) {
        if prompt.risk?.level == "high", o.label.lowercased().hasPrefix("yes") { confirming = o } else { send([o.key]) }
    }
}
