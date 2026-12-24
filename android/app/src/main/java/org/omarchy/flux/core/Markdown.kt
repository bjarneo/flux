package org.omarchy.flux.core

/*
 * The Markdown of a message in a session log. An agent writes a small part
 * of Markdown: headings, lists, quotes, code, tables, and links. Text that
 * this parser does not know stays as it is, so no text gets lost. The file
 * has no Android imports, so the JVM tests can load it.
 */

/** One block of a Markdown message. */
sealed interface MarkPart {
    /** A paragraph, or a heading with a [level] of 1 to 6. */
    data class Text(val text: String, val level: Int = 0) : MarkPart

    /** An item of a list. [marker] is "•", a number with a point, or "☐" and "☑" for a task. [depth] starts at 0. */
    data class Item(val marker: String, val text: String, val depth: Int) : MarkPart

    data class Quote(val text: String) : MarkPart

    data class Code(val text: String, val language: String) : MarkPart

    /** The source of a table, see [parseTable]. */
    data class Table(val text: String) : MarkPart

    data object Rule : MarkPart
}

private val mdFence = Regex("""^(\s*)(`{3,}|~{3,})\s*([\w.+#-]*)[^`]*$""")
private val mdHeading = Regex("""^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$""")
private val mdRule = Regex("""^\s{0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$""")
private val mdItem = Regex("""^(\s*)([-*+]|\d{1,3}[.)])\s+(\S.*)$""")
private val mdTask = Regex("""^\[([ xX])]\s+(.*)$""")
private val mdQuote = Regex("""^\s{0,3}>\s?(.*)$""")
private val mdTableRule = Regex("""^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)+\|?\s*$""")

/** The deepest indent of a list. A phone has no space for more. */
private const val LIST_DEPTH = 3

/** Splits a Markdown message into its blocks. An open fence at the end is code, because the agent still writes it. */
fun markdownParts(text: String): List<MarkPart> {
    val lines = text.replace("\r", "").split('\n')
    val out = ArrayList<MarkPart>()
    val para = ArrayList<String>()
    // The indents of the open list, from the outer to the inner list.
    val indents = ArrayList<Int>()
    fun flush() {
        val t = para.joinToString("\n") { it.trim() }.trim()
        para.clear()
        if (t.isEmpty()) return
        out += MarkPart.Text(t)
    }
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val fence = mdFence.matchEntire(line)
        val heading = mdHeading.matchEntire(line)
        val item = mdItem.matchEntire(line)
        val quote = mdQuote.matchEntire(line)
        when {
            fence != null -> {
                flush()
                val pad = fence.groupValues[1].length
                val mark = fence.groupValues[2]
                val code = ArrayList<String>()
                i++
                while (i < lines.size && !lines[i].trim().let { t -> t.startsWith(mark) && t.all { it == mark[0] } }) {
                    code += lines[i].let { l -> l.drop(minOf(pad, l.length - l.trimStart().length)) }
                    i++
                }
                if (code.any { it.isNotBlank() }) out += MarkPart.Code(code.joinToString("\n").trimEnd('\n'), fence.groupValues[3])
            }
            heading != null -> {
                flush()
                indents.clear()
                if (heading.groupValues[2].isNotEmpty()) out += MarkPart.Text(heading.groupValues[2], heading.groupValues[1].length)
            }
            mdRule.matches(line) && para.isEmpty() -> {
                indents.clear()
                out += MarkPart.Rule
            }
            line.contains('|') && i + 1 < lines.size && mdTableRule.matches(lines[i + 1]) -> {
                flush()
                val from = i
                i += 2
                while (i < lines.size && lines[i].isNotBlank() && lines[i].contains('|')) i++
                out += MarkPart.Table(lines.subList(from, i).joinToString("\n") { row(it) })
                continue
            }
            quote != null -> {
                flush()
                val body = ArrayList<String>()
                while (i < lines.size) {
                    body += (mdQuote.matchEntire(lines[i]) ?: break).groupValues[1]
                    i++
                }
                body.joinToString("\n").trim().takeIf { it.isNotEmpty() }?.let { out += MarkPart.Quote(it) }
                continue
            }
            item != null -> {
                flush()
                val indent = item.groupValues[1].replace("\t", "    ").length
                while (indents.isNotEmpty() && indents.last() > indent) indents.removeAt(indents.lastIndex)
                if (indents.isEmpty() || indents.last() < indent) indents += indent
                val task = mdTask.matchEntire(item.groupValues[3])
                val mark = item.groupValues[2]
                val shown = when {
                    task != null -> if (task.groupValues[1] == " ") "☐" else "☑"
                    mark[0].isDigit() -> mark.dropLast(1) + "."
                    else -> "•"
                }
                out += MarkPart.Item(shown, task?.groupValues?.get(2) ?: item.groupValues[3], minOf(indents.size - 1, LIST_DEPTH))
            }
            line.isBlank() -> flush()
            else -> {
                val last = out.lastOrNull()
                val before = lines.getOrNull(i - 1)
                // An indented line, or a line directly under an item, goes on with the text of the item.
                if (last is MarkPart.Item && para.isEmpty() && indents.isNotEmpty() && (line.startsWith("  ") || before?.isNotBlank() == true)) {
                    out[out.lastIndex] = last.copy(text = last.text + (if (before.isNullOrBlank()) "\n\n" else "\n") + line.trim())
                } else {
                    if (!line.startsWith("  ")) indents.clear()
                    para += line
                }
            }
        }
        i++
    }
    flush()
    return out
}

