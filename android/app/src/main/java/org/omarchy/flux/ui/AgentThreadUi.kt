package org.omarchy.flux.ui

import androidx.annotation.DrawableRes
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import org.omarchy.flux.core.AgentAsk
import org.omarchy.flux.core.AgentChoice
import org.omarchy.flux.core.AgentStatus
import org.omarchy.flux.core.Android
import org.omarchy.flux.core.FluxCore
import org.omarchy.flux.core.DiffFile
import org.omarchy.flux.core.DiffLineKind
import org.omarchy.flux.core.TermLine
import org.omarchy.flux.core.ThreadBlock
import org.omarchy.flux.core.MarkPart
import org.omarchy.flux.core.ToolState
import org.omarchy.flux.core.changeMark
import org.omarchy.flux.core.markdownParts
import org.omarchy.flux.core.markdownSpans
import org.omarchy.flux.core.messageParts
import org.omarchy.flux.core.parseTable
import org.omarchy.flux.core.stepsText

/*
 * The parts of the agent thread design: the Inbox master of an agent and
 * the agent screen use them. The sizes come from the design in dp and sp.
 */

// ───────────────────────── Text ─────────────────────────

/** The line boxes of the design: each line takes its full line height, also the first and the last line. */
internal val FullLines = LineHeightStyle(LineHeightStyle.Alignment.Center, LineHeightStyle.Trim.None)

/**
 * Text with the line boxes of the design: [lineHeight] times the font size
 * for each line, with no trim at the top and the bottom of the text.
 */
@Composable
internal fun LineText(
    text: AnnotatedString,
    modifier: Modifier = Modifier,
    size: Float = 14f,
    lineHeight: Float,
    color: Color = Tn.text,
    weight: FontWeight = FontWeight.Normal,
    family: FontFamily = FontFamily.Default,
    maxLines: Int = Int.MAX_VALUE,
    onLayout: ((TextLayoutResult) -> Unit)? = null,
) {
    BasicText(
        text, modifier,
        onTextLayout = onLayout,
        style = TextStyle(
            color = color, fontSize = size.sp, lineHeight = (size * lineHeight).sp, fontWeight = weight, fontFamily = family,
            lineHeightStyle = FullLines,
        ),
        maxLines = maxLines,
        overflow = if (maxLines == Int.MAX_VALUE) TextOverflow.Clip else TextOverflow.Ellipsis,
    )
}

/** [LineText] for plain text. */
@Composable
internal fun LineText(
    text: String,
    modifier: Modifier = Modifier,
    size: Float = 14f,
    lineHeight: Float,
    color: Color = Tn.text,
    weight: FontWeight = FontWeight.Normal,
    family: FontFamily = FontFamily.Default,
    maxLines: Int = Int.MAX_VALUE,
) = LineText(AnnotatedString(text), modifier, size, lineHeight, color, weight, family, maxLines)

/** The line height of the mono font of the design, Roboto Mono, as a part of the font size. */
internal const val MONO_LINE = 1.32f

// ───────────────────────── Marks ─────────────────────────

/**
 * A ring of 3 quarters that turns, for work that runs, such as a working
 * agent or a tool call. With Remove animations on, the ring stands still.
 */
@Composable
internal fun RingSpinner(size: Dp, modifier: Modifier = Modifier, color: Color = Tn.blue, stroke: Dp = 2.dp) {
    val reduce = LocalReduceMotion.current
    val turn = if (reduce) {
        null
    } else {
        rememberInfiniteTransition(label = "ring").animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing)), label = "ringTurn")
    }
    Spacer(
        modifier.size(size).drawBehind {
            val w = stroke.toPx()
            // The open quarter is at the right, as in the design, and turns with the ring.
            drawArc(
                color, startAngle = 45f + (turn?.value ?: 0f), sweepAngle = 270f, useCenter = false,
                topLeft = Offset(w / 2, w / 2), size = Size(this.size.width - w, this.size.height - w), style = Stroke(w),
            )
        },
    )
}

/** A status dot. With [pulse], it fades to 30% and back in 1.6 s, for what waits for the user. */
@Composable
internal fun PulseDot(color: Color, size: Dp = 8.dp, pulse: Boolean = true) {
    val reduce = LocalReduceMotion.current
    val fade = if (pulse && !reduce) {
        rememberInfiniteTransition(label = "pulse").animateFloat(
            1f, 0.3f, infiniteRepeatable(tween(800, easing = FastOutSlowInEasing), RepeatMode.Reverse), label = "pulseAlpha",
        )
    } else {
        null
    }
    Box(Modifier.size(size).graphicsLayer { alpha = fade?.value ?: 1f }.clip(CircleShape).background(color))
}

/** The mark of an agent status: a ring that turns while it works, a dot that pulses while it waits, else a dot. */
@Composable
internal fun StatusMark(status: AgentStatus, dot: Dp = 8.dp, ring: Dp = 11.dp) {
    when (status) {
        AgentStatus.Working -> RingSpinner(ring, color = Tn.blue)
        AgentStatus.Blocked -> PulseDot(Tn.red, dot)
        AgentStatus.Done -> PulseDot(Tn.green, dot, pulse = false)
        AgentStatus.Idle, AgentStatus.Unknown -> PulseDot(Tn.dim, dot, pulse = false)
    }
}

/**
 * A progress bar with no end: 40% of the width slides from the left edge
 * to the right edge in 1.4 s. With Remove animations on, it stands at the
 * middle.
 */
