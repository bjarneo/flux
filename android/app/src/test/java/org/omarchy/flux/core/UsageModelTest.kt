package org.omarchy.flux.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.omarchy.flux.protocol.Packet

class UsageModelTest {
    private fun body(line: String) = Packet.parse("""{"id":1,"type":"flux.herdr","body":$line}""")!!.body

    @Test
    fun parsesUsage() {
        val providers = parseHerdrUsage(
            body(
                """{"kind":"usage","request":7,"providers":[
                {"id":"opencode","name":"OpenCode","tier":"Go","status":"Connected","authHelp":"Run opencode auth login",
                 "scope":"this computer",
                 "limits":[{"label":"Rolling (5h)","title":"Session","percent":0.05,"resetsAt":"2026-12-01T13:00:44.000Z"}],
                 "stale":false,"fetchedAt":1796115101058,"updatedAt":"2026-12-01T08:51:41.059459+00:00",
                 "today":{"prompts":33,"sessions":5,"tokens":164886139},
                 "week":{"tokens":123},
                 "total":{"prompts":2599,"sessions":265,"activeDays":117,"tokens":123},
                 "days":[{"date":"2026-11-25","tokens":298288532}],
                 "topModels":[{"name":"deepseek-v4.1-flash","tokens":123}]},
                {"id":"claude","name":"Claude","tier":"Max"}
                ]}""",
            ),
        )!!
        assertEquals(2, providers.size)
        val opencode = providers[0]
        assertEquals("opencode", opencode.id)
        assertEquals("OpenCode", opencode.name)
        assertEquals("Go", opencode.tier)
        assertEquals("Connected", opencode.status)
        assertEquals("Run opencode auth login", opencode.authHelp)
        assertEquals("this computer", opencode.scope)
        assertEquals(listOf(UsageLimit("Rolling (5h)", "Session", 0.05, "2026-12-01T13:00:44.000Z")), opencode.limits)
        assertFalse(opencode.stale)
        assertEquals(1796115101058L, opencode.fetchedAt)
        assertEquals("2026-12-01T08:51:41.059459+00:00", opencode.updatedAt)
        assertEquals(UsageStat(prompts = 33, sessions = 5, tokens = 164886139), opencode.today)
        assertEquals(UsageStat(tokens = 123), opencode.week)
        assertEquals(UsageStat(prompts = 2599, sessions = 265, activeDays = 117, tokens = 123), opencode.total)
        assertEquals(listOf(UsageDay("2026-11-25", 298288532)), opencode.days)
        assertEquals(listOf(UsageModelStat("deepseek-v4.1-flash", 123)), opencode.topModels)
        assertEquals("Claude", providers[1].name)
        assertTrue("a provider without limits has none", providers[1].limits.isEmpty())
    }

    @Test
    fun anotherKindGivesNull() {
        assertNull(parseHerdrUsage(body("""{"kind":"state","enabled":true}""")))
        assertEquals("a usage answer without providers is empty", emptyList<UsageProvider>(), parseHerdrUsage(body("""{"kind":"usage"}""")))
    }

    @Test
    fun missingFieldsGiveSafeDefaults() {
        val p = parseHerdrUsage(
            body("""{"kind":"usage","providers":[{"id":"codex","limits":[{"label":"Weekly"}]}]}"""),
        )!!.single()
        assertEquals("codex", p.name)
        assertEquals("", p.tier)
        assertEquals("", p.status)
        assertEquals("", p.authHelp)
        assertEquals("", p.scope)
        assertFalse(p.stale)
        assertEquals(0L, p.fetchedAt)
        assertEquals("", p.updatedAt)
        assertEquals(UsageStat(), p.today)
        assertEquals(UsageStat(), p.week)
        assertEquals(UsageStat(), p.total)
        assertTrue(p.days.isEmpty())
        assertTrue(p.topModels.isEmpty())
        assertEquals("a limit without a title takes its label", "Weekly", p.limits.single().title)
        assertEquals(0.0, p.limits.single().percent, 0.0)
        assertEquals("", p.limits.single().resetsAt)
        assertTrue("a provider without an id is dropped", parseHerdrUsage(body("""{"kind":"usage","providers":[{"name":"x"}]}"""))!!.isEmpty())
    }

    @Test
    fun usageForAgentMapsTheAgents() {
        val opencode = UsageProvider("opencode", "OpenCode")
        val go = UsageProvider("opencode-go", "OpenCode Go")
        val agy = UsageProvider("agy", "Agy")
        val claude = UsageProvider("claude", "Claude")
        val codex = UsageProvider("codex", "Codex")
        val all = listOf(claude, codex, agy, opencode, go)
        assertEquals(opencode, usageForAgent("opencode", all))
        assertEquals(go, usageForAgent("opencode", listOf(go)))
        assertEquals(agy, usageForAgent("agy", all))
        assertEquals(claude, usageForAgent("claude", all))
        assertEquals(codex, usageForAgent("codex", all))
        assertEquals("another agent matches its own id", UsageProvider("gemini", "Gemini"), usageForAgent("gemini", listOf(UsageProvider("gemini", "Gemini"))))
        assertNull(usageForAgent("unknown", all))
        assertNull(usageForAgent("", all))
    }

    @Test
    fun parsesUsageCapability() {
        val on = parseHerdrState(body("""{"kind":"state","enabled":true,"running":true,"usage":true}"""))!!
        assertTrue(on.usage)
        val off = parseHerdrState(body("""{"kind":"state","enabled":true,"running":true,"usage":false}"""))!!
        assertFalse(off.usage)
        val disabled = parseHerdrState(body("""{"kind":"state","enabled":false,"running":true,"usage":true}"""))!!
        assertFalse("usage needs the feature on", disabled.usage)
        val older = parseHerdrState(body("""{"kind":"state","enabled":true,"running":true}"""))!!
        assertFalse("an older fluxd sends no usage", older.usage)
    }

    @Test
    fun formatsTokens() {
        assertEquals("999", formatTokens(999))
        assertEquals("12,345", formatTokens(12_345))
        assertEquals("925.4k", formatTokens(925_400))
        assertEquals("164.9M", formatTokens(164_886_139))
        assertEquals("0", formatTokens(-1))
    }

    @Test
    fun summarizesProviders() {
        val opencode = UsageProvider(
            "opencode", "OpenCode",
            limits = listOf(UsageLimit("Rolling (5h)", "Session", 0.05)),
        )
        assertEquals("OpenCode · Session 5%", usageSummary(listOf(opencode)))
        val tooHigh = opencode.copy(limits = listOf(UsageLimit("Rolling (5h)", "Session", 1.4)))
        assertEquals("OpenCode · Session 100%", usageSummary(listOf(tooHigh)))
        val codex = UsageProvider("codex", "Codex", today = UsageStat(tokens = 1_234_567))
        assertEquals("Codex · 1.2M tokens today", usageSummary(listOf(codex)))
        val other = UsageProvider("other", "Other", today = UsageStat(tokens = 500_000))
        assertEquals("2 providers · 1.7M tokens today", usageSummary(listOf(codex, other)))
        assertEquals("OpenCode", usageSummary(listOf(UsageProvider("opencode", "OpenCode"))))
        assertEquals("", usageSummary(emptyList()))
    }
}
