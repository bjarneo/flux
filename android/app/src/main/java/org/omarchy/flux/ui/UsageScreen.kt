package org.omarchy.flux.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import org.omarchy.flux.core.DeviceUi
import org.omarchy.flux.core.FluxCore
import org.omarchy.flux.core.HerdrSync
import org.omarchy.flux.core.UsageLimit
import org.omarchy.flux.core.UsageProvider
import org.omarchy.flux.core.formatTokens
import java.time.OffsetDateTime
import java.util.Locale

/** How long an updated usage stays current before the card names its age. */
private const val USAGE_OLD_MS = 60 * 60_000L

/**
 * The AI agent usage of 1 computer, as the Omarchy Agents widget shows it.
 * The screen reads the usage when it opens, and the refresh key reads it
 * again. The limits, the tokens of today, of the last 7 days, and of all
 * time, and the models that used the most tokens show for each provider,
 * with the time that a limit resets.
 */
@Composable
fun TiledUsageScreen(d: DeviceUi, onBack: () -> Unit) {
    var refresh by rememberSaveable(d.id) { mutableStateOf(0) }
    LaunchedEffect(d.id, d.online, refresh) {
        if (d.online) HerdrSync.usage(FluxCore, d.id)
    }
    UsageScreen(d, onBack) { refresh++ }
}

/** The usage screen of [d]. [onRefresh] reads the usage again. */
@Composable
fun UsageScreen(d: DeviceUi, onBack: () -> Unit, onRefresh: () -> Unit) {
    val usage = d.herdrUsage
    val agents = d.herdr?.agents?.size ?: 0
    val context = "on ${d.name} · $agents ${if (agents == 1) "agent" else "agents"}"
    Column(Modifier.fillMaxSize()) {
        Box(Modifier.padding(horizontal = TiledGutter)) {
            ScreenHeader("AI usage", context, onBack, trailing = {
                if (usage?.loading == true) {
                    SquareSpinner("Reading the AI usage")
                } else {
                    SquareButton(Ic.refresh, "Refresh the AI usage", onRefresh, enabled = d.online)
                }
            })
        }
        CappedScrollColumn(Modifier.weight(1f), bottom = 96.dp) {
            when {
                !d.online -> NotReachable(d, "The AI usage")
                usage == null || (usage.loading && usage.providers.isEmpty()) ->
                    LineSkeleton(
                        "Reading the AI usage of ${d.name}",
                        Modifier.padding(4.dp),
                        lines = listOf(0.55f, 0.9f, 0.7f, 0.8f, 0.45f),
                    )
                usage.error != null && usage.providers.isEmpty() -> UsageError(usage.error, onRefresh)
                usage.providers.isEmpty() -> EmptyState(
                    Ic.agent,
                    "No AI usage yet",
                    "On ${d.name}, the Omarchy Agents widget writes the usage of each agent. " +
                        "Run omarchy agent usage-update on ${d.name} to write it now.",
                    Modifier.padding(top = 48.dp),
                    action = { FluxButton("Retry", onRefresh, kind = ButtonKind.Tonal, icon = Ic.refresh) },
                )
                else -> Column(verticalArrangement = Arrangement.spacedBy(TileGap)) {
                    if (usage.error != null) UsageInlineError(usage.error, onRefresh)
                    for (p in usage.providers) UsageCard(p)
                    if (usage.loading) {
                        T("Reading the AI usage…", Modifier.padding(start = 4.dp, top = 4.dp), size = 12, color = Tn.sub)
                    }
                }
            }
        }
    }
}

/**
 * The usage of 1 provider: its name and plan, its status, its limits with
 * the time that each resets, its tokens, and the models that used the most
 * tokens. A stale answer says so, and an old one names its age.
 */
