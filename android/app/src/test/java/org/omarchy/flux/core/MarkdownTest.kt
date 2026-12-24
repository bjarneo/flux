package org.omarchy.flux.core

import org.junit.Assert.assertEquals
import org.junit.Test

class MarkdownTest {
    @Test
    fun splitsTheBlocks() {
        assertEquals(
            listOf(
                MarkPart.Text("Result", 2),
                MarkPart.Text("Two lines\nof text."),
                MarkPart.Item("•", "One\ngoes on", 0),
                MarkPart.Item("•", "Inner", 1),
                MarkPart.Item("•", "Two", 0),
                MarkPart.Item("1.", "First", 0),
                MarkPart.Item("☑", "Ready", 0),
                MarkPart.Quote("A quote\nof 2 lines"),
                MarkPart.Rule,
                MarkPart.Code("fun a() {\n  b()\n}", "kotlin"),
                MarkPart.Text("End"),
            ),
            markdownParts(
                "## Result\nTwo lines\nof text.\n\n- One\n  goes on\n  - Inner\n- Two\n\n1. First\n- [x] Ready\n\n> A quote\n> of 2 lines\n\n---\n```kotlin\nfun a() {\n  b()\n}\n```\nEnd",
            ),
        )
    }

    @Test
    fun keepsCodeInAListAndAnOpenFence() {
        assertEquals(
            listOf(MarkPart.Item("1.", "Run it:", 0), MarkPart.Code("a\n  b", "sh"), MarkPart.Item("2.", "Then", 0), MarkPart.Code("- not a list", "")),
            markdownParts("1. Run it:\n   ```sh\n   a\n     b\n   ```\n2. Then\n```\n- not a list"),
        )
    }

    @Test
    fun readsATable() {
        val t = markdownParts("Before\n\nName | Count\n--|--:\na | 1\n\nAfter")
        assertEquals(3, t.size)
        assertEquals(listOf(listOf("Name", "Count"), listOf("a", "1")), parseTable((t[1] as MarkPart.Table).text))
    }

    private fun spans(s: String) = markdownSpans(s).joinToString("") {
        val m = (if (it.bold) "b" else "") + (if (it.italic) "i" else "") + (if (it.strike) "s" else "") + (if (it.code) "c" else "") + (it.url?.let { u -> "<$u>" } ?: "")
        if (m.isEmpty()) it.text else "{$m:${it.text}}"
    }

    @Test
    fun readsTheStyles() {
        assertEquals("a {b:bold} {i:it} {c:x*y*z} {s:old}", spans("a **bold** *it* `x*y*z` ~~old~~"))
        assertEquals("{b:see }{bc:a.go}{b: now}", spans("**see `a.go` now**"))
        assertEquals("{<https://a.b/c>:the docs}, {c:main.go:12}", spans("[the docs](https://a.b/c), [main.go:12](/src/main.go:12)"))
        assertEquals("Open {<https://a.b/c?d=1>:https://a.b/c?d=1}.", spans("Open https://a.b/c?d=1."))
    }

    /** Names and formulas have the same marks as Markdown. */
    @Test
    fun keepsPlainText() {
        for (s in listOf("snake_case_name", "2 * 3 * 4", "a ** b", "__init__.py", "*.kt and *.go", "[1] and (2)")) assertEquals(s, spans(s))
        assertEquals("*not italic*", spans("\\*not italic\\*"))
    }
}
