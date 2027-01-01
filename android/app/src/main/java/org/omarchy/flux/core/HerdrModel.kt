package org.omarchy.flux.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import org.omarchy.flux.protocol.bodyOf
import org.omarchy.flux.protocol.bool
import org.omarchy.flux.protocol.long
import org.omarchy.flux.protocol.str

/**
 * The status of a herdr agent. [Blocked] waits for an approval or an
 * answer. [Idle] and [Done] are both ready for input. The order of the
 * entries is the sort order of the Agents screen.
 */
enum class AgentStatus(val wire: String) {
    Blocked("blocked"),
    Done("done"),
    Working("working"),
    Idle("idle"),
    Unknown("unknown");

    /** True when the agent is ready for input. */
    val ready: Boolean get() = this == Done || this == Idle

    companion object {
        /** Returns the status for a wire value. An unknown value gives [Unknown]. */
        fun from(value: String?): AgentStatus = entries.firstOrNull { it.wire == value } ?: Unknown
    }
}

/** The name of the default herdr session on the wire. */
const val HERDR_DEFAULT_SESSION = "default"

/** The name of the herdr app session on the wire. */
const val HERDR_APP_SESSION = "herdr-app"

/**
 * True when the pane belongs to the herdr app, which runs its terminals in
 * herdr-core and not in the herdr server. Its panes have the session name
 * before their address, such as herdr-app/t4 or herdr-app/yoga/t1.
 */
internal fun herdrAppPane(pane: String): Boolean = pane.startsWith("$HERDR_APP_SESSION/")

/**
 * One coding agent in a herdr pane on a computer. [pane] is the herdr pane
 * ID, for example w5:p1. In a named session, fluxd puts the session name
 * before it, for example omarchy/w5:p1, so the phone uses it as it is.
 * [session] is the name of the herdr session of the pane.
 */
data class HerdrAgent(
    val pane: String,
    val agent: String,
    val status: AgentStatus,
    val title: String = "",
    val project: String = "",
    val workspace: String = "",
    val session: String = HERDR_DEFAULT_SESSION,
    /** True when the computer can send the session log of the agent, see [AgentLog]. */
    val thread: Boolean = false,
)

/** A herdr pane without an agent: a terminal. [title] is the terminal title, which a shell often sets to the command. */
data class HerdrTerminal(
    val pane: String,
    val title: String = "",
    val project: String = "",
    val workspace: String = "",
    val session: String = HERDR_DEFAULT_SESSION,
)

/** A herdr workspace that can get a new tab. [cwd] is the folder of its active tab on the computer. */
data class HerdrWorkspace(val id: String, val label: String, val cwd: String = "", val session: String = HERDR_DEFAULT_SESSION)

/**
 * A herdr session on a computer. [default] is true for the default
 * session, whose name is [HERDR_DEFAULT_SESSION]. [running] is true when
 * fluxd reaches its herdr server.
 */
data class HerdrSessionInfo(val name: String, val default: Boolean = false, val running: Boolean = true) {
    /** The name to show: "Default" for the default session. */
    val label: String get() = if (default) "Default" else name
}

/**
 * What a computer reports about herdr. [enabled] is false when the computer
 * has `herdr = false` in its config.toml. [running] is true when fluxd
 * reaches the herdr server. [control] is true when the computer accepts
 * replies from this phone, and new agents. [terminals] is true when the
 * computer also opens terminals for this phone and lists them in [panes].
 * [workspaces] and [kinds] are the places and the agent kinds for a new
 * agent. [agents], [panes], and [workspaces] hold the items of all herdr
 * sessions, and each item names its session. [sessions] lists the
 * sessions that a newer fluxd reports, and it is empty from an older one.
 * [usage] is true when the computer can send the AI agent usage of the
 * Omarchy Agents widget. [running] is about the default session.
 */