@Composable
fun UsageCard(p: UsageProvider, modifier: Modifier = Modifier) {
    val clock by rememberTicker(30_000L)
    val updated = remember(p.updatedAt) { isoMillis(p.updatedAt) }
    val age = updated?.let { clock - it }
    Tile(
        modifier.fillMaxWidth(),
        container = Tn.tile,
        border = BorderStroke(1.dp, Tn.line),
        padding = PaddingValues(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            T(p.name, Modifier.weight(1f), size = 16, weight = FontWeight.SemiBold, maxLines = 1)
            if (p.tier.isNotEmpty()) TierChip(p.tier)
        }
        if (p.status.isNotEmpty()) T(p.status, size = 13, color = Tn.sub, lineHeight = 1.3f)
        if (p.authHelp.isNotEmpty()) T(p.authHelp, size = 12, color = Tn.sub, lineHeight = 1.3f)
        if (p.limits.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                for (limit in p.limits) UsageLimitRow(limit)
            }
        }
        UsageStats(p)
        if (p.topModels.isNotEmpty()) {
            ListHeader("Top models")
            for (m in p.topModels) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    T(m.name, Modifier.weight(1f), size = 12, color = Tn.sub, family = Mono, maxLines = 1)
                    T(formatTokens(m.tokens), size = 12, color = Tn.sub, family = Mono, maxLines = 1)
                }
            }
        }
        if (p.stale || (age != null && age > USAGE_OLD_MS)) {
            val note = buildString {
                append(if (p.stale) "This usage is stale." else "This usage is old.")
                if (updated != null && age != null) append(" Updated ${agoText(updated, clock)}.")
            }
            T(note, size = 12, color = Tn.yellow, lineHeight = 1.3f)
        }
    }
}

/** One limit: its window, the rounded percent, the bar, and the time that it resets. A past reset shows 0% and Resets now. */
@Composable
private fun UsageLimitRow(limit: UsageLimit) {
    val now by rememberTicker(1_000L)
    val reset = remember(limit.resetsAt) { isoMillis(limit.resetsAt) }
    val remaining = reset?.let { it - now }
    val past = remaining != null && remaining <= 0
    val fraction = if (past) 0.0 else limit.percent.coerceIn(0.0, 1.0)
    val color = limitColor(fraction)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            T(limit.title, Modifier.weight(1f), size = 13, weight = FontWeight.Medium, maxLines = 1)
            T("${Math.round(fraction * 100)}%", size = 13, color = color, weight = FontWeight.SemiBold, family = Mono)
        }
        Box(Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(3.dp)).background(Tn.line)) {
            LineFill(fraction.toFloat(), color, Modifier.fillMaxHeight())
        }
        if (reset != null && remaining != null) {
            T(
                if (past) "Resets now" else "Resets in ${resetIn(remaining)}",
                size = 11, color = Tn.sub, family = Mono,
            )
        }
    }
}

/** The tokens of today, of the last 7 days, and of all time, with the counts that the panel keeps. */
@Composable
private fun UsageStats(p: UsageProvider) {
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        ListHeader("Today")
        T(formatTokens(p.today.tokens), size = 20, weight = FontWeight.SemiBold, family = Mono)
        CountLine(p.today.prompts, p.today.sessions, p.today.activeDays)
        ListHeader("Last 7 days")
        T(formatTokens(p.week.tokens), size = 20, weight = FontWeight.SemiBold, family = Mono)
        ListHeader("All time")
        T(formatTokens(p.total.tokens), size = 20, weight = FontWeight.SemiBold, family = Mono)
        CountLine(p.total.prompts, p.total.sessions, p.total.activeDays)
    }
}

/** The counts under a token value, such as "33 prompts · 5 sessions". */
@Composable
private fun CountLine(prompts: Long, sessions: Long, activeDays: Long) {
    val parts = listOfNotNull(
        count(prompts, "prompt"),
        count(sessions, "session"),
        count(activeDays, "active day"),
    )
    if (parts.isNotEmpty()) T(parts.joinToString(" · "), size = 12, color = Tn.sub, lineHeight = 1.3f)
}

