package org.omarchy.flux.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import org.omarchy.flux.protocol.bool
import org.omarchy.flux.protocol.long
import org.omarchy.flux.protocol.str
import java.util.Locale

/**
 * One rate limit of a provider. [percent] is a fraction from 0 to 1, and
 * [resetsAt] is an ISO 8601 time, or empty when the limit does not reset.
 */
data class UsageLimit(
    val label: String,
    val title: String = label,
    val percent: Double = 0.0,
    val resetsAt: String = "",
)

/**
 * The prompts, the sessions, the active days, and the tokens of a period.
 * A period that does not count a field leaves it at 0.
 */
data class UsageStat(
    val prompts: Long = 0,
    val sessions: Long = 0,
    val activeDays: Long = 0,
    val tokens: Long = 0,
)

/** The tokens of one day, [date] in the form 2026-11-25. */
data class UsageDay(val date: String, val tokens: Long = 0)

/** The tokens that one model used. [name] is the raw id of the record. */
data class UsageModelStat(val name: String, val tokens: Long = 0)

/**
 * The AI agent usage of one provider, as the Omarchy Agents widget shows
 * it on the computer. [limits] are the rate limits, [today], [week], and
 * [total] count the tokens and the prompts, [days] are the last 7 days,
 * and [topModels] are the models that used the most tokens. [stale] tells
 * that the computer could not read the usage again since [fetchedAt], and
 * [updatedAt] is the ISO 8601 time of the last update.
 */
data class UsageProvider(
    val id: String,
    val name: String = id,
    val tier: String = "",
    val status: String = "",
    val authHelp: String = "",
    val scope: String = "",
    val limits: List<UsageLimit> = emptyList(),
    val stale: Boolean = false,
    val fetchedAt: Long = 0,
    val updatedAt: String = "",
    val today: UsageStat = UsageStat(),
    val week: UsageStat = UsageStat(),
    val total: UsageStat = UsageStat(),
    val days: List<UsageDay> = emptyList(),
    val topModels: List<UsageModelStat> = emptyList(),
)

/**
 * The usage that this phone holds for one computer. [loading] is true while
 * a request waits for its answer, and the last [providers] stay on screen
 * until the answer comes. [error] is why the last request failed.
 */
data class HerdrUsageState(
    val providers: List<UsageProvider> = emptyList(),
    val loading: Boolean = true,
    val error: String? = null,
)

/** The fraction [key] of [this], or null when the field is missing or not a number. */
private fun JsonObject.num(key: String): Double? =
    (this[key] as? JsonPrimitive)?.let { it.doubleOrNull ?: it.contentOrNull?.toDoubleOrNull() }

/** The usage providers of a usage packet, or null for a body that is not a usage answer. */
fun parseHerdrUsage(body: JsonObject): List<UsageProvider>? {
    if (body.str("kind") != "usage") return null
    return (body["providers"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val id = o.str("id")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        UsageProvider(
            id = id,
            name = o.str("name").orEmpty().ifEmpty { id },
            tier = o.str("tier").orEmpty(),
            status = o.str("status").orEmpty(),
            authHelp = o.str("authHelp").orEmpty(),
            scope = o.str("scope").orEmpty(),
            limits = (o["limits"] as? JsonArray).orEmpty().mapNotNull { l ->
                val limit = l as? JsonObject ?: return@mapNotNull null
                val label = limit.str("label").orEmpty()
                UsageLimit(
                    label = label,
                    title = limit.str("title").orEmpty().ifEmpty { label },
                    percent = limit.num("percent") ?: 0.0,
                    resetsAt = limit.str("resetsAt").orEmpty(),
                )
            },
            stale = o.bool("stale") ?: false,
            fetchedAt = o.long("fetchedAt") ?: 0,
            updatedAt = o.str("updatedAt").orEmpty(),
            today = parseUsageStat(o["today"] as? JsonObject),
            week = parseUsageStat(o["week"] as? JsonObject),
            total = parseUsageStat(o["total"] as? JsonObject),
            days = (o["days"] as? JsonArray).orEmpty().mapNotNull { d ->
                val day = d as? JsonObject ?: return@mapNotNull null
                UsageDay(day.str("date").orEmpty(), day.long("tokens") ?: 0)
            },
            topModels = (o["topModels"] as? JsonArray).orEmpty().mapNotNull { m ->
                val model = m as? JsonObject ?: return@mapNotNull null
                val name = model.str("name")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                UsageModelStat(name, model.long("tokens") ?: 0)
            },
        )
    }
}

/** The counts of one period of a provider, or zeros when the packet has none. */
private fun parseUsageStat(o: JsonObject?): UsageStat = UsageStat(
    prompts = o?.long("prompts") ?: 0,
    sessions = o?.long("sessions") ?: 0,
    activeDays = o?.long("activeDays") ?: 0,
    tokens = o?.long("tokens") ?: 0,
)

/** The provider IDs of a limit that the agents panel writes differently from the agent name. */
private val AGENT_PROVIDERS = mapOf(
    "claude" to "claude",
    "codex" to "codex",
    "agy" to "agy",
    "opencode" to "opencode",
)

/**
 * The usage of the agent [kind], or null when the computer reports none.
 * `claude`, `codex`, `agy`, and `opencode` map to the provider of that
 * name, and an opencode agent also takes `opencode-go`. Any other agent
 * takes the provider with the same ID.
 */
fun usageForAgent(kind: String, providers: List<UsageProvider>): UsageProvider? {
    val id = kind.trim().lowercase(Locale.US)
    if (id.isEmpty()) return null
    val provider = AGENT_PROVIDERS[id] ?: id
    providers.firstOrNull { it.id == provider }?.let { return it }
    if (provider == "opencode") return providers.firstOrNull { it.id == "opencode-go" }
    return null
}

/** A token count in short form: 1.2M, 925.4k, or 12,345. */
fun formatTokens(n: Long): String {
    if (n < 0) return "0"
    return when {
        n >= 1_000_000 -> String.format(Locale.US, "%.1fM", n / 1_000_000.0)
        n >= 100_000 -> String.format(Locale.US, "%.1fk", n / 1_000.0)
        else -> String.format(Locale.US, "%,d", n)
    }
}

/**
 * The line under the AI usage row of Chats: the top limit of 1 provider,
 * or the tokens of today of 1 or more providers. Empty when the computer
 * sent none.
 */
fun usageSummary(providers: List<UsageProvider>): String {
    if (providers.isEmpty()) return ""
    if (providers.size == 1) {
        val p = providers.first()
        p.limits.maxByOrNull { it.percent }?.let { limit ->
            return "${p.name} · ${limit.title} ${Math.round(limit.percent.coerceIn(0.0, 1.0) * 100)}%"
        }
        if (p.today.tokens > 0) return "${p.name} · ${formatTokens(p.today.tokens)} tokens today"
        return p.name
    }
    val today = providers.sumOf { it.today.tokens }
    return "${providers.size} providers · ${formatTokens(today)} tokens today"
}