data class HerdrState(
    val enabled: Boolean,
    val running: Boolean,
    val agents: List<HerdrAgent>,
    val control: Boolean = false,
    val terminals: Boolean = false,
    val panes: List<HerdrTerminal> = emptyList(),
    val workspaces: List<HerdrWorkspace> = emptyList(),
    val kinds: List<String> = emptyList(),
    val review: Boolean = false,
    /** True when the computer can send the AI agent usage of the Omarchy Agents widget. */
    val usage: Boolean = false,
    /** The terminal-session actions of the herdr bridge, such as "observe" and "control". */
    val bridge: List<String> = emptyList(),
    val sessions: List<HerdrSessionInfo> = emptyList(),
    /** True when the computer takes files for a prompt, see [AgentFiles]. */
    val attach: Boolean = false,
    /** True when the computer can inspect and switch OpenCode model, effort, and agent. */
    val opencodeConfig: Boolean = false,
) {
    /** The sessions, or only the default session when the computer reports none. */
    val sessionList: List<HerdrSessionInfo>
        get() = sessions.ifEmpty { listOf(HerdrSessionInfo(HERDR_DEFAULT_SESSION, default = true, running = running)) }

    /** True when the computer has more than the default session, so the user picks one. */
    val manySessions: Boolean get() = sessionList.size > 1

    /** True when herdr runs in the default session or in another session. */
    val anyRunning: Boolean get() = running || sessions.any { it.running }

    /** The name of the default session. */
    val defaultSession: String get() = sessionList.firstOrNull { it.default }?.name ?: HERDR_DEFAULT_SESSION

    /** The session [name] when the computer has it, or else the default session. */
    fun sessionOrDefault(name: String?): HerdrSessionInfo =
        sessionList.firstOrNull { it.name == name } ?: sessionList.firstOrNull { it.default } ?: sessionList.first()

    /**
     * The state with only the agents, terminals, and workspaces of the
     * session [name], and its running state. A session that the computer
     * does not have gives the default session. With only the default
     * session, it is this state.
     */
    fun scoped(name: String?): HerdrState {
        if (!manySessions) return this
        val s = sessionOrDefault(name)
        return copy(
            running = enabled && s.running,
            agents = agents.filter { it.session == s.name },
            panes = panes.filter { it.session == s.name },
            workspaces = workspaces.filter { it.session == s.name },
        )
    }

    /** The number of agents in the session [name] that need input. */
    fun blockedIn(name: String): Int = agents.count { it.session == name && it.status == AgentStatus.Blocked }

    /** The agents with [AgentStatus.Blocked] first, then done, working, idle, and unknown. */
    val sorted: List<HerdrAgent> get() = sortAgents(agents)

    val blocked: Int get() = agents.count { it.status == AgentStatus.Blocked }

    /**
     * True when this phone can take control of the live terminal of a
     * pane: the computer accepts replies from this phone, and its herdr
     * bridge offers control.
     */
    val liveTerminal: Boolean get() = control && "control" in bridge

    /** True when this computer also accepts typed text and keys in a live terminal. */
    val terminalInput: Boolean get() = "input" in bridge

    /** True when this computer also accepts a bracketed paste in a live terminal. */
    val terminalPaste: Boolean get() = "paste" in bridge

    /** True when this computer also accepts an image to paste in a live terminal. */
    val terminalImage: Boolean get() = "image" in bridge

    fun agent(pane: String): HerdrAgent? = agents.firstOrNull { it.pane == pane }

    fun terminal(pane: String): HerdrTerminal? = panes.firstOrNull { it.pane == pane }
}

/**
 * The recent output of one pane. [lines] keep the terminal colors, and
 * [text] is the same output without styles. [loading] is true while a read
 * waits for its answer. The old lines stay on screen until the new lines
 * come.
 */
data class HerdrOutput(
    val pane: String,
    val loading: Boolean = true,
    val lines: List<TermLine> = emptyList(),
    val truncated: Boolean = false,
    val error: String? = null,
    val request: Long? = null,
    val view: String = "ansi",
    val path: String = "",
    /** The time that the phone parsed the output, in milliseconds since the epoch, or 0 when it is not known. */
    val at: Long = 0,
) {
    val text: String = lines.joinToString("\n") { it.text }

    /** The menu at the end of the output that has a cursor and no numbers, or null. */
    val menu: CursorMenu? by lazy { findCursorMenu(lines) }

    /**
     * The choices of the dialog at the end of the output: a numbered dialog,
     * a menu row, see [findMenuChoices], or a menu with a cursor, see [findCursorMenu].
     */
    val choices: List<AgentChoice> by lazy {
        findChoices(lines.map { it.text }).ifEmpty { findMenuChoices(lines) }.ifEmpty { menu?.choices.orEmpty() }
    }
}

/**
 * True when the choices of [out] take a tap. The choices take no tap while
 * a reply is [sending]. After an answer to the output [answered], the
 * choices wait for the next output that is not loading. Thus a second tap
 * does not answer the next question.
 */
fun choicesOpen(out: HerdrOutput?, answered: HerdrOutput?, sending: Boolean): Boolean =
    !sending && (answered == null || (out !== answered && out?.loading == false))

/**
 * The last reply to a pane. [action] is "keys" or "prompt". [sending] is
 * true until the computer answers. [seq] is different for each reply, so
 * the UI sees each answer. [code] is the code of the [error], such as
 * [HERDR_BLOCKED], or null.
 */