@Composable
internal fun SlideBar(color: Color, modifier: Modifier = Modifier) {
    val reduce = LocalReduceMotion.current
    val move = if (reduce) {
        null
    } else {
        rememberInfiniteTransition(label = "slide").animateFloat(0f, 1f, infiniteRepeatable(tween(1400, easing = FastOutSlowInEasing)), label = "slideX")
    }
    Spacer(
        modifier.fillMaxWidth().clipToBounds().drawBehind {
            val w = size.width * 0.4f
            // From -100% to 260% of the width of the bar, as the design moves it.
            val x = move?.let { -w + it.value * (w * 3.6f) } ?: ((size.width - w) / 2)
            drawRoundRect(color, Offset(x, 0f), Size(w, size.height), CornerRadius(2.dp.toPx()))
        },
    )
}

// ───────────────────────── Actions ─────────────────────────

/**
 * Gives a small action a touch area that is [extra] taller above and
 * below, and keeps its layout height. The parent must not clip the extra
 * area.
 */
internal fun Modifier.overhang(extra: Dp): Modifier = layout { measurable, constraints ->
    val e = extra.roundToPx()
    val grown = if (constraints.hasBoundedHeight) constraints.copy(maxHeight = constraints.maxHeight + 2 * e) else constraints
    val p = measurable.measure(grown.copy(minHeight = (constraints.minHeight + 2 * e).coerceAtMost(grown.maxHeight)))
    layout(p.width, (p.height - 2 * e).coerceAtLeast(0)) { p.place(0, -e) }
}

/**
 * A text action in the accent color, such as Later or Open thread. It is
 * [height] high and takes taps on 48 dp. [leading] and [trailing] are
 * icons before and after the label.
 */
@Composable
internal fun TextAction(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    @DrawableRes leading: Int? = null,
    @DrawableRes trailing: Int? = null,
    size: Int = 14,
    height: Dp = 36.dp,
    iconSize: Dp = 18.dp,
    gap: Dp = 6.dp,
    pad: Dp = 4.dp,
    color: Color = Tn.blue,
    enabled: Boolean = true,
) {
    val extra = ((48.dp - height) / 2).coerceAtLeast(0.dp)
    Row(
        modifier.overhang(extra).alpha(if (enabled) 1f else DimAlpha).clip(RoundedCornerShape(8.dp))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(vertical = extra).heightIn(min = height).padding(horizontal = pad),
        horizontalArrangement = Arrangement.spacedBy(gap),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading != null) Sym(leading, tint = color, size = iconSize)
        T(label, size = size, color = color, weight = FontWeight.SemiBold, maxLines = 1)
        if (trailing != null) Sym(trailing, tint = color, size = iconSize)
    }
}

/**
 * A numbered choice of a dialog. The [primary] choice has the accent fill,
 * and the others have the tonal fill. A tap sends its keys. The description
 * of a choice shows under its label. [height] is the least height, and
 * [size] is the font size.
 */
@Composable
internal fun AskChoice(c: AgentChoice, primary: Boolean, enabled: Boolean, height: Dp, size: Float, onClick: () -> Unit) {
    val shape = RoundedCornerShape(12.dp)
    val ink = if (primary) Tn.onAccent else Tn.text
    val line = (size * 1.3f).sp
    Row(
        Modifier.fillMaxWidth().heightIn(min = height).alpha(if (enabled) 1f else DimAlpha).clip(shape)
            .background(if (primary) Tn.blue else Tn.line)
            .clickable(enabled = enabled, onClickLabel = "Answer ${c.key}", role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val secondary = if (primary) ink else Tn.sub
        BasicText(c.key, style = TextStyle(color = secondary, fontSize = size.sp, lineHeight = line, fontFamily = Mono, fontWeight = FontWeight.Bold, lineHeightStyle = FullLines))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            BasicText(c.label, style = TextStyle(color = ink, fontSize = size.sp, lineHeight = line, fontWeight = FontWeight.Medium, lineHeightStyle = FullLines))
            // The description of a choice of a question, under its label.
            if (c.detail.isNotEmpty()) {
                BasicText(c.detail, style = TextStyle(color = secondary, fontSize = (size - 1.5f).sp, lineHeight = ((size - 1.5f) * 1.3f).sp, lineHeightStyle = FullLines))
            }
        }
    }
}

/** Lines of a command or a question in mono on the page color: the first line in the body ink, the others in the second ink. */
@Composable
internal fun CodeLines(lines: List<String>, modifier: Modifier = Modifier) {
    val text = Tn.text
    val sub = Tn.sub
    val styled = remember(lines, text, sub) {
        buildAnnotatedString {
            lines.forEachIndexed { i, l ->
                if (i > 0) append("\n")
                withStyle(SpanStyle(color = if (i == 0) text else sub)) { append(l) }
            }
        }
    }
    LineText(
        styled, modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(Tn.bg).padding(horizontal = 10.dp, vertical = 8.dp),
        size = 12f, lineHeight = 1.45f, family = Mono,
    )
}

/** The question of a blocked agent: the question line, then the lines above the choices. */
@Composable
internal fun AskText(ask: AgentAsk, questionSize: Int, questionWeight: FontWeight, gap: Dp) {
    Column(verticalArrangement = Arrangement.spacedBy(gap)) {
        if (ask.question.isNotEmpty()) T(ask.question, size = questionSize, weight = questionWeight)
        if (ask.lines.isNotEmpty()) CodeLines(ask.lines)
    }
}

