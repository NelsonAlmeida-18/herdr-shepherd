import Foundation

private let affirmative: Set<String> = ["yes", "yeah", "yep", "approve", "allow", "proceed", "ok", "okay", "accept", "sure", "go ahead", "do it"]
private let negative: Set<String> = ["no", "nope", "deny", "reject", "decline", "cancel", "stop", "don't"]
private let ordinals: [String: String] = [
    "one": "1", "first": "1", "two": "2", "second": "2", "three": "3", "third": "3",
    "four": "4", "fourth": "4", "five": "5", "fifth": "5", "six": "6", "sixth": "6",
    "seven": "7", "seventh": "7", "eight": "8", "eighth": "8", "nine": "9", "ninth": "9",
]
private let persistent = ["don't ask again", "always", "all edits", "during this session", "auto-accept"]

/// Maps a spoken reply to one of the agent's options. Returns nil unless exactly one reading fits.
public func matchSpokenOption(_ transcript: String, options: [PromptOption]) -> PromptOption? {
    let kept = CharacterSet.alphanumerics.union(.whitespaces).union(CharacterSet(charactersIn: "'"))
    let text = transcript.lowercased().replacingOccurrences(of: "\u{2019}", with: "'")
        .unicodeScalars.map { kept.contains($0) ? Character($0) : " " }
    let words = String(text).split(separator: " ").map(String.init)
    guard !words.isEmpty else { return nil }
    let padded = " " + words.joined(separator: " ") + " "

    let yes = affirmative.contains { padded.contains(" \($0) ") }
    let no = !negative.isDisjoint(with: words)
    let keys = Set(words.compactMap { w in ordinals[w] ?? (w.count == 1 && "123456789".contains(w) ? w : nil) })
    guard [yes, no, !keys.isEmpty].filter({ $0 }).count == 1, keys.count <= 1 else { return nil }

    if yes {
        return options.first { o in
            let l = o.label.lowercased()
            return l.hasPrefix("yes") && !persistent.contains { l.contains($0) }
        }
    }
    if no { return options.last { $0.label.lowercased().hasPrefix("no") } }
    return options.first { $0.key == keys.first }
}