/** A row of a table with its outer bars, as [parseTable] reads it. A short rule gets 3 dashes. */
private fun row(line: String): String {
    var t = line.trim()
    if (!t.startsWith("|")) t = "|$t"
    if (!t.endsWith("|")) t = "$t|"
    return if (mdTableRule.matches(line)) t.replace(Regex("-+"), "---") else t
}

/** A run of text of a Markdown line with one style. [url] is the web address of a link, or null. */
data class MarkSpan(
    val text: String,
    val bold: Boolean = false,
    val italic: Boolean = false,
    val strike: Boolean = false,
    val code: Boolean = false,
    val url: String? = null,
)

private val mdInline = Regex(
    """(`+)(.+?)\1(?!`)""" +
        """|\*\*(?=\S)(.+?)(?<=\S)\*\*(?!\*)""" +
        """|(?<!\w)__(?=\S)(.+?)(?<=\S)__(?!\w|\.\w)""" +
        """|~~(?=\S)(.+?)(?<=\S)~~""" +
        """|(?<![*\w])\*(?=[^\s*])([^*\n]+?)(?<=\S)\*(?![*\w])""" +
        """|(?<![\w/])_(?=[^\s_])([^_\n]+?)(?<=\S)_(?![\w/])""" +
        """|!?\[([^\]\n]+)]\(<?([^\s)>]+)>?(?:\s+"[^"]*")?\)""" +
        """|(https?://[^\s<>()\[\]`"']+(?:\([^\s<>()]*\)[^\s<>()\[\]`"']*)*)""",
    RegexOption.DOT_MATCHES_ALL,
)

private val mdEscape = Regex("""\\([\\`*_{}\[\]()#+\-.!~|>])""")

/** Splits [text] into its styles. Only a web address makes a link. A link to a file on the computer shows as code. */
fun markdownSpans(text: String, base: MarkSpan = MarkSpan("")): List<MarkSpan> {
    val out = ArrayList<MarkSpan>()
    fun plain(s: String) {
        if (s.isNotEmpty()) out += base.copy(text = mdEscape.replace(s, "$1"))
    }
    var at = 0
    for (m in mdInline.findAll(text)) {
        // A mark after a backslash is text.
        if (m.range.first > at && text[m.range.first - 1] == '\\') continue
        if (m.range.first < at) continue
        plain(text.substring(at, m.range.first))
        at = m.range.last + 1
        val g = m.groups
        when {
            g[2] != null -> out += base.copy(text = g[2]!!.value.let { if (it.isNotBlank()) it.trim() else it }, code = true)
            g[3] != null -> out += markdownSpans(g[3]!!.value, base.copy(bold = true))
            g[4] != null -> out += markdownSpans(g[4]!!.value, base.copy(bold = true))
            g[5] != null -> out += markdownSpans(g[5]!!.value, base.copy(strike = true))
            g[6] != null -> out += markdownSpans(g[6]!!.value, base.copy(italic = true))
            g[7] != null -> out += markdownSpans(g[7]!!.value, base.copy(italic = true))
            g[8] != null -> {
                val url = g[9]!!.value
                out += if (url.startsWith("https://") || url.startsWith("http://")) markdownSpans(g[8]!!.value, base.copy(url = url))
                else listOf(base.copy(text = g[8]!!.value.trim('`'), code = true))
            }
            g[10] != null -> {
                // The point at the end of a sentence is not a part of the address.
                val url = g[10]!!.value.trimEnd('.', ',', ';', ':', '!', '?', '*', '_')
                at = m.range.first + url.length
                out += base.copy(text = url, url = url)
            }
        }
    }
    plain(text.substring(at))
    return out
}