// ───────────────────────── Top of the agent screen ─────────────────────────

/** The Live key of the top bar: a pill that has the accent color while [on]. */
@Composable
internal fun LivePill(on: Boolean, onClick: () -> Unit) {
    val shape = RoundedCornerShape(18.dp)
    val ink = if (on) Tn.blue else Tn.text
    val description = if (on) "Stop the live terminal" else "Show the live terminal"
    Row(
        Modifier.overhang(6.dp).clip(shape).clickable(onClickLabel = description, role = Role.Button, onClick = onClick)
            .padding(vertical = 6.dp).height(36.dp).clip(shape)
            .background(if (on) Tn.accentTile else Tn.tile).border(1.dp, if (on) Tn.blue else Tn.line, shape)
            .clearAndSetSemantics { contentDescription = description }
            .padding(start = 10.dp, end = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym(Ic.terminal, tint = ink, size = 18.dp)
        T("Live", size = 13, color = ink, weight = FontWeight.SemiBold)
    }
}

// ───────────────────────── Thread ─────────────────────────

/** A token that looks like a file path or a file name, or code in backticks. */
private val codeToken = Regex("""`[^`\n]+`|(?<![\w/.-])(?:[\w.-]+/)+[\w.-]*\w|(?<![\w/.-])[\w-]+(?:\.[\w-]+)*\.(?:sql|rb|ts|tsx|js|jsx|mjs|py|go|rs|kt|kts|swift|java|c|h|cpp|md|json|toml|yaml|yml|sh|css|scss|html|txt|lock|xml|qml)\b""")

private val inlineToken = Regex("""`[^`\n]+`|\*\*([^*\n]+)\*\*""")

/** The agent can mix prose, source code, and tables in a single answer. */
@Composable
internal fun ThreadMessage(text: String) {
    val parts = remember(text) { messageParts(text) }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (p in parts) when {
            p.language != null -> ThreadCode(p.text, p.language)
            p.table -> ThreadTable(p.text)
            else -> MessageText(p.text, p.heading)
        }
    }
}

/** Copy the source as shown, without the language label or the fence. */
@Composable
private fun ThreadCode(text: String, language: String) {
    val context = LocalContext.current
    var copied by remember(text) { mutableStateOf(false) }
    LaunchedEffect(copied) {
        if (copied) {
            delay(1800)
            copied = false
        }
    }
    Column(Modifier.fillMaxWidth().clip(TileShape).background(Tn.offTile).border(1.dp, Tn.line, TileShape)) {
        Row(Modifier.fillMaxWidth().background(Tn.tile).padding(start = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            T(language.ifEmpty { "Code" }, Modifier.weight(1f), size = 12, color = Tn.sub, weight = FontWeight.Medium,
                family = if (language.isEmpty()) FontFamily.Default else Mono)
            IconButton(onClick = {
                copied = Android.setClipboard(context, text)
                if (!copied) FluxCore.toast("Could not copy the code. Select the lines to copy.")
            }) {
                if (copied) Sym(Ic.check, "Code copied", tint = Tn.green, size = 20.dp)
                else Sym(Ic.copy, "Copy code", tint = Tn.blue, size = 20.dp)
            }
        }
        SelectionContainer {
            LineText(text, Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp), size = 13f, lineHeight = 1.45f, family = Mono)
        }
    }
}

/** The widest column of a table of a message. A longer cell wraps. */
private val TABLE_COL_MAX = 240.dp

/** The narrowest column of a table of a message. */
private val TABLE_COL_MIN = 36.dp

/** The padding of a cell of a table of a message. */
private val TABLE_CELL_PAD = PaddingValues(horizontal = 10.dp, vertical = 7.dp)

/**
 * A table of a message as a grid of cells, with the header row in bold on
 * a tile. Each column is as wide as its widest cell, up to
 * [TABLE_COL_MAX], and a table wider than the screen scrolls to the side.
 * A table that does not parse shows its rows in mono.
 */
@Composable
private fun ThreadTable(text: String, markdown: Boolean = false) {
    val tile = Tn.tileHi
    val link = Tn.blue
    val rows = remember(text, tile, link) {
        parseTable(text)?.map { row -> row.map { if (markdown) markText(it, tile, link, 13f) else AnnotatedString(it) } }
    }
    val frame = Modifier.clip(TileShape).background(Tn.offTile).border(1.dp, Tn.line, TileShape)
    if (rows == null) {
        Box(frame.horizontalScroll(rememberScrollState())) {
            SelectionContainer {
                BasicText(
                    text, Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                    style = TextStyle(color = Tn.text, fontSize = 11.sp, lineHeight = 15.sp, fontFamily = Mono, lineHeightStyle = FullLines),
                    softWrap = false,
                )
            }
        }
        return
    }
    val style = TextStyle(color = Tn.text, fontSize = 13.sp, lineHeight = 18.sp, lineHeightStyle = FullLines)
    val head = style.copy(fontWeight = FontWeight.SemiBold)
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val pad = TABLE_CELL_PAD.calculateLeftPadding(LayoutDirection.Ltr) * 2
    val widths = remember(rows, density) {
        List(rows[0].size) { c ->
            val widest = rows.withIndex().maxOf { (r, row) -> measurer.measure(row[c], if (r == 0) head else style, softWrap = false).size.width }
            (with(density) { widest.toDp() } + pad + 1.dp).coerceIn(TABLE_COL_MIN, TABLE_COL_MAX)
        }
    }
    Box(frame.horizontalScroll(rememberScrollState())) {
        SelectionContainer {
            val total = widths.fold(0.dp) { a, w -> a + w } + (widths.size - 1).dp
            Column(Modifier.width(total)) {
                rows.forEachIndexed { r, row ->
                    if (r > 0) Box(Modifier.fillMaxWidth().height(1.dp).background(Tn.line))
                    Row(Modifier.height(IntrinsicSize.Min).then(if (r == 0) Modifier.background(Tn.tile) else Modifier)) {
                        row.forEachIndexed { c, cell ->
                            if (c > 0) Box(Modifier.width(1.dp).fillMaxHeight().background(Tn.line))
                            BasicText(cell, Modifier.width(widths[c]).padding(TABLE_CELL_PAD).semantics { if (r == 0) heading() }, style = if (r == 0) head else style)
                        }
                    }
                }
            }
        }
    }
}