data class HerdrReply(
    val pane: String,
    val action: String,
    val seq: Long,
    val sending: Boolean = true,
    val error: String? = null,
    val code: String? = null,
)

/**
 * The answer of the computer to a reply: `{"kind":"sent"}`. [error] is null
 * on success. [request] is the number of the reply, or null from a fluxd
 * that does not send it back. [code] names the kind of error, such as
 * [HERDR_BLOCKED], or it is null.
 */
data class HerdrSent(val pane: String, val action: String, val error: String?, val request: Long? = null, val code: String? = null) {
    /**
     * True when this is the answer to [reply], while the reply waits. A newer
     * fluxd sends back the number of the reply, and only that reply matches.
     * An older fluxd sends no number, so the pane and the action must match.
     */
    fun answers(reply: HerdrReply): Boolean {
        if (reply.pane != pane || !reply.sending) return false
        // A late answer to an earlier reply does not end this reply.
        if (action.isNotEmpty() && action != reply.action) return false
        return request == null || request == reply.seq
    }
}

/**
 * The code of a sent answer when fluxd refused a prompt, because the agent
 * waits for a choice. The same text can go again as the answer, see
 * [herdrPromptBody].
 */
const val HERDR_BLOCKED = "blocked"

/**
 * The body of a prompt to the agent in [pane]. fluxd refuses a prompt to
 * an agent that waits for a choice. With [answer], fluxd types [text] as
 * the answer to that agent instead. [files] are the IDs of the attached
 * files, see [AgentFiles].
 */
fun herdrPromptBody(pane: String, text: String, answer: Boolean, files: List<String> = emptyList()): JsonObject {
    val fields = listOf<Pair<String, Any?>>("kind" to "prompt", "pane" to pane, "text" to text) +
        (if (answer) listOf("answer" to true) else emptyList()) + (if (files.isNotEmpty()) listOf("files" to files) else emptyList())
    return bodyOf(*fields.toTypedArray())
}

/**
 * The last new agent, new terminal, or close from this phone. [action] is
 * "create" or "close". [pane] is the new or closed pane, and it is null
 * until the computer reports it. [sending] is true until the computer
 * answers. [seq] is different for each action, so the UI sees each answer.
 */
data class HerdrAction(
    val action: String,
    val seq: Long,
    val sending: Boolean = true,
    val pane: String? = null,
    val what: String = "",
    val error: String? = null,
)

/**
 * The answer of the computer to a create or a close: `{"kind":"created"}` or
 * `{"kind":"closed"}`. [what] is "agent" or "terminal" for a create.
 * [request] is the number of the action, or null from a fluxd that does not
 * send it back.
 */
data class HerdrDone(val action: String, val pane: String?, val error: String?, val what: String = "", val request: Long? = null) {
    /**
     * True when this is the answer to [started], while it waits. A newer
     * fluxd sends back the number of the action, and only that action
     * matches. An older fluxd sends no number, so the kind, the closed
     * pane, and the kind of the new pane must match.
     */
    fun answers(started: HerdrAction): Boolean {
        if (started.action != action || !started.sending) return false
        if (action == "close" && started.pane != pane) return false
        // A late answer to an earlier create does not end this one.
        if (action == "create" && what.isNotEmpty() && started.what.isNotEmpty() && what != started.what) return false
        return request == null || request == started.seq
    }
}

/** Sorts by status in the order of [AgentStatus]. The sort is stable, so herdr order stays inside a group. */
fun sortAgents(agents: List<HerdrAgent>): List<HerdrAgent> = agents.sortedBy { it.status.ordinal }

