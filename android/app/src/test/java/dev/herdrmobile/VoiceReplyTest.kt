package dev.herdrmobile

import dev.herdrmobile.bridge.PromptOption
import dev.herdrmobile.bridge.matchSpokenOption
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class VoiceReplyTest {
    private val opts = listOf(
        PromptOption("1", "Yes"),
        PromptOption("2", "Yes, and don't ask again for this command"),
        PromptOption("3", "No, and tell the agent what to do differently"),
    )

    private fun key(s: String, o: List<PromptOption> = opts) = matchSpokenOption(s, o)?.key

    @Test fun affirmativePicksFirstPlainYes() {
        assertEquals("1", key("Yes!"))
        assertEquals("1", key("okay, go ahead"))
        assertEquals("1", key("Sure."))
    }

    @Test fun affirmativeSkipsStickyOptions() {
        assertNull(key("yes", listOf(PromptOption("1", "Yes, allow all edits during this session"), PromptOption("2", "No"))))
        assertNull(key("approve", listOf(PromptOption("1", "Yes, always"), PromptOption("2", "No"))))
    }

    @Test fun negativePicksLastNo() {
        assertEquals("3", key("No"))
        assertEquals("3", key("Nope, cancel that"))
        assertEquals("3", key("don't"))
    }

    @Test fun ordinalsAndNumbers() {
        assertEquals("2", key("option two"))
        assertEquals("3", key("Number 3"))
        assertEquals("1", key("the first one"))
        assertNull(key("seven"))
    }

    @Test fun ambiguousOrUnmatchedIsNull() {
        assertNull(key("yes no"))
        assertNull(key("yes, option two"))
        assertNull(key(""))
        assertNull(key("  ...  "))
        assertNull(key("banana"))
        assertNull(key("yesterday"))
    }
}
