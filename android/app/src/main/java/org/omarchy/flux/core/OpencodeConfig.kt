package org.omarchy.flux.core

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import org.omarchy.flux.protocol.bodyOf
import org.omarchy.flux.protocol.bool
import org.omarchy.flux.protocol.long
import org.omarchy.flux.protocol.str

/*
 * Model, reasoning effort (variant), and agent selection for an OpenCode
 * session. fluxd reads and updates the session on the local OpenCode server
 * through `opencode_get` and `opencode_set`.
 */

/** A model and optional reasoning effort variant for an OpenCode session. */
data class OpencodeModelRef(
    val id: String,
    val provider: String,
    val variant: String = "",
)

/** One primary OpenCode agent, such as Build or Plan. */
data class OpencodeAgentChoice(
    val id: String,
    val name: String,
    val description: String = "",
)

/** One selectable OpenCode chat model with its effort variants. */
data class OpencodeModelChoice(
    val id: String,
    val provider: String,
    val providerName: String = "",
    val name: String,
    val variants: List<String> = emptyList(),
    val recent: Boolean = false,
    val favorite: Boolean = false,
    val savedVariant: String = "",
)

/**
 * The live OpenCode settings of [pane]. [loading] is true while the options
 * load, and [saving] is true while a switch runs.
 */
data class OpencodeConfigState(
    val pane: String,
    val agent: String = "",
    val model: OpencodeModelRef? = null,
    val agents: List<OpencodeAgentChoice> = emptyList(),
    val models: List<OpencodeModelChoice> = emptyList(),
    val loading: Boolean = false,
    val saving: Boolean = false,
    val error: String? = null,
    val request: Long = 0,
    val saveRequest: Long = 0,
) {
    /** The full entry of the active model when the model list holds it. */
    val activeModel: OpencodeModelChoice?
        get() = model?.let { cur -> models.firstOrNull { it.id == cur.id && it.provider == cur.provider } }

    /** True when the state already has options or an active model from the computer. */
    val loaded: Boolean get() = models.isNotEmpty() || model != null || agent.isNotEmpty()
}

/** The answer to `opencode_get`: the current selection and selectable options. */
data class OpencodeConfigAnswer(
    val pane: String,
    val request: Long,
    val agent: String,
    val model: OpencodeModelRef?,
    val agents: List<OpencodeAgentChoice>,
    val models: List<OpencodeModelChoice>,
    val error: String?,
) {
    /** Applies this answer to [state], or returns null when it belongs to an older request. */
    fun apply(state: OpencodeConfigState): OpencodeConfigState? {
        if (state.pane != pane) return null
        if (request != 0L && state.request != 0L && request != state.request) return null
        if (error != null) return state.copy(loading = false, error = error)
        return state.copy(
            agent = agent,
            model = model,
            agents = agents,
            models = models,
            loading = false,
            error = null,
        )
    }
}

/** The answer to `opencode_set`: the updated agent and model, or an error. */
data class OpencodeSetAnswer(
    val pane: String,
    val request: Long,
    val agent: String?,
    val model: OpencodeModelRef?,
    val error: String?,
) {
    /** Applies this answer to [state], or returns null when it belongs to an older save. */
    fun apply(state: OpencodeConfigState): OpencodeConfigState? {
        if (state.pane != pane) return null
        if (request != 0L && state.saveRequest != 0L && request != state.saveRequest) return null
        if (error != null) return state.copy(saving = false, error = error)
        return state.copy(
            agent = agent?.takeIf { it.isNotEmpty() } ?: state.agent,
            model = model ?: state.model,
            saving = false,
            error = null,
        )
    }
}

/** The body of an `opencode_get` request. */
fun opencodeGetBody(pane: String, request: Long): JsonObject =
    bodyOf("kind" to "opencode_get", "pane" to pane, "request" to request)

/** The body of an `opencode_set` request. */
fun opencodeSetBody(pane: String, request: Long, agent: String? = null, model: OpencodeModelRef? = null): JsonObject {
    val fields = mutableListOf<Pair<String, Any?>>("kind" to "opencode_set", "pane" to pane, "request" to request)
    if (!agent.isNullOrEmpty()) fields += "agent" to agent
    if (model != null) {
        val m = mutableListOf<Pair<String, Any?>>("id" to model.id, "provider" to model.provider)
        if (model.variant.isNotEmpty()) m += "variant" to model.variant
        fields += "model" to bodyOf(*m.toTypedArray())
    }
    return bodyOf(*fields.toTypedArray())
}

