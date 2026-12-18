import Foundation

/// A diff line's position: its number in the new file, or in the old file for removed lines.
public struct DiffLineRef: Hashable, Sendable {
    public let number: Int
    public let isNew: Bool
}

/// One entry per line of a file section; nil for headers, meta and `\ No newline` markers.
public func diffLineRefs(_ lines: [DiffLine]) -> [DiffLineRef?] {
    var old = 0, new = 0
    return lines.map { l in
        switch l.kind {
        case .hunk:
            let parts = l.text.split(separator: " ")
            if parts.count >= 3, let o = hunkStart(parts[1], "-"), let n = hunkStart(parts[2], "+") { old = o; new = n }
            return nil
        case .add:
            defer { new += 1 }
            return DiffLineRef(number: new, isNew: true)
        case .del:
            defer { old += 1 }
            return DiffLineRef(number: old, isNew: false)
        case .context:
            if l.text.hasPrefix("\\") { return nil }
            defer { old += 1; new += 1 }
            return DiffLineRef(number: new, isNew: true)
        case .meta: return nil
        }
    }
}

private func hunkStart(_ range: Substring, _ sign: Character) -> Int? {
    guard range.first == sign else { return nil }
    return Int(range.dropFirst().split(separator: ",")[0])
}

/// The prompt for a review comment on one diff line. Nil when the comment is blank.
/// Output is clipped and stripped to what the bridge's prompt validation accepts.
public func reviewCommentPrompt(path: String, ref: DiffLineRef, line: DiffLine, comment: String) -> String? {
    func clean(_ s: String, keepNewlines: Bool, max: Int) -> String {
        var kept = String.UnicodeScalarView()
        kept.append(contentsOf: s.unicodeScalars.filter { u in
            if u == "\t" || (keepNewlines && u == "\n") { return true }
            let c = u.properties.generalCategory
            return c != .control && (c != .format || u == "\u{200D}")
        })
        return String(String(kept).prefix(max))
    }
    let note = clean(comment, keepNewlines: true, max: 1000).trimmingCharacters(in: .whitespacesAndNewlines)
    guard !note.isEmpty else { return nil }
    let quoted = clean(String(line.text.dropFirst()), keepNewlines: false, max: 200)
    return "Review comment on \(clean(path, keepNewlines: false, max: 300)) line \(ref.number) (\(ref.isNew ? "new" : "old")):\n> \(quoted)\n\(note)"
}
