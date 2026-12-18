package dev.herdrmobile.bridge

private val YES = listOf("yes", "yeah", "yep", "approve", "allow", "proceed", "ok", "okay", "accept", "go ahead", "do it", "sure")
private val NO = listOf("no", "nope", "deny", "reject", "decline", "cancel", "stop", "don't")
private val NUMBERS = listOf(
    listOf("one", "1", "first"), listOf("two", "2", "second"), listOf("three", "3", "third"), listOf("four", "4", "fourth"), listOf("five", "5", "fifth"),
    listOf("six", "6", "sixth"), listOf("seven", "7", "seventh"), listOf("eight", "8", "eighth"), listOf("nine", "9", "ninth"),
)
private val STICKY = listOf("don't ask again", "always", "all edits", "during this session", "auto-accept")

val PromptOption.isYes get() = label.startsWith("yes", ignoreCase = true)

/** Maps a spoken reply to one of the agent's options; null when it is empty, unmatched or ambiguous. */
fun matchSpokenOption(transcript: String, options: List<PromptOption>): PromptOption? {
    val said = " " + transcript.lowercase().replace('’', '\'').replace(Regex("[^\\p{L}\\p{N}' ]"), " ").trim().replace(Regex("\\s+"), " ") + " "
    fun hears(words: List<String>) = words.any { " $it " in said }
    val yes = hears(YES)
    val no = hears(NO)
    val numbers = NUMBERS.indices.filter { hears(NUMBERS[it]) }
    if (listOf(yes, no, numbers.isNotEmpty()).count { it } != 1) return null
    return when {
        yes -> options.firstOrNull { o -> o.isYes && STICKY.none { it in o.label.lowercase() } }
        no -> options.lastOrNull { it.label.startsWith("no", ignoreCase = true) }
        numbers.size == 1 -> options.firstOrNull { it.key == (numbers[0] + 1).toString() }
        else -> null
    }
}