/** "33 prompts" for a count that is not 0, or null. */
private fun count(n: Long, word: String): String? =
    if (n <= 0) null else "${String.format(Locale.US, "%,d", n)} $word${if (n == 1L) "" else "s"}"

/** The color of a limit: red at the end, yellow near it, and the accent below. */
@Composable
@androidx.compose.runtime.ReadOnlyComposable
private fun limitColor(fraction: Double): Color = when {
    fraction >= 0.9 -> Tn.red
    fraction >= 0.75 -> Tn.yellow
    else -> Tn.blue
}

/** The window of a [limit] in its chip. */
@Composable
private fun TierChip(text: String) {
    T(
        text,
        Modifier.clip(RoundedCornerShape(6.dp)).background(Tn.line).padding(horizontal = 8.dp, vertical = 2.dp),
        size = 11, color = Tn.sub, weight = FontWeight.Medium, family = Mono, maxLines = 1,
    )
}

/** The error of a usage request, with a key that reads it again. */
@Composable
private fun UsageError(error: String, onRetry: () -> Unit) {
    Tile(
        Modifier.fillMaxWidth(),
        container = Tn.tile,
        border = BorderStroke(1.dp, Tn.red),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        T("The AI usage did not load", size = 14, weight = FontWeight.SemiBold)
        T(error, size = 13, color = Tn.sub, lineHeight = 1.3f)
        FluxButton("Retry", onRetry, kind = ButtonKind.Outlined, icon = Ic.refresh)
    }
}

/**
 * A failed refresh while the last numbers stay on screen. It names the
 * error and offers a retry without taking the place of the cards.
 */
@Composable
private fun UsageInlineError(error: String, onRetry: () -> Unit) {
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T("The last refresh failed.", size = 12, color = Tn.yellow, weight = FontWeight.Medium)
            T(error, size = 12, color = Tn.sub, lineHeight = 1.3f)
        }
        FluxButton("Retry", onRetry, kind = ButtonKind.Text, icon = Ic.refresh)
    }
}

/**
 * The usage of the agent of an agent screen, in a sheet. [provider] is the
 * usage of that agent, or null when the computer reports none. [loading]
 * and [error] are the state of the request, and [onRetry] reads it again.
 */
@Composable
fun UsageSheet(
    provider: UsageProvider?,
    loading: Boolean,
    error: String?,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
) {
    FluxSheet(onDismiss) {
        Column(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            ListHeader("AI usage")
            when {
                provider != null -> {
                    UsageCard(provider)
                    if (loading) T("Reading the AI usage…", Modifier.padding(start = 4.dp, top = 4.dp), size = 12, color = Tn.sub)
                    if (error != null) UsageInlineError(error, onRetry)
                    FluxButton("Refresh", onRetry, kind = ButtonKind.Text, icon = Ic.refresh, enabled = !loading)
                }
                loading -> LineSkeleton("Reading the AI usage", Modifier.padding(vertical = 8.dp))
                error != null -> UsageError(error, onRetry)
                else -> T(
                    "No AI usage for this agent. On the computer, the Omarchy Agents widget writes the usage. " +
                        "Run omarchy agent usage-update there to write it now.",
                    Modifier.padding(start = 4.dp, top = 4.dp), size = 13, color = Tn.sub, lineHeight = 1.3f,
                )
            }
        }
    }
}

/** The time [ms] in milliseconds since the epoch, or null for an empty or invalid ISO 8601 text. */
private fun isoMillis(ms: String): Long? =
    if (ms.isEmpty()) null else runCatching { OffsetDateTime.parse(ms).toInstant().toEpochMilli() }.getOrNull()

/** How long until a reset, in short: "45s", "12m", "4h 12m", or "3d 4h". */
private fun resetIn(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return when {
        s < 60 -> "${s}s"
        s < 3600 -> "${s / 60}m"
        s < 86_400 -> "${s / 3600}h ${(s % 3600) / 60}m"
        else -> "${s / 86_400}d ${(s % 86_400) / 3600}h"
    }
}
