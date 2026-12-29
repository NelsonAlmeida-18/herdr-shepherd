import SwiftUI

/// Always-visible terminal keys. Only keys the bridge allowlists; Ctrl-C asks first.
struct KeyBar: View {
    let send: (String) -> Void
    let interrupt: () -> Void

    private static let keys: [(label: String, key: String, name: String)] = [
        ("Esc", "esc", "Escape"), ("Tab", "tab", "Tab"), ("⇧Tab", "shift+tab", "Shift Tab"),
        ("←", "left", "Left"), ("↓", "down", "Down"), ("↑", "up", "Up"), ("→", "right", "Right"),
        ("⏎", "enter", "Return"), ("1", "1", "Choose 1"), ("2", "2", "Choose 2"), ("3", "3", "Choose 3"),
    ]

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(Self.keys, id: \.key) { k in
                    Button { send(k.key) } label: { Text(k.label).font(.system(.callout, design: .monospaced).weight(.medium)).frame(minWidth: 36, minHeight: 32) }
                        .buttonStyle(.bordered).accessibilityLabel(k.name)
                }
                Button(role: .destructive, action: interrupt) { Text("^C").font(.system(.callout, design: .monospaced).weight(.medium)).frame(minWidth: 36, minHeight: 32) }
                    .buttonStyle(.bordered).accessibilityLabel("Interrupt, Control C")
            }
        }
    }
}
