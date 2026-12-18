package dev.herdrmobile

import dev.herdrmobile.bridge.DiffRef
import dev.herdrmobile.bridge.numberDiffLines
import dev.herdrmobile.bridge.parseDiff
import dev.herdrmobile.bridge.reviewPrompt
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DiffLinesTest {
    private val diff = """
        diff --git a/a.txt b/a.txt
        index 1..2 100644
        --- a/a.txt
        +++ b/a.txt
        @@ -10,4 +20,5 @@ fun x()
         keep
        -gone
        +new1
        +new2
         tail
        @@ -50 +61,2 @@
        -old
        \ No newline at end of file
        +fresh
        +more
        \ No newline at end of file
    """.trimIndent() + "\n"

    @Test fun numbersHunkLines() {
        val lines = parseDiff(diff).single().lines
        val refs = numberDiffLines(lines)
        val got = lines.zip(refs).filter { it.second != null }.map { it.second!! }
        assertEquals(
            listOf(
                DiffRef(20, true, "keep"), DiffRef(11, false, "gone"), DiffRef(21, true, "new1"), DiffRef(22, true, "new2"), DiffRef(23, true, "tail"),
                DiffRef(50, false, "old"), DiffRef(61, true, "fresh"), DiffRef(62, true, "more"),
            ),
            got,
        )
        lines.zip(refs).forEach { (l, r) -> if (l.text.startsWith("@@") || l.text.startsWith("\\") || l.text.startsWith("index")) assertNull(l.text, r) }
    }

    @Test fun promptFormat() {
        assertEquals("Review comment on src/a.kt line 7 (new):\n> val x = 1\nUse a const.", reviewPrompt("src/a.kt", DiffRef(7, true, "val x = 1"), "  Use a const. "))
        assertEquals("Review comment on a line 3 (old):\n> y\nok", reviewPrompt("a", DiffRef(3, false, "y"), "ok"))
    }

    @Test fun promptClipsAndSanitises() {
        val p = reviewPrompt("a", DiffRef(1, true, "x".repeat(300)), "a\u0007b\tc\nd\u0000" + "z".repeat(2000))
        val (head, quote, comment) = p.split("\n", limit = 3)
        assertEquals("Review comment on a line 1 (new):", head)
        assertEquals("> " + "x".repeat(200), quote)
        assertEquals(1000, comment.length)
        assert(comment.startsWith("ab\tc\ndz"))
    }
}
