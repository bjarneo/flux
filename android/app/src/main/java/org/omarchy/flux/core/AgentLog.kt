package org.omarchy.flux.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import org.omarchy.flux.protocol.Packet
import org.omarchy.flux.protocol.Types
import org.omarchy.flux.protocol.bodyOf
import org.omarchy.flux.protocol.bool
import org.omarchy.flux.protocol.long
import org.omarchy.flux.protocol.str

/*
 * The thread of an agent from its session log. fluxd reads the log of
 * Claude Code, OpenCode, and agy, and sends its end as items. The log has
 * the whole text of each message, and the screen of the agent does not. For
 * an agent without a log, the thread comes from the screen, see AgentThread.kt.
 */

/** The number of items that the phone asks for first. */
const val LOG_ITEMS = 120

/** The most items that fluxd sends. */
const val LOG_MAX_ITEMS = 600

/** The state of a tool call in a session log. */
enum class ToolState { Running, Done, Failed }

/**
 * The session log of the agent in [pane]. [blocks] is null until the first
 * answer. [rev] names the version of the log that the phone has, and the
 * phone sends it with the next request. [more] is true when the session has
 * older items. [limit] is the number of items that the phone asks for.
 * [failed] is true when the computer cannot read the log.
 */
data class AgentLog(
    val pane: String,
    val blocks: List<ThreadBlock>? = null,
    val rev: String = "",
    val more: Boolean = false,
    val limit: Int = LOG_ITEMS,
    val request: Long = 0,
    val loading: Boolean = true,
    val failed: Boolean = false,
) {
    /** True when the user can ask for older items. */
    val earlier: Boolean get() = more && limit < LOG_MAX_ITEMS
}

/**
 * The answer to a thread request. [same] is true when the log did not
 * change since the rev of the request. [none] is true when the agent has no
 * log that the computer can read.
 */
data class LogAnswer(
    val pane: String,
    val request: Long,
    val rev: String,
    val blocks: List<ThreadBlock>,
    val more: Boolean,
    val same: Boolean,
    val error: String?,
    val none: Boolean,
) {
    /** [log] after this answer, or null when the answer belongs to an older request. */
    fun apply(log: AgentLog): AgentLog? = when {
        log.pane != pane || log.request != request -> null
        none -> log.copy(loading = false, failed = true, blocks = null, rev = "")
        // A computer that is busy answers the next request. The thread stays until then.
        error != null -> log.copy(loading = false, failed = log.blocks == null)
        same -> log.copy(loading = false, failed = false)
        else -> log.copy(loading = false, failed = false, blocks = blocks, rev = rev, more = more)
    }
}

/** The body of a request for the session log of [log]. */
fun agentLogBody(log: AgentLog): JsonObject =
    bodyOf("kind" to "thread", "pane" to log.pane, "rev" to log.rev, "limit" to log.limit, "request" to log.request)

/**
 * Parses the session log in [p] before the core lock, and only for a paired
 * device. It returns null for another packet.
 */
internal fun agentLogOf(paired: Boolean, p: Packet): LogAnswer? =
    if (paired && p.type == Types.FLUX_HERDR) parseAgentLog(p.body) else null

/** Parses the body of a thread packet. It returns null for another body. */
fun parseAgentLog(body: JsonObject): LogAnswer? {
    if (body.str("kind") != "thread") return null
    val pane = body.str("pane")?.takeIf { it.isNotEmpty() } ?: return null
    return LogAnswer(
        pane = pane,
        request = body.long("request") ?: 0,
        rev = body.str("rev").orEmpty(),
        blocks = logBlocks((body["items"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonObject)?.let(::parseLogItem) }),
        more = body.bool("more") ?: false,
        same = body.bool("same") ?: false,
        error = body.str("error")?.takeIf { it.isNotEmpty() },
        none = body.str("code") == "none",
    )
}

/** One item of a session log, as fluxd sends it. The fields are in docs/herdr.md. */
data class LogItem(
    val kind: String,
    val id: String = "",
    val text: String = "",
    val files: List<String> = emptyList(),
    val name: String = "",
    val input: String = "",
    val note: String = "",
    val result: String = "",
    val state: ToolState = ToolState.Done,
    val path: String = "",
    val added: Int = 0,
    val removed: Int = 0,
)