/** The agents of [body], an object with an agents list, in the session [session]. */
private fun parseAgents(body: JsonObject, session: String): List<HerdrAgent> =
    (body["agents"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val pane = o.str("pane")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        HerdrAgent(
            pane = pane,
            agent = o.str("agent").orEmpty().ifEmpty { "agent" },
            status = AgentStatus.from(o.str("status")),
            title = o.str("title").orEmpty(),
            project = o.str("project").orEmpty(),
            workspace = o.str("workspace").orEmpty(),
            session = session,
            thread = o.bool("thread") ?: false,
        )
    }

/** The terminals of [body], an object with a panes list, in the session [session]. */
private fun parsePanes(body: JsonObject, session: String): List<HerdrTerminal> =
    (body["panes"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val pane = o.str("pane")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        HerdrTerminal(pane, o.str("title").orEmpty(), o.str("project").orEmpty(), o.str("workspace").orEmpty(), session)
    }

/** The workspaces of [body], an object with a workspaces list, in the session [session]. */
private fun parseWorkspaces(body: JsonObject, session: String): List<HerdrWorkspace> =
    (body["workspaces"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val id = o.str("id")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        HerdrWorkspace(id, o.str("label").orEmpty().ifEmpty { id }, o.str("cwd").orEmpty(), session)
    }

/**
 * Parses the body of a state packet. It returns null for a body that is
 * not a state. A newer fluxd also sends the sessions list with the agents,
 * terminals, and workspaces of each herdr session. The top-level lists
 * are those of the default session, so without a sessions list they are
 * all the items.
 */
fun parseHerdrState(body: JsonObject): HerdrState? {
    if (body.str("kind") != "state") return null
    val enabled = body.bool("enabled") ?: true
    val sessionObjects = (body["sessions"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val name = o.str("name")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        o to HerdrSessionInfo(name, o.bool("default") ?: (name == HERDR_DEFAULT_SESSION), enabled && (o.bool("running") ?: false))
    }.distinctBy { it.second.name }
    val agents: List<HerdrAgent>
    val panes: List<HerdrTerminal>
    val workspaces: List<HerdrWorkspace>
    if (sessionObjects.isEmpty()) {
        agents = parseAgents(body, HERDR_DEFAULT_SESSION)
        panes = parsePanes(body, HERDR_DEFAULT_SESSION)
        workspaces = parseWorkspaces(body, HERDR_DEFAULT_SESSION)
    } else {
        agents = sessionObjects.flatMap { (o, s) -> parseAgents(o, s.name) }
        panes = sessionObjects.flatMap { (o, s) -> parsePanes(o, s.name) }
        workspaces = sessionObjects.flatMap { (o, s) -> parseWorkspaces(o, s.name) }
    }
    val kinds = (body["kinds"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.takeIf { k -> k.isNotEmpty() } }
    val bridge = (body["bridge"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.takeIf { k -> k.isNotEmpty() } }
    val control = enabled && (body.bool("control") ?: false)
    val terminals = control && (body.bool("terminals") ?: false)
    return HerdrState(
        enabled = enabled,
        running = enabled && (body.bool("running") ?: false),
        agents = agents,
        control = control,
        terminals = terminals,
        panes = if (terminals) panes else emptyList(),
        workspaces = if (control) workspaces else emptyList(),
        kinds = if (control) kinds else emptyList(),
        review = enabled && (body.bool("review") ?: false),
        usage = enabled && (body.bool("usage") ?: false),
        bridge = bridge,
        sessions = sessionObjects.map { it.second },
        attach = control && (body.bool("attach") ?: false),
        opencodeConfig = control && (body.bool("opencode_config") ?: false),
    )
}

/**
 * The body of a create: an agent of [kind] when [what] is "agent", or a
 * shell when it is "terminal", in [cwd]. The pane opens as a new tab of
 * [workspace], or in a new workspace when [workspace] is empty. A new
 * workspace opens in the herdr session [session]. The field names the
 * session only when it is not the default session, because an older
 * fluxd knows only the default session.
 */
fun herdrCreateBody(what: String, kind: String, cwd: String, workspace: String, session: String?, request: Long): JsonObject {
    val fields = listOf<Pair<String, Any?>>(
        "kind" to "create", "what" to what, "agent" to kind, "cwd" to cwd.trim(), "workspace" to workspace, "request" to request,
    ) + if (workspace.isEmpty() && !session.isNullOrEmpty() && session != HERDR_DEFAULT_SESSION) listOf("herdr_session" to session) else emptyList()
    return bodyOf(*fields.toTypedArray())
}

/** The longest output text that the phone reads, in characters. fluxd sends at most 1 MiB. */
const val HERDR_MAX_TEXT = 1 shl 20

/**
 * The most output lines that the phone keeps: the lines of a read and the
 * rows of the screen that fluxd puts under them.
 */
const val HERDR_MAX_LINES = 2 * HERDR_READ_LINES

/**
 * Parses the body of an output packet. It returns null for a body that is
 * not an output. It keeps the end of a text that is longer than
 * [HERDR_MAX_TEXT] or has more than [HERDR_MAX_LINES] lines.
 */
fun parseHerdrOutput(body: JsonObject, now: Long = System.currentTimeMillis()): HerdrOutput? {
    if (body.str("kind") != "output") return null
    val pane = body.str("pane")?.takeIf { it.isNotEmpty() } ?: return null
    val error = body.str("error")?.takeIf { it.isNotEmpty() }
    var text = if (error == null) body.str("text").orEmpty() else ""
    var cut = false
    if (text.length > HERDR_MAX_TEXT) {
        // Start after a line break, so that the first line is whole.
        val tail = text.substring(text.length - HERDR_MAX_TEXT)
        val nl = tail.indexOf('\n')
        text = if (nl >= 0 && nl < tail.length - 1) tail.substring(nl + 1) else tail
        cut = true
    }
    if (!cut && text.count { it == '\n' } >= HERDR_MAX_LINES) cut = true
    // An older fluxd sends plain text. It has no escape sequences, so the
    // same parser reads it.
    return HerdrOutput(
        pane = pane,
        loading = false,
        lines = if (error == null) tidyLines(parseAnsi(text, HERDR_MAX_LINES)) else emptyList(),
        truncated = (body.bool("truncated") ?: false) || cut,
        error = error,
        request = body.long("request"),
        view = body.str("view") ?: "ansi",
        path = body.str("path").orEmpty(),
        at = now,
    )
}

/** Parses the body of a created or closed packet. It returns null for another body. */
fun parseHerdrDone(body: JsonObject): HerdrDone? {
    val action = when (body.str("kind")) {
        "created" -> "create"
        "closed" -> "close"
        else -> return null
    }
    return HerdrDone(
        action, body.str("pane")?.takeIf { it.isNotEmpty() }, body.str("error")?.takeIf { it.isNotEmpty() },
        body.str("what").orEmpty(), body.long("request"),
    )
}

/** Parses the body of a sent packet. It returns null for a body that is not a sent answer. */
fun parseHerdrSent(body: JsonObject): HerdrSent? {
    if (body.str("kind") != "sent") return null
    val pane = body.str("pane")?.takeIf { it.isNotEmpty() } ?: return null
    return HerdrSent(
        pane, body.str("action").orEmpty(), body.str("error")?.takeIf { it.isNotEmpty() }, body.long("request"),
        body.str("code")?.takeIf { it.isNotEmpty() },
    )
}

/**
 * One terminal-session stream of a pane: the live terminal of the pane
 * on the computer. [mode] is "observe" for a stream that only shows the
 * terminal, and "control" for one that also sends gestures and keys.
 * [session] names the stream after the computer opened it, and [width]
 * and [height] are its terminal cells, which are the cells that the pane
 * has on the computer. [sending] is true while the open waits for its
 * answer, [open] is true while the stream runs, and [error] is why the
 * open failed. [retry] is true when the open failed for a short time: the
 * computer was not reachable or did not answer, or the computer refused
 * the open with its retry flag, for example while it still opens another
 * terminal for this phone. A new open can then work. [code] and [reason]
 * are how the stream ended, such as "released", "bridge", or
 * "agent_ended". [closed] is true after the terminal_closed of the
 * stream arrived.
 */
data class HerdrTerminalSession(
    val pane: String,
    val mode: String,
    val request: Long = 0,
    val sending: Boolean = true,
    val session: String = "",
    val width: Int = 0,
    val height: Int = 0,
    val open: Boolean = false,
    val error: String? = null,
    val code: String = "",
    val reason: String = "",
    val closed: Boolean = false,
    val retry: Boolean = false,
    /** Why the last event did not reach the terminal, or null after the screen showed it. */
    val inputError: String? = null,
    /** Counts the input errors of the session, so the screen shows a repeated error too. */
    val inputErrorSeq: Int = 0,
)

/**
 * A change of the terminal slot of a device: the new [slot], and the
 * session that the phone must release on the computer, or null.
 */
data class TerminalSlotChange(val slot: HerdrTerminalSession?, val release: String? = null)

/**
 * The change when this phone opens a stream of [mode] on [pane] with the
 * number [request]. The new open replaces the slot. An open stream in the
 * slot is released first, so that it does not run on the computer for
 * nobody.
 */
fun terminalOpenChange(slot: HerdrTerminalSession?, pane: String, mode: String, request: Long): TerminalSlotChange =
    TerminalSlotChange(
        HerdrTerminalSession(pane = pane, mode = mode, request = request),
        release = slot?.takeIf { it.open && it.session.isNotEmpty() }?.session,
    )

/**
 * The change when the screen of [pane] releases its stream, or null when
 * the slot belongs to another pane or does not change. An open stream
 * waits for its terminal_closed. An open that waits for its answer goes
 * away, and the phone then releases its late answer as stale. A stream
 * that ended or an open that failed also goes away.
 */
fun terminalReleaseChange(slot: HerdrTerminalSession?, pane: String): TerminalSlotChange? {
    if (slot == null || slot.pane != pane) return null
    return when {
        slot.open && slot.session.isNotEmpty() ->
            TerminalSlotChange(slot.copy(open = false, code = "released"), release = slot.session)
        terminalClosePending(slot) -> null
        else -> TerminalSlotChange(null)
    }
}

/**
 * The slot after the open [request] got no answer in time, or null when
 * the slot holds another open or the answer already arrived. The open then
 * failed with [error], and a new open can work.
 */
fun terminalOpenTimeout(slot: HerdrTerminalSession?, request: Long, error: String): HerdrTerminalSession? =
    slot?.takeIf { it.request == request && it.sending }?.copy(sending = false, error = error, retry = true)

/** One event of a terminal session, in the order that the computer sent it. */
sealed class HerdrTerminalEvent {
    /** The stream opened with this grid of terminal cells. */
    data class Opened(val session: String, val width: Int, val height: Int) : HerdrTerminalEvent()

    /** One frame of the terminal screen: base64 ANSI bytes. */
    data class Frame(
        val session: String,
        val seq: Long,
        val width: Int,
        val height: Int,
        val bytes: String,
        val full: Boolean = false,
    ) : HerdrTerminalEvent()

    /** The stream ended. */
    data class Closed(val session: String, val code: String, val reason: String) : HerdrTerminalEvent()
}

/**
 * True when a terminal_opened answers an open that the phone does not
 * wait for any more: its screen is gone, watches another pane, or the
 * answer is older than the current open. The caller releases such a
 * session at once, so its stream never runs for nobody.
 */
fun staleTerminalAnswer(waiting: HerdrTerminalSession?, opened: HerdrTerminalSession): Boolean {
    if (waiting == null || waiting.pane != opened.pane) return true
    return waiting.request != 0L && opened.request != 0L && waiting.request != opened.request
}

/**
 * Parses the body of a terminal_opened packet: the answer to a
 * terminal_open. It returns null for another body. The answer with an
 * [HerdrTerminalSession.error] refused the open. A refusal with the
 * retry flag is short, so [HerdrTerminalSession.retry] is true and a new
 * open can work.
 */
fun parseHerdrTerminalOpened(body: JsonObject): HerdrTerminalSession? {
    if (body.str("kind") != "terminal_opened") return null
    val pane = body.str("pane")?.takeIf { it.isNotEmpty() } ?: return null
    val error = body.str("error")?.takeIf { it.isNotEmpty() }
    val session = body.str("session").orEmpty()
    return HerdrTerminalSession(
        pane = pane,
        mode = body.str("mode").orEmpty().ifEmpty { "observe" },
        request = body.long("request") ?: 0,
        sending = false,
        session = session,
        width = body.long("width")?.toInt() ?: 0,
        height = body.long("height")?.toInt() ?: 0,
        open = error == null && session.isNotEmpty(),
        error = error,
        retry = error != null && body.bool("retry") == true,
    )
}

/**
 * True while the terminal session that [opened] created still belongs to
 * the current link. A stream belongs to the link that opened it: the
 * computer ends it with that link, so a dropped or replaced link never
 * keeps its session, whatever name the session has.
 */
fun terminalSurvivesLinkChange(opened: Any?, current: Any?): Boolean =
    opened != null && opened === current

/**
 * True while [session] is a released session whose terminal_closed has not
 * arrived. The phone waits for that event before it opens a new stream on
 * the same pane, because the computer keeps one controller per pane. A
 * session without an ID, one that is closed, or one that the lost link
 * dropped does not wait.
 */
fun terminalClosePending(session: HerdrTerminalSession?): Boolean =
    session != null && session.code == "released" &&
        !session.closed && session.session.isNotEmpty()

/** True for an authorized control stream whose own first screen finished drawing. Only such a stream shows. */
fun terminalControlReady(
    session: HerdrTerminalSession?, drawn: String, authorized: Boolean, active: Boolean,
): Boolean = active && authorized && session != null && session.open && !session.sending &&
    session.mode == "control" && session.session.isNotEmpty() && drawn == session.session

/** The largest terminal grid in cells that a frame can have, as in fluxd. */
const val HERDR_MAX_FRAME_CELLS = 1000

/**
 * Parses the body of a terminal_frame packet. It returns null for another
 * body, and for a frame whose size or bytes are not valid. The bytes must
 * be standard base64, because the terminal view puts them into its page
 * as they are.
 */
fun parseHerdrTerminalFrame(body: JsonObject): HerdrTerminalEvent.Frame? {
    if (body.str("kind") != "terminal_frame") return null
    val session = body.str("session")?.takeIf { it.isNotEmpty() } ?: return null
    val bytes = body.str("bytes")?.takeIf { isBase64(it) } ?: return null
    val width = body.long("width")?.takeIf { it in 1..HERDR_MAX_FRAME_CELLS }?.toInt() ?: return null
    val height = body.long("height")?.takeIf { it in 1..HERDR_MAX_FRAME_CELLS }?.toInt() ?: return null
    return HerdrTerminalEvent.Frame(session, body.long("seq") ?: 0, width, height, bytes, body.bool("full") == true)
}

/** True when [s] is standard base64 with padding: only A to Z, a to z, 0 to 9, +, and /, and at most 2 = at the end. */
internal fun isBase64(s: String): Boolean {
    if (s.length % 4 != 0) return false
    val data = s.trimEnd('=')
    if (s.length - data.length > 2) return false
    return data.all { it in 'A'..'Z' || it in 'a'..'z' || it in '0'..'9' || it == '+' || it == '/' }
}

/** Parses the body of a terminal_closed packet. It returns null for another body. */
fun parseHerdrTerminalClosed(body: JsonObject): HerdrTerminalEvent.Closed? {
    if (body.str("kind") != "terminal_closed") return null
    val session = body.str("session")?.takeIf { it.isNotEmpty() } ?: return null
    return HerdrTerminalEvent.Closed(
        session, body.str("code").orEmpty(), body.str("reason").orEmpty(),
    )
}

/**
 * A refused input event. [code] is "invalid_input", "input_failed", or
 * "paste_failed". [image] is true when the error is about an image paste.
 */
data class HerdrTerminalInputError(val session: String, val code: String, val error: String, val image: Boolean = false)

/** Parses the body of a terminal_input_error packet. It returns null for another body. */
fun parseHerdrTerminalInputError(body: JsonObject): HerdrTerminalInputError? {
    if (body.str("kind") != "terminal_input_error") return null
    val session = body.str("session")?.takeIf { it.isNotEmpty() } ?: return null
    val image = body.bool("image") == true
    return HerdrTerminalInputError(session, body.str("code").orEmpty(), body.str("error").orEmpty(), image)
}

/**
 * The body of a terminal_open: a stream of [mode] on [pane]. A control
 * stream can name the terminal size that it wants in cells. A size of 0
 * keeps the size of the pane on the computer.
 */
fun herdrTerminalOpenBody(pane: String, mode: String, request: Long, cols: Int = 0, rows: Int = 0): JsonObject =
    bodyOf(
        "kind" to "terminal_open", "pane" to pane, "mode" to mode, "request" to request,
        "cols" to cols, "rows" to rows,
    )

/** The body of a terminal_release of [session]. */
fun herdrTerminalReleaseBody(session: String, request: Long): JsonObject =
    bodyOf("kind" to "terminal_release", "session" to session, "request" to request)

/** The body of one wheel step at the zero-based cell ([column], [row]). */
fun herdrTerminalScrollBody(session: String, direction: String, column: Int, row: Int): JsonObject =
    bodyOf(
        "kind" to "terminal_scroll", "session" to session, "direction" to direction,
        "column" to column, "row" to row,
    )

/** The body of one pointer event at the zero-based cell ([column], [row]). */
fun herdrTerminalMouseBody(session: String, action: String, button: String, column: Int, row: Int): JsonObject =
    bodyOf(
        "kind" to "terminal_mouse", "session" to session, "action" to action, "button" to button,
        "column" to column, "row" to row,
    )

/** The requested phone viewport of an active terminal controller. */
fun herdrTerminalResizeBody(session: String, cols: Int, rows: Int): JsonObject =
    bodyOf("kind" to "terminal_resize", "session" to session, "cols" to cols, "rows" to rows)

/** The body of one typed text event in the controller session [session]. */
fun herdrTerminalInputBody(session: String, text: String): JsonObject =
    bodyOf("kind" to "terminal_input", "session" to session, "text" to text)

/** The body of one named key in the controller session [session]. */
fun herdrTerminalKeyBody(session: String, key: String): JsonObject =
    bodyOf("kind" to "terminal_input", "session" to session, "key" to key)

/** The body of one bracketed paste in the controller session [session]. */
fun herdrTerminalPasteBody(session: String, text: String): JsonObject =
    bodyOf("kind" to "terminal_paste", "session" to session, "text" to text)

/**
 * The body of one image paste in the controller session [session]. The
 * image travels as the payload of the packet; fluxd detects its type and
 * puts it on the clipboard of the computer.
 */
fun herdrTerminalPasteImageBody(session: String): JsonObject =
    bodyOf("kind" to "terminal_paste_image", "session" to session)

/** The safe Ctrl chords allowed for agent panes (excluding ctrl+c, ctrl+d, and ctrl+z). */
private val HERDR_SAFE_CTRL_KEYS: Set<String> =
    listOf('a', 'b', 'e', 'f', 'g', 'j', 'k', 'l', 'n', 'o', 'p', 'r', 't', 'u', 'w', 'x').map { "ctrl+$it" }.toSet()

/** Navigation and function keys allowed for agent panes. */
private val HERDR_EXTRA_KEYS: Set<String> = setOf("home", "end", "pageup", "pagedown", "delete", "f2", "shift+f2")

/** The key names that fluxd accepts in a keys packet. */
val HERDR_KEYS: Set<String> = setOf("enter", "esc", "tab", "shift+tab", "up", "down", "left", "right", "backspace", "space", "y", "n") +
    (0..9).map { it.toString() } + HERDR_EXTRA_KEYS + HERDR_SAFE_CTRL_KEYS

/** The key names that fluxd accepts in an input packet for a terminal. */
val HERDR_TERMINAL_KEYS: Set<String> = setOf("enter", "esc", "tab", "shift+tab", "up", "down", "left", "right", "backspace", "space") +
    ('a'..'z').map { "ctrl+$it" }

/** The named keys that fluxd accepts in a live terminal_input packet. */
val HERDR_TERMINAL_INPUT_KEYS: Set<String> =
    setOf("enter", "tab", "shift+tab", "esc", "backspace", "space", "up", "down", "left", "right") +
        HERDR_EXTRA_KEYS + HERDR_SAFE_CTRL_KEYS

/** The most keys in 1 keys packet. */
const val HERDR_MAX_KEYS = 8

/** The longest prompt, in UTF-8 bytes. */
const val HERDR_MAX_PROMPT = 16 * 1024

/** A notification change for one pane that [HerdrTracker] finds. */
sealed interface AgentAlert {
    val pane: String

    /** The agent waits for an approval or an answer. */
    data class NeedsInput(val agent: HerdrAgent) : AgentAlert {
        override val pane: String get() = agent.pane
    }

    /** The agent stopped working and is ready for input. The phone waits a moment before it posts this. */
    data class Finished(val agent: HerdrAgent) : AgentAlert {
        override val pane: String get() = agent.pane
    }

    /** The notification of the pane is no longer true. */
    data class Clear(override val pane: String) : AgentAlert
}

/**
 * Keeps the time that each agent of 1 computer got its status, as this
 * phone saw it. The first state after a connection only sets the start
 * values, so the time of a status that started before is not known. An
 * unknown status keeps the last known status and its time. The core lock
 * guards it.
 */
class AgentClock {
    private val since = HashMap<String, Pair<AgentStatus, Long>>()
    private var fresh = true

    /** Makes the next state set the start values. Call it when the computer connects. */
    fun restart() {
        fresh = true
    }

    /**
     * Takes a new agent list at the time [now] and returns the start time of
     * the status of each agent by pane, in milliseconds since the epoch. An
     * agent whose start time is not known is not in the map.
     */
    fun update(agents: List<HerdrAgent>, now: Long): Map<String, Long> {
        val seen = HashSet<String>()
        for (a in agents) {
            seen += a.pane
            if (a.status == AgentStatus.Unknown) continue
            val prev = since[a.pane]
            when {
                prev?.first == a.status -> Unit
                prev == null && fresh -> since[a.pane] = a.status to 0L
                else -> since[a.pane] = a.status to now
            }
        }
        since.keys.retainAll(seen)
        fresh = false
        return since.filterValues { it.second > 0 }.mapValues { it.value.second }
    }
}

/**
 * Finds the status changes of the agents on one computer. The first state
 * after a connection only sets the start values, so it posts nothing. The
 * core lock guards it.
 */
class HerdrTracker {
    private val last = LinkedHashMap<String, AgentStatus>()
    private var fresh = true

    /** Makes the next state set the start values. Call it when the computer connects. */
    fun restart() {
        fresh = true
    }

    /** Takes a new agent list and returns the notification changes. */
    fun update(agents: List<HerdrAgent>): List<AgentAlert> {
        val out = ArrayList<AgentAlert>()
        val seen = HashSet<String>()
        for (a in agents) {
            seen += a.pane
            val prev = last[a.pane]
            // An unknown status gives no information. The last known status stays.
            if (a.status == AgentStatus.Unknown) continue
            last[a.pane] = a.status
            if (fresh) {
                if (a.status == AgentStatus.Working) out += AgentAlert.Clear(a.pane)
                continue
            }
            when {
                prev == a.status -> Unit
                a.status == AgentStatus.Blocked -> if (prev != null) out += AgentAlert.NeedsInput(a)
                a.status.ready && prev == AgentStatus.Working -> out += AgentAlert.Finished(a)
                prev != null -> out += AgentAlert.Clear(a.pane)
            }
        }
        val gone = last.keys.filter { it !in seen }
        for (pane in gone) {
            last.remove(pane)
            out += AgentAlert.Clear(pane)
        }
        fresh = false
        return out
    }
}