/** The text of a message, with paths and code in mono on a tile. */
@Composable
private fun MessageText(text: String, heading: Boolean) {
    val tile = Tn.tile
    val styled = remember(text, tile) {
        buildAnnotatedString {
            val code = SpanStyle(fontFamily = Mono, fontSize = 12.sp, background = tile)
            fun prose(value: String) {
                var at = 0
                for (m in codeToken.findAll(value)) {
                    append(value.substring(at, m.range.first))
                    withStyle(code) { append(m.value.removeSurrounding("`")) }
                    at = m.range.last + 1
                }
                append(value.substring(at))
            }
            var at = 0
            for (m in inlineToken.findAll(text)) {
                prose(text.substring(at, m.range.first))
                if (m.value.startsWith('`')) {
                    withStyle(code) { append(m.value.removeSurrounding("`")) }
                } else {
                    withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { prose(m.groupValues[1]) }
                }
                at = m.range.last + 1
            }
            prose(text.substring(at))
        }
    }
    SelectionContainer {
        val m = Modifier.fillMaxWidth().padding(horizontal = 2.dp)
        if (heading) LineText(styled, m.semantics { heading() }, size = 16f, lineHeight = 1.35f, weight = FontWeight.SemiBold)
        else LineText(styled, m, size = 14f, lineHeight = 1.5f)
    }
}

/**
 * A tool call: a mark, the name of the tool, and its arguments in 1 row,
 * and the result under it while [open]. A tap opens and closes the result.
 * A tool that [running] shows a turning ring.
 */
@Composable
internal fun ThreadTool(b: ThreadBlock.Tool, running: Boolean, open: Boolean, onToggle: () -> Unit) {
    Column(Modifier.fillMaxWidth().threadCard()) { ToolRow(b, running, open, onToggle) }
}

/** The frame of a tool call and of the other cards of the thread. */
@Composable
private fun Modifier.threadCard(): Modifier = clip(CardShape).background(Tn.offTile).border(1.dp, Tn.line, CardShape)

private val CardShape = RoundedCornerShape(12.dp)

/** The row of a tool call with its result, in [ThreadTool] and [ThreadSteps]. */
@Composable
private fun ToolRow(b: ThreadBlock.Tool, running: Boolean, open: Boolean, onToggle: () -> Unit) {
    val hasResult = b.result.isNotEmpty()
    // A session log knows its tools, so a call without arguments shows only its name.
    val args = b.args.ifBlank { if (open || b.state != null) "" else b.result.firstOrNull().orEmpty() }
    // The row shows 1 line of a long command, and an open row shows all lines.
    val more = hasResult || (b.state != null && (args.contains('\n') || args.length > TOOL_ARGS_FOLD))
    val toggle = if (!more) Modifier else Modifier
        .clickable(onClickLabel = if (open) "Hide the result" else "Show the result", role = Role.Button, onClick = onToggle)
        .semantics { stateDescription = if (open) "Expanded" else "Collapsed" }
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).then(toggle).padding(horizontal = 12.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
        when {
            b.failed -> Sym(Ic.close, "Failed", tint = Tn.red, size = 16.dp)
            running -> RingSpinner(16.dp, Modifier.semantics { contentDescription = "Running" })
            // The log has no result of a call that the user stopped or that waits for an approval.
            b.state == ToolState.Running -> Box(Modifier.size(16.dp).semantics { contentDescription = "No result" }, contentAlignment = Alignment.Center) {
                Box(Modifier.size(8.dp).border(1.5.dp, Tn.sub, CircleShape))
            }
            else -> Sym(Ic.check, "Done", tint = Tn.green, size = 16.dp)
        }
        val label = buildAnnotatedString {
            withStyle(SpanStyle(color = Tn.text, fontWeight = FontWeight.Bold)) { append(b.name) }
            if (args.isNotEmpty()) append("  $args")
        }
        val lines = if (more && !open) 2 else Int.MAX_VALUE
        SelectionContainer(Modifier.weight(1f)) {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                if (b.note.isNotEmpty()) {
                    // The words of the agent say more than the name of the tool.
                    LineText(b.note, size = 13f, lineHeight = 1.4f, maxLines = lines)
                    if (args.isNotEmpty()) LineText(args, size = 12f, lineHeight = 1.45f, color = Tn.sub, family = Mono, maxLines = if (open) lines else 1)
                } else {
                    LineText(label, size = 12f, lineHeight = 1.45f, color = Tn.sub, family = Mono, maxLines = lines)
                }
            }
        }
        if (more) Sym(if (open) Ic.collapse else Ic.expand, tint = Tn.sub, size = 18.dp)
    }
    if (open && hasResult) {
        // The added and removed lines of an edit have the colors of a diff.
        val edit = b.change != null || b.name in EDIT_NAMES
        val green = Tn.green
        val red = Tn.red
        val result = remember(b.result, edit, green, red) {
            buildAnnotatedString {
                b.result.forEachIndexed { i, l ->
                    if (i > 0) append("\n")
                    when (if (edit) changeMark(l) else null) {
                        '+' -> withStyle(SpanStyle(color = green)) { append(l) }
                        '-' -> withStyle(SpanStyle(color = red)) { append(l) }
                        else -> append(l)
                    }
                }
            }
        }
        Box(Modifier.fillMaxWidth().height(1.dp).background(Tn.line))
        SelectionContainer {
            LineText(result, Modifier.padding(horizontal = 12.dp, vertical = 10.dp), size = 12f, lineHeight = 1.45f, color = Tn.sub, family = Mono)
        }
    }
}

