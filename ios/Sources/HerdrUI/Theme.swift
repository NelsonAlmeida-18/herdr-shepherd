import BridgeKit
import SwiftUI

enum Theme {
    /// The single interactive tint. Status hues stay off it so "tappable" and "state" never blur.
    static let tint = Color.indigo
    #if os(iOS)
    static let ground = Color(.systemGroupedBackground)
    static let card = Color(.secondarySystemGroupedBackground)
    #else
    static let ground = Color.gray.opacity(0.08)
    static let card = Color.white
    #endif
}

extension AgentStatus {
    /// Status is never color-only: each has its own symbol and a text label.
    var symbol: String {
        switch self {
        case .blocked: "hand.raised.fill"
        case .working: "gearshape.2.fill"
        case .done: "checkmark.circle.fill"
        case .idle: "pause.circle.fill"
        case .unknown: "questionmark.circle.fill"
        }
    }
    var label: String {
        switch self {
        case .blocked: "Needs you"
        case .working: "Working"
        case .done: "Done"
        case .idle: "Idle"
        case .unknown: "Unknown"
        }
    }
    var color: Color {
        switch self {
        case .blocked: .orange
        case .working: .teal
        case .done: .green
        case .idle, .unknown: .secondary
        }
    }
}

extension Risk {
    /// Like status, risk always carries a text label and symbol next to its hue.
    var label: String {
        switch level {
        case "low": "Low risk"
        case "high": "High risk"
        default: "Medium risk"
        }
    }
    var symbol: String {
        switch level {
        case "low": "checkmark.shield.fill"
        case "high": "exclamationmark.octagon.fill"
        default: "exclamationmark.triangle.fill"
        }
    }
    var color: Color {
        switch level {
        case "low": .green
        case "high": .red
        default: .orange
        }
    }
    var summary: String { ([label] + (tags ?? [])).joined(separator: " · ") }
}

/// Status glyph on a tinted tile. The text label always sits next to it, so color is reinforcement only.
struct StatusGlyph: View {
    let status: AgentStatus
    @ScaledMetric private var tile: CGFloat = 36
    var body: some View {
        Image(systemName: status.symbol)
            .font(.system(.body, weight: .semibold))
            .foregroundStyle(status.color)
            .symbolEffect(.pulse, isActive: status == .working)
            .frame(width: tile, height: tile)
            .background(status.color.opacity(0.16), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            .accessibilityHidden(true)
    }
}

struct StatusPill: View {
    let status: AgentStatus
    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: status.symbol).foregroundStyle(status.color)
            Text(status.label).foregroundStyle(.primary)
        }
        .font(.subheadline.weight(.medium))
        .padding(.horizontal, 10).padding(.vertical, 5)
        .background(status.color.opacity(0.14), in: Capsule())
        .accessibilityElement(children: .combine)
    }
}

extension String {
    /// The last `n` non-empty lines of a terminal screen, trimmed. Used to show what an agent is asking.
    func tail(_ n: Int) -> String {
        let lines = split(separator: "\n", omittingEmptySubsequences: true)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
        return lines.suffix(n).joined(separator: "\n")
    }
}

/// Terminal text on a card, with a way to pull in earlier scrollback.
struct ScreenCard: View {
    static let maxLines = 2000
    static func next(_ n: Int) -> Int { min(n * 3, maxLines) }

    let text: String
    let older: Bool
    let loadMore: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if older { Button("Load earlier history", systemImage: "arrow.up.to.line", action: loadMore).font(.footnote) }
            Text(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? " " : text.trimmingCharacters(in: .whitespacesAndNewlines))
                .font(.system(.footnote, design: .monospaced))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(14)
        .background(Theme.card, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .padding(12)
    }
}