private fun parseLogItem(o: JsonObject): LogItem = LogItem(
    kind = o.str("kind").orEmpty(),
    id = o.str("id").orEmpty(),
    text = o.str("text").orEmpty(),
    files = (o["files"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull },
    name = o.str("name").orEmpty().ifEmpty { "Tool" },
    input = o.str("input").orEmpty(),
    note = o.str("note").orEmpty(),
    result = o.str("result").orEmpty(),
    state = when (o.str("state")) {
        "running" -> ToolState.Running
        "failed" -> ToolState.Failed
        else -> ToolState.Done
    },
    path = o.str("path").orEmpty(),
    added = o.long("added")?.toInt() ?: 0,
    removed = o.long("removed")?.toInt() ?: 0,
)

/**
 * The blocks of the items. The tool calls between 2 messages make 1 run. A
 * run with 2 or more finished calls shows as 1 [ThreadBlock.Steps], and its
 * file edits show as 1 [ThreadBlock.Changes]. Each call that runs has its
 * own block. Only the last plan shows, because each plan replaces the one
 * before it.
 */
fun logBlocks(items: List<LogItem>): List<ThreadBlock> {
    val out = ArrayList<ThreadBlock>()
    val run = ArrayList<LogItem>()
    val plan = items.indexOfLast { it.isPlan }
    fun flush() {
        if (run.isEmpty()) return
        val (edits, rest) = run.partition { it.path.isNotEmpty() && it.state == ToolState.Done }
        val (open, done) = rest.partition { it.state == ToolState.Running }
        if (done.size == 1) out += done[0].tool() else if (done.isNotEmpty()) out += ThreadBlock.Steps(done.map { it.tool() })
        if (edits.isNotEmpty()) {
            val files = LinkedHashMap<String, FileChange>()
            for (e in edits) {
                files[e.path] = files[e.path]?.let { it.copy(added = it.added + e.added, removed = it.removed + e.removed) }
                    ?: FileChange(e.path, e.added, e.removed)
            }
            out += ThreadBlock.Changes(files.values.toList(), edits[0].id)
        }
        open.forEach { out += it.tool() }
        run.clear()
    }
    items.forEachIndexed { i, it ->
        if (it.kind == "tool" && !it.isPlan) {
            run += it
            return@forEachIndexed
        }
        // An older plan shows nothing, so it does not end the run.
        if (it.isPlan && i != plan) return@forEachIndexed
        flush()
        when {
            it.isPlan -> out += ThreadBlock.Plan(planSteps(it.input))
            it.kind == "prompt" -> out += ThreadBlock.Prompt(it.text, it.files)
            it.kind == "text" -> out += ThreadBlock.Message(it.text, markdown = true)
            it.kind == "note" -> out += ThreadBlock.Note(it.text, it.state == ToolState.Failed)
        }
    }
    flush()
    return out
}

private val LogItem.isPlan: Boolean get() = kind == "tool" && name == "Plan" && input.isNotEmpty()

private fun LogItem.tool() = ThreadBlock.Tool(
    name, input, if (result.isEmpty()) emptyList() else result.split('\n'), failed = state == ToolState.Failed, id = id, note = note, state = state,
)

/** The steps of a plan. fluxd puts 1 step on each line, with a mark for its state. */
private fun planSteps(text: String): List<PlanStep> = text.lines().filter { it.length > 2 }.map {
    PlanStep(it.drop(2), when (it[0]) {
        '✓' -> ToolState.Done
        '●' -> ToolState.Running
        else -> null
    })
}

/** What the agent does now: the current step of its plan, or the last call that runs. It is empty when the log does not tell it. */
fun logStep(blocks: List<ThreadBlock>): String {
    // A prompt after the plan or the call starts a new turn.
    val turn = blocks.drop(blocks.indexOfLast { it is ThreadBlock.Prompt } + 1)
    val call = turn.lastOrNull { it is ThreadBlock.Tool && it.state == ToolState.Running } as ThreadBlock.Tool?
    val step = (turn.lastOrNull { it is ThreadBlock.Plan } as ThreadBlock.Plan?)?.steps?.firstOrNull { it.state == ToolState.Running }?.text
    return step ?: call?.let { it.note.ifEmpty { "${it.name} ${it.args.lineSequence().first()}".trim() } }.orEmpty()
}

/** The most parts of [stepsText]. */
private const val STEPS_PARTS = 3

/** What the finished [tools] did, for example "Ran 3 commands, read 2 files". */
fun stepsText(tools: List<ThreadBlock.Tool>): String {
    fun n(count: Int, one: String, many: String = one + "s") = if (count == 1) "1 $one" else "$count $many"
    val parts = tools.groupBy {
        when (it.name) {
            "Find", "List" -> "Search"
            "Write" -> "Edit"
            "Output" -> "Shell"
            "Bash", "Read", "Search", "Edit", "Fetch", "Web search", "Agent", "Skill", "Shell" -> it.name
            else -> ""
        }
    }.entries.sortedBy { it.key.isEmpty() }.map { (name, list) ->
        val c = list.size
        when (name) {
            "Bash", "Shell" -> "ran ${n(c, "command")}"
            // The agent often reads a file in parts.
            "Read" -> "read ${n(list.distinctBy { it.args }.size, "file")}"
            "Search" -> "ran ${n(c, "search", "searches")}"
            "Edit" -> "tried ${n(c, "edit")}"
            "Fetch" -> "read ${n(c, "page")}"
            "Web search" -> "searched the web"
            "Agent" -> "used ${n(c, "agent")}"
            "Skill" -> "used ${n(c, "skill")}"
            else -> "used ${n(c, "tool")}"
        }
    }
    val shown = if (parts.size > STEPS_PARTS) parts.take(STEPS_PARTS - 1) + "${parts.size - STEPS_PARTS + 1} more" else parts
    return shown.joinToString(", ").replaceFirstChar { it.uppercase() }
}

/**
 * True when [a] and [b] are the same block at 2 times. A tool call gets its
 * result later, and a run of calls grows, but the first ID stays.
 */
fun sameBlock(a: ThreadBlock, b: ThreadBlock): Boolean = a == b || (blockId(a).isNotEmpty() && blockId(a) == blockId(b))

/** The ID of a block of a session log, or an empty string. */
fun blockId(b: ThreadBlock): String = when (b) {
    is ThreadBlock.Tool -> b.id
    is ThreadBlock.Steps -> b.tools[0].id
    is ThreadBlock.Changes -> b.id
    else -> ""
}