/** Longer arguments of a tool call in a session log fold to 2 lines. */
private const val TOOL_ARGS_FOLD = 80

/**
 * The finished tool calls between 2 messages, as 1 row that says what they
 * did. A tap opens the calls, and a tap on a call opens its result.
 * [opened] tells which calls are open, by ID.
 */
@Composable
internal fun ThreadSteps(b: ThreadBlock.Steps, open: Boolean, onToggle: () -> Unit, opened: (String) -> Boolean, onCall: (String) -> Unit) {
    val failed = b.tools.count { it.failed }
    Column(Modifier.fillMaxWidth().threadCard()) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp)
                .clickable(onClickLabel = if (open) "Hide the steps" else "Show the steps", role = Role.Button, onClick = onToggle)
                .semantics { stateDescription = if (open) "Expanded" else "Collapsed" }.padding(horizontal = 12.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Sym(Ic.check, "Done", tint = Tn.green, size = 16.dp)
            val text = buildAnnotatedString {
                append(remember(b) { stepsText(b.tools) })
                if (failed > 0) withStyle(SpanStyle(color = Tn.red)) { append(" · $failed failed") }
            }
            LineText(text, Modifier.weight(1f), size = 13f, lineHeight = 1.4f, color = Tn.sub)
            Sym(if (open) Ic.collapse else Ic.expand, tint = Tn.sub, size = 18.dp)
        }
        if (open) for (t in b.tools) {
            Box(Modifier.fillMaxWidth().height(1.dp).background(Tn.line))
            ToolRow(t, running = false, open = opened(t.id)) { onCall(t.id) }
        }
    }
}

/** The plan of the agent: its steps, with a mark for the finished steps and the current step. */
@Composable
internal fun ThreadPlan(b: ThreadBlock.Plan, working: Boolean) {
    Column(Modifier.fillMaxWidth().threadCard().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            T("Plan", Modifier.weight(1f), size = 13, weight = FontWeight.SemiBold)
            T("${b.steps.count { it.state == ToolState.Done }} of ${b.steps.size}", size = 12, color = Tn.sub, family = Mono)
        }
        for (s in b.steps) {
            val name = when (s.state) {
                ToolState.Done -> "Done"
                ToolState.Running -> "In progress"
                else -> "Open"
            }
            Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) { stateDescription = name }, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Box(Modifier.size(16.dp, 20.dp), contentAlignment = Alignment.Center) {
                    when {
                        s.state == ToolState.Done -> Sym(Ic.check, tint = Tn.green, size = 16.dp)
                        s.state == ToolState.Running && working -> RingSpinner(14.dp)
                        else -> Box(Modifier.size(10.dp).border(1.5.dp, if (s.state == ToolState.Running) Tn.blue else Tn.sub, CircleShape))
                    }
                }
                LineText(s.text, Modifier.weight(1f), size = 13f, lineHeight = 1.5f, color = if (s.state == ToolState.Running) Tn.text else Tn.sub)
            }
        }
    }
}

/** An event of the session: a line in the middle, or a red card for an error. */
@Composable
internal fun ThreadNote(b: ThreadBlock.Note) {
    if (!b.failed) {
        T(b.text, Modifier.fillMaxWidth().padding(vertical = 2.dp), size = 12, color = Tn.sub, align = TextAlign.Center)
        return
    }
    Row(
        Modifier.fillMaxWidth().clip(CardShape).background(Tn.offTile).border(1.dp, Tn.red, CardShape).padding(12.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Sym(Ic.error, "Error", tint = Tn.red, size = 18.dp)
        SelectionContainer(Modifier.weight(1f)) { LineText(b.text, size = 13f, lineHeight = 1.4f) }
    }
}

/** The row at the start of a thread whose session has older items. */
@Composable
internal fun ThreadOlder(loading: Boolean, onClick: () -> Unit) {
    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        if (loading) RingSpinner(18.dp, Modifier.padding(vertical = 9.dp).semantics { contentDescription = "Older messages load" })
        else TextAction("Show older messages", onClick, size = 13)
    }
}

// ───────────────────────── Markdown ─────────────────────────

