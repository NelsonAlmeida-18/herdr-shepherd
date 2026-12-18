package dev.herdrmobile.bridge

/** A diff line that can be commented on: its number on the new side (context and added) or the old side (removed), and its text without the +/-/space marker. */
data class DiffRef(val line: Int, val isNew: Boolean, val text: String)

private val HUNK = Regex("""^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@""")

/** One entry per input line; null for headers, `\ No newline` markers and anything not part of a hunk body. */
fun numberDiffLines(lines: List<DiffLine>): List<DiffRef?> {
    var old = 0
    var new = 0
    return lines.map { l ->
        when {
            l.kind == DiffKind.Hunk -> { HUNK.find(l.text)?.destructured?.let { (a, b) -> old = a.toInt(); new = b.toInt() }; null }
            l.text.startsWith("\\") || l.text.isEmpty() -> null
            l.kind == DiffKind.Add -> DiffRef(new++, true, l.text.drop(1))
            l.kind == DiffKind.Del -> DiffRef(old++, false, l.text.drop(1))
            l.kind == DiffKind.Context -> { old++; DiffRef(new++, true, l.text.drop(1)) }
            else -> null
        }
    }
}

const val MAX_COMMENT = 1000
const val MAX_QUOTE = 200

/** The bridge rejects control characters other than newline and tab. */
private fun clean(s: String, max: Int) = s.filter { it == '\n' || it == '\t' || !it.isISOControl() }.take(max).trimEnd { it.isHighSurrogate() }

fun reviewPrompt(path: String, ref: DiffRef, comment: String): String {
    val quote = clean(ref.text, MAX_QUOTE).replace('\n', ' ')
    return "Review comment on ${clean(path, 400)} line ${ref.line} (${if (ref.isNew) "new" else "old"}):\n> $quote\n${clean(comment.trim(), MAX_COMMENT)}"
}
