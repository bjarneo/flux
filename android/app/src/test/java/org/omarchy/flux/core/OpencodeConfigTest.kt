package org.omarchy.flux.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.omarchy.flux.protocol.Packet
import org.omarchy.flux.protocol.str

class OpencodeConfigTest {
    private fun body(json: String) = Packet.parse("""{"id":1,"type":"flux.herdr","body":$json}""")!!.body

    @Test
    fun parsesConfigAndFormatsSummary() {
        val ans = parseOpencodeConfig(
            body(
                """{"kind":"opencode_config","pane":"w1:p1","request":5,"agent":"build",""" +
                    """"model":{"id":"google/gemini-4-neon","provider":"openrouter","variant":"xhigh"},""" +
                    """"agents":[{"id":"build","name":"Build"},{"id":"plan","name":"Plan","description":"Read-only"}],""" +
                    """"models":[{"id":"google/gemini-4-neon","provider":"openrouter","providerName":"OpenRouter","name":"Gemini 4 Neon","variants":["low","medium","high","xhigh"],"recent":true,"savedVariant":"xhigh"}]}""",
            ),
        )!!
        val state = ans.apply(OpencodeConfigState("w1:p1", loading = true, request = 5))!!
        assertEquals("Build · Gemini 4 Neon · xhigh", opencodeSummary(state))
        assertEquals(listOf("low", "medium", "high", "xhigh"), state.activeModel?.variants)
        assertNull("stale request ignored", ans.copy(request = 4).apply(state))
    }

    @Test
    fun appliesSetAnswerAndPicksVariant() {
        val base = OpencodeConfigState(
            pane = "w1:p1",
            agent = "build",
            model = OpencodeModelRef("google/gemini-4-neon", "openrouter", "xhigh"),
            saving = true,
            saveRequest = 9,
        )
        val setAns = parseOpencodeSet(
            body("""{"kind":"opencode_set","pane":"w1:p1","request":9,"agent":"plan","model":{"id":"gpt-6.2-sol","provider":"openai","variant":"high"}}"""),
        )!!
        val next = setAns.apply(base)!!
        assertEquals("plan", next.agent)
        assertEquals(OpencodeModelRef("gpt-6.2-sol", "openai", "high"), next.model)
        assertEquals(false, next.saving)

        val sol = OpencodeModelChoice("gpt-6.2-sol", "openai", "OpenAI", "GPT 6.2 Sol", variants = listOf("high", "max"), savedVariant = "max")
        assertEquals("high", pickVariantForModel(sol, "high"))
        assertEquals("max", pickVariantForModel(sol, "low"))
        val plain = OpencodeModelChoice("plain", "opencode", "OpenCode", "Plain")
        assertEquals("", pickVariantForModel(plain, "high"))
    }

    @Test
    fun filtersModelsAndBuildsBodies() {
        val models = listOf(
            OpencodeModelChoice("google/gemini-4-neon", "openrouter", "OpenRouter", "Gemini 4 Neon"),
            OpencodeModelChoice("gpt-6.2-sol", "openai", "OpenAI", "GPT 6.2 Sol"),
        )
        assertEquals(listOf("google/gemini-4-neon"), filterOpencodeModels(models, "openrouter neon").map { it.id })
        assertEquals(2, filterOpencodeModels(models, "   ").size)

        val get = opencodeGetBody("w1:p1", 3)
        assertEquals("opencode_get", get.str("kind"))
        val set = opencodeSetBody("w1:p1", 4, agent = "plan", model = OpencodeModelRef("gpt-6.2-sol", "openai", "high"))
        assertEquals("opencode_set", set.str("kind"))
        assertEquals("plan", set.str("agent"))
        assertTrue(set["model"].toString().contains("gpt-6.2-sol"))
    }
}