/** A message of a session log, from its Markdown source. */
@Composable
internal fun ThreadMarkdown(text: String) {
    val parts = remember(text) { markdownParts(text) }
    // The selection can go over all text of the message.
    SelectionContainer {
        Column(Modifier.fillMaxWidth()) {
            parts.forEachIndexed { i, p ->
                val before = parts.getOrNull(i - 1)
                if (before != null) Spacer(Modifier.height(if (p is MarkPart.Item && before is MarkPart.Item) 4.dp else if (p is MarkPart.Text && p.level > 0) 14.dp else 8.dp))
                when (p) {
                    is MarkPart.Text -> MarkText(
                        p.text, Modifier.fillMaxWidth().padding(horizontal = 2.dp).then(if (p.level > 0) Modifier.semantics { heading() } else Modifier),
                        size = when (p.level) { 1 -> 18f; 2 -> 16f; 0 -> 14f; else -> 15f },
                        weight = if (p.level > 0) FontWeight.SemiBold else FontWeight.Normal,
                    )
                    is MarkPart.Item -> Row(Modifier.fillMaxWidth().padding(start = 2.dp + 16.dp * p.depth, end = 2.dp)) {
                        // The numbers line up at their points.
                        LineText(p.marker, Modifier.widthIn(min = if (p.marker[0].isDigit()) 22.dp else 16.dp).padding(end = 6.dp), size = 14f, lineHeight = 1.5f, color = Tn.sub)
                        MarkText(p.text, Modifier.weight(1f))
                    }
                    is MarkPart.Quote -> Row(Modifier.fillMaxWidth().padding(horizontal = 2.dp).height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Box(Modifier.width(3.dp).fillMaxHeight().clip(CircleShape).background(Tn.lineHi))
                        MarkText(p.text, Modifier.weight(1f), color = Tn.sub)
                    }
                    is MarkPart.Code -> ThreadCode(p.text, p.language)
                    is MarkPart.Table -> ThreadTable(p.text, markdown = true)
                    MarkPart.Rule -> Box(Modifier.fillMaxWidth().padding(vertical = 4.dp).height(1.dp).background(Tn.line))
                }
            }
        }
    }
}

/** Text with the inline styles of Markdown. A tap on a web address opens it. */
@Composable
private fun MarkText(text: String, modifier: Modifier, size: Float = 14f, weight: FontWeight = FontWeight.Normal, color: Color = Tn.text) {
    val tile = Tn.tile
    val link = Tn.blue
    val styled = remember(text, tile, link, size) { markText(text, tile, link, size) }
    LineText(styled, modifier, size = size, lineHeight = if (size > 15f) 1.35f else 1.5f, weight = weight, color = color)
}

/** The [text] of a Markdown line with its styles: code on [tile], and links in the color [link]. */
private fun markText(text: String, tile: Color, link: Color, size: Float): AnnotatedString = buildAnnotatedString {
    for (s in markdownSpans(text)) {
        val style = SpanStyle(
            color = if (s.url != null) link else Color.Unspecified,
            fontWeight = if (s.bold) FontWeight.SemiBold else null,
            fontStyle = if (s.italic) FontStyle.Italic else null,
            fontFamily = if (s.code) Mono else null,
            fontSize = if (s.code) (size - 1.5f).sp else TextUnit.Unspecified,
            background = if (s.code) tile else Color.Unspecified,
            textDecoration = if (s.strike) TextDecoration.LineThrough else null,
        )
        val from = length
        withStyle(style) { append(s.text) }
        s.url?.let { addLink(LinkAnnotation.Url(it), from, length) }
    }
}

/** The names of the tools that change a file, for the colors of their result. */
private val EDIT_NAMES = setOf("Edit", "Update", "Write", "MultiEdit", "Delete", "Edited", "Added", "Deleted")

/** The summary of a run of file edits: the files with their counts. A tap opens the changes when [onReview] is set. */
@Composable
internal fun ThreadChanges(b: ThreadBlock.Changes, onReview: (() -> Unit)?) {
    val shape = RoundedCornerShape(12.dp)
    var m = Modifier.fillMaxWidth().clip(shape).background(Tn.tile).border(1.dp, Tn.line, shape)
    if (onReview != null) m = m.clickable(onClickLabel = "Review the changes", role = Role.Button, onClick = onReview)
    Column(m.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        // The row is as high as the line box of the icon in the design.
        Row(Modifier.fillMaxWidth().heightIn(min = 22.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Sym(Ic.diff, tint = Tn.magenta, size = 18.dp)
            T(if (b.files.size == 1) "Changed 1 file" else "Changed ${b.files.size} files", Modifier.weight(1f), size = 13, weight = FontWeight.SemiBold)
            T("+${b.added}", size = 12, color = Tn.green, family = Mono)
            if (b.removed > 0) T("−${b.removed}", size = 12, color = Tn.red, family = Mono)
        }
        for (f in b.files) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                LineText(f.path, Modifier.weight(1f), size = 12f, lineHeight = MONO_LINE, color = Tn.sub, family = Mono)
                LineText("+${f.added}", size = 11f, lineHeight = MONO_LINE, color = Tn.green, family = Mono)
                if (f.removed > 0) LineText("−${f.removed}", size = 11f, lineHeight = MONO_LINE, color = Tn.red, family = Mono)
            }
        }
        if (onReview != null) T("Review changes", size = 13, color = Tn.blue, weight = FontWeight.SemiBold)
    }
}