/** Parses an `opencode_config` packet body, or returns null for another kind. */
fun parseOpencodeConfig(body: JsonObject): OpencodeConfigAnswer? {
    if (body.str("kind") != "opencode_config") return null
    val pane = body.str("pane")?.takeIf { it.isNotEmpty() } ?: return null
    val error = body.str("error")?.takeIf { it.isNotEmpty() }
    val agents = (body["agents"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val id = o.str("id")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        OpencodeAgentChoice(
            id = id,
            name = o.str("name")?.takeIf { it.isNotEmpty() } ?: id,
            description = o.str("description").orEmpty(),
        )
    }
    val models = (body["models"] as? JsonArray).orEmpty().mapNotNull { e ->
        val o = e as? JsonObject ?: return@mapNotNull null
        val id = o.str("id")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        val provider = o.str("provider")?.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
        val variants = (o["variants"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.takeIf { v -> v.isNotEmpty() } }
        OpencodeModelChoice(
            id = id,
            provider = provider,
            providerName = o.str("providerName").orEmpty(),
            name = o.str("name")?.takeIf { it.isNotEmpty() } ?: id,
            variants = variants,
            recent = o.bool("recent") == true,
            favorite = o.bool("favorite") == true,
            savedVariant = o.str("savedVariant").orEmpty(),
        )
    }
    return OpencodeConfigAnswer(
        pane = pane,
        request = body.long("request") ?: 0L,
        agent = body.str("agent").orEmpty(),
        model = parseModelRef(body["model"] as? JsonObject),
        agents = agents,
        models = models,
        error = error,
    )
}

/** Parses an `opencode_set` packet body, or returns null for another kind. */
fun parseOpencodeSet(body: JsonObject): OpencodeSetAnswer? {
    if (body.str("kind") != "opencode_set") return null
    val pane = body.str("pane")?.takeIf { it.isNotEmpty() } ?: return null
    return OpencodeSetAnswer(
        pane = pane,
        request = body.long("request") ?: 0L,
        agent = body.str("agent")?.takeIf { it.isNotEmpty() },
        model = parseModelRef(body["model"] as? JsonObject),
        error = body.str("error")?.takeIf { it.isNotEmpty() },
    )
}

private fun parseModelRef(o: JsonObject?): OpencodeModelRef? {
    if (o == null) return null
    val id = o.str("id")?.takeIf { it.isNotEmpty() } ?: return null
    val provider = o.str("provider")?.takeIf { it.isNotEmpty() } ?: return null
    return OpencodeModelRef(id, provider, o.str("variant").orEmpty())
}

/**
 * Picks the effort variant when switching to [next]: keeps [currentVariant]
 * when [next] supports it, otherwise uses the model's remembered variant,
 * or empty string for the model default.
 */
fun pickVariantForModel(next: OpencodeModelChoice, currentVariant: String): String {
    if (next.variants.isEmpty()) return ""
    if (currentVariant.isNotEmpty() && currentVariant in next.variants) return currentVariant
    if (next.savedVariant.isNotEmpty() && next.savedVariant in next.variants) return next.savedVariant
    return ""
}

/** Filters [models] by whitespace-separated terms against name, ID, and provider. */
fun filterOpencodeModels(models: List<OpencodeModelChoice>, query: String): List<OpencodeModelChoice> {
    val terms = query.trim().lowercase().split(Regex("""\s+""")).filter { it.isNotEmpty() }
    if (terms.isEmpty()) return models
    return models.filter { m ->
        val haystack = "${m.name} ${m.id} ${m.providerName} ${m.provider}".lowercase()
        terms.all { it in haystack }
    }
}

/** One-line label for the dock bar, for example "Build · Gemini 4 Neon · xhigh". */
fun opencodeSummary(state: OpencodeConfigState?): String {
    if (state == null || !state.loaded) return "Model & effort"
    val agentName = state.agents.firstOrNull { it.id == state.agent }?.name
        ?: state.agent.replaceFirstChar { it.uppercase() }.takeIf { it.isNotEmpty() }
    val modelName = state.activeModel?.name ?: state.model?.id?.substringAfterLast('/')
    val variant = state.model?.variant?.takeIf { it.isNotEmpty() && it != "default" }
    val parts = listOfNotNull(agentName, modelName, variant)
    return if (parts.isEmpty()) "Model & effort" else parts.joinToString(" · ")
}
