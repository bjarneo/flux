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
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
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
import org.omarchy.flux.core.changeMark
import org.omarchy.flux.core.messageParts
import org.omarchy.flux.core.parseTable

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
) {
    BasicText(
        text, modifier,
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
private fun ThreadTable(text: String) {
    val rows = remember(text) { parseTable(text) }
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
    val shape = RoundedCornerShape(12.dp)
    val hasResult = b.result.isNotEmpty()
    val args = b.args.ifBlank { if (open) "" else b.result.firstOrNull().orEmpty() }
    val toggle = if (!hasResult) Modifier else Modifier
        .clickable(onClickLabel = if (open) "Hide the result" else "Show the result", role = Role.Button, onClick = onToggle)
        .semantics { stateDescription = if (open) "Expanded" else "Collapsed" }
    Column(
        Modifier.fillMaxWidth().clip(shape).background(Tn.offTile).border(1.dp, Tn.line, shape),
    ) {
        Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).then(toggle).padding(horizontal = 12.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            when {
                b.failed -> Sym(Ic.close, "Failed", tint = Tn.red, size = 16.dp)
                running -> RingSpinner(16.dp, Modifier.semantics { contentDescription = "Running" })
                else -> Sym(Ic.check, "Done", tint = Tn.green, size = 16.dp)
            }
            val label = buildAnnotatedString {
                withStyle(SpanStyle(color = Tn.text, fontWeight = FontWeight.Bold)) { append(b.name) }
                if (args.isNotEmpty()) append("  $args")
            }
            SelectionContainer(Modifier.weight(1f)) {
                LineText(label, size = 12f, lineHeight = 1.45f, color = Tn.sub, family = Mono,
                    maxLines = if (hasResult && !open) 2 else Int.MAX_VALUE)
            }
            if (hasResult) Sym(if (open) Ic.collapse else Ic.expand, tint = Tn.sub, size = 18.dp)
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
            T("−${b.removed}", size = 12, color = Tn.red, family = Mono)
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

/** A prompt or an answer of the user: a bubble at the right, and [meta] under it when it is set. */
@Composable
internal fun ThreadYou(text: String, meta: String?) {
    BoxWithConstraints(Modifier.fillMaxWidth(), contentAlignment = Alignment.CenterEnd) {
        Column(Modifier.widthIn(max = maxWidth * 0.8f), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            val shape = RoundedCornerShape(16.dp, 16.dp, 4.dp, 16.dp)
            SelectionContainer {
                LineText(
                    text, Modifier.clip(shape).background(Tn.accentTile).border(1.dp, Tn.lineHi, shape).padding(horizontal = 14.dp, vertical = 8.dp),
                    size = 14f, lineHeight = 1.4f,
                )
            }
            if (meta != null) LineText(meta, size = 10.5f, lineHeight = MONO_LINE, color = Tn.sub, family = Mono)
        }
    }
}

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