/** The most lines of a prompt that show without a fold. */
private const val PROMPT_FOLD_LINES = 12

/**
 * A prompt or an answer of the user: a bubble at the right, with the names
 * of its [files] above it, and [meta] under it when it is set. A long
 * prompt folds, and a tap on Show all opens it.
 */
@Composable
internal fun ThreadYou(text: String, meta: String?, files: List<String> = emptyList()) {
    var all by rememberSaveable(text) { mutableStateOf(false) }
    var long by remember(text) { mutableStateOf(false) }
    BoxWithConstraints(Modifier.fillMaxWidth(), contentAlignment = Alignment.CenterEnd) {
        Column(Modifier.widthIn(max = maxWidth * 0.8f), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (files.isNotEmpty()) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (f in files) FileChip(f)
                }
            }
            val shape = RoundedCornerShape(16.dp, 16.dp, 4.dp, 16.dp)
            if (text.isNotEmpty()) SelectionContainer {
                LineText(
                    AnnotatedString(text), Modifier.clip(shape).background(Tn.accentTile).border(1.dp, Tn.lineHi, shape).padding(horizontal = 14.dp, vertical = 8.dp),
                    size = 14f, lineHeight = 1.4f, maxLines = if (all) Int.MAX_VALUE else PROMPT_FOLD_LINES,
                    onLayout = { if (it.hasVisualOverflow) long = true },
                )
            }
            if (long) TextAction(if (all) "Show less" else "Show all", { all = !all }, size = 12, height = 28.dp)
            if (meta != null) LineText(meta, size = 10.5f, lineHeight = MONO_LINE, color = Tn.sub, family = Mono)
        }
    }
}

/** The name of a file that the user attached to a prompt. */
@Composable
private fun FileChip(name: String) {
    val shape = RoundedCornerShape(10.dp)
    val picture = imageName.containsMatchIn(name)
    Row(
        Modifier.clip(shape).background(Tn.offTile).border(1.dp, Tn.line, shape).padding(horizontal = 10.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym(if (picture) Ic.image else Ic.file, tint = Tn.blue, size = 16.dp)
        T(name, size = 12, maxLines = 1)
    }
}

/** A name of an image, or the count of the images whose names the log does not have, such as "2 images". */
private val imageName = Regex("""(?i)(^\d+ images?$|\.(png|jpe?g|webp|gif|heic|bmp|avif)$)""")

/**
 * The line at the end of the thread of an agent that waits for the user.
 * The arrow points to the dock: down on a phone, and to the side in a wide
 * window, where the dock is at the end of the screen.
 */
@Composable
internal fun ThreadWaiting() {
    val turn = when {
        !sideDock() -> 0f
        LocalLayoutDirection.current == LayoutDirection.Ltr -> -90f
        else -> 90f
    }
    Row(
        Modifier.fillMaxWidth().padding(top = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        PulseDot(Tn.red)
        T("Waiting for you", size = 12, color = Tn.red)
        Box(Modifier.height(20.dp), contentAlignment = Alignment.Center) { Sym(Ic.south, tint = Tn.red, size = 16.dp, modifier = Modifier.rotate(turn)) }
    }
}

/** The line at the end of the thread of an agent that finished, with the time of its turn when the output shows it. */
@Composable
internal fun ThreadDone(worked: String) {
    Row(
        Modifier.fillMaxWidth().padding(top = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.height(20.dp), contentAlignment = Alignment.Center) { Sym(Ic.checkCircle, tint = Tn.green, size = 16.dp) }
        T(doneText(worked), size = 12, color = Tn.green)
    }
}

/** "Done", with the time of the last turn when it is known. */
internal fun doneText(worked: String): String = if (worked.isEmpty()) "Done" else "Done in $worked"

/** Output lines that the thread does not know, as a small terminal. */
@Composable
internal fun ThreadRaw(lines: List<TermLine>) {
    val shape = RoundedCornerShape(12.dp)
    BoxWithConstraints(Modifier.fillMaxWidth().clip(shape).background(Tn.offTile).border(1.dp, Tn.line, shape).padding(vertical = 10.dp)) {
        val width = maxWidth
        SelectionContainer { Column { TermLines(lines, width) } }
    }
}

/** The most lines of a first raw block that show without a fold, see [ThreadEarlier]. */
internal const val EARLIER_FOLD_LINES = 6

/**
 * The output at the start of the thread whose block started before the
 * oldest line of the read, as a card that opens and closes with a tap.
 */
@Composable
internal fun ThreadEarlier(lines: List<TermLine>, open: Boolean, onToggle: () -> Unit) {
    val shape = RoundedCornerShape(12.dp)
    Column(
        Modifier.fillMaxWidth().clip(shape).background(Tn.offTile).border(1.dp, Tn.line, shape),
    ) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp)
                .clickable(onClickLabel = if (open) "Hide the earlier output" else "Show the earlier output", role = Role.Button, onClick = onToggle)
                .semantics { stateDescription = if (open) "Expanded" else "Collapsed" }.padding(horizontal = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            T("Earlier output", size = 12, weight = FontWeight.Bold, family = Mono, maxLines = 1)
            T("${lines.size} lines", Modifier.weight(1f), size = 12, color = Tn.sub, family = Mono, maxLines = 1)
            Sym(if (open) Ic.collapse else Ic.expand, tint = Tn.sub, size = 18.dp)
        }
        if (open) {
            BoxWithConstraints(Modifier.fillMaxWidth().padding(bottom = 10.dp)) {
                val width = maxWidth
                SelectionContainer { Column { TermLines(lines, width) } }
            }
        }
    }
}

// ───────────────────────── Changes sheet ─────────────────────────

/**
 * The changes of the repository of an agent in a sheet: each file with its
 * counts and its diff lines in color. [files] is null while the diff loads.
 * [problem] tells why no diff shows.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ChangesSheet(files: List<DiffFile>?, problem: String?, truncated: Boolean, onDismiss: () -> Unit) {
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheet,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = Tn.tile,
        contentColor = Tn.text,
        scrimColor = Color(0x99080808),
        dragHandle = {
            Box(Modifier.fillMaxWidth().padding(top = 10.dp, bottom = 4.dp), contentAlignment = Alignment.Center) {
                Box(Modifier.size(32.dp, 4.dp).clip(RoundedCornerShape(2.dp)).background(Tn.lineHi))
            }
        },
    ) {
        Column(Modifier.fillMaxWidth().fillMaxHeight(0.82f)) {
            Row(
                Modifier.fillMaxWidth().padding(start = 18.dp, end = 8.dp, top = 4.dp, bottom = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                T("Changes", Modifier.weight(1f).semantics { heading() }, size = 17, weight = FontWeight.SemiBold)
                if (!files.isNullOrEmpty()) {
                    T("+${files.sumOf { it.added }}", size = 12, color = Tn.green, family = Mono)
                    T("−${files.sumOf { it.removed }}", size = 12, color = Tn.red, family = Mono)
                }
                Box(
                    Modifier.size(48.dp).clip(CircleShape).clickable(onClickLabel = "Close", role = Role.Button, onClick = onDismiss)
                        .semantics { contentDescription = "Close" },
                    contentAlignment = Alignment.Center,
                ) { Sym(Ic.close, tint = Tn.sub, size = 22.dp) }
            }
            Column(
                Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(start = 12.dp, end = 12.dp, bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                when {
                    files == null -> LineSkeleton("Reading the changes", Modifier.padding(6.dp), lines = listOf(0.7f, 0.9f, 0.5f, 0.8f))
                    files.isEmpty() -> T(problem ?: "No changes in this repository.", Modifier.padding(horizontal = 6.dp), size = 14, color = Tn.sub)
                    else -> {
                        if (truncated) T("The diff is longer than the preview limit. Older files are cut.", Modifier.padding(horizontal = 6.dp), size = 12, color = Tn.sub)
                        for (f in files) DiffCard(f)
                    }
                }
            }
        }
    }
}

/** A file of the changes: its path and counts, then its diff lines. */
@Composable
private fun DiffCard(f: DiffFile) {
    val shape = RoundedCornerShape(12.dp)
    val style = TextStyle(fontFamily = Mono, fontSize = 11.sp, lineHeight = 17.sp, lineHeightStyle = FullLines)
    Column(Modifier.fillMaxWidth().clip(shape).background(Tn.bg).border(1.dp, Tn.line, shape)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 9.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            BasicText(f.path, Modifier.weight(1f), style = style.copy(color = Tn.text, fontWeight = FontWeight.Medium))
            BasicText("+${f.added}", style = style.copy(color = Tn.green, fontWeight = FontWeight.Medium))
            if (f.removed > 0) BasicText("−${f.removed}", style = style.copy(color = Tn.red, fontWeight = FontWeight.Medium))
        }
        Box(Modifier.fillMaxWidth().height(1.dp).background(Tn.line))
        val colors = Tn
        val text = remember(f, colors) {
            buildAnnotatedString {
                f.lines.forEachIndexed { i, l ->
                    if (i > 0) append("\n")
                    val c = when (l.kind) {
                        DiffLineKind.Hunk -> colors.cyan
                        DiffLineKind.Added -> colors.green
                        DiffLineKind.Removed -> colors.red
                        DiffLineKind.Context -> colors.sub
                    }
                    withStyle(SpanStyle(color = c)) { append(l.text) }
                }
            }
        }
        SelectionContainer {
            BasicText(text, Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp), style = style.copy(color = Tn.sub))
        }
    }
}

// ───────────────────────── Keys ─────────────────────────

/** A key of the key rows of the agent screen: mono on a small tile. [accent] marks the digits of the choices. */
@Composable
internal fun SmallKey(
    label: String,
    description: String,
    modifier: Modifier,
    accent: Boolean = false,
    enabled: Boolean = true,
    fill: Color = Tn.tile,
    weight: FontWeight = FontWeight.SemiBold,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(8.dp)
    Box(
        modifier.fillMaxHeight().alpha(if (enabled) 1f else DimAlpha).clip(shape)
            .background(if (accent) Tn.accentTile else fill)
            .border(1.dp, if (accent) Tn.blue else Tn.line, shape)
            .clickable(enabled = enabled, onClickLabel = description, role = Role.Button, onClick = onClick)
            .clearAndSetSemantics { contentDescription = description },
        contentAlignment = Alignment.Center,
    ) {
        T(label, size = 12, color = if (accent) Tn.blue else Tn.sub, weight = weight, family = Mono, maxLines = 1, fit = true)
    }
}

/** The space of the design between the keys of a key row. */
internal val SmallKeyGap = 6.dp

/** The padding of the dock of the agent screen. */
internal val DockPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 14.dp, bottom = 8.dp)
