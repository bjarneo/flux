package org.omarchy.flux.core

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AgentLogTest {
    private fun answer(json: String) = parseAgentLog(Json.parseToJsonElement(json).jsonObject)

    private fun tool(name: String, input: String = "", id: String = "$name $input", state: ToolState = ToolState.Done, path: String = "", added: Int = 0, removed: Int = 0) =
        LogItem("tool", id = id, name = name, input = input, state = state, path = path, added = added, removed = removed)

    @Test
    fun parsesTheItems() {
        val a = answer(
            """{"kind":"thread","pane":"w1:p1","request":7,"rev":"r1","more":true,"items":[
            {"kind":"prompt","id":"u1","text":"Fix it","files":["a.png"]},
            {"kind":"tool","id":"t1","name":"Bash","input":"npm test","note":"Run the tests","result":"FAIL\nlogin","state":"failed"},
            {"kind":"text","id":"m1","text":"**Done**"},
            {"kind":"note","text":"No credits","state":"failed"}]}""",
        )!!
        assertEquals("r1", a.rev)
        assertTrue(a.more)
        assertEquals(
            listOf(
                ThreadBlock.Prompt("Fix it", listOf("a.png")),
                ThreadBlock.Tool("Bash", "npm test", listOf("FAIL", "login"), failed = true, id = "t1", note = "Run the tests", state = ToolState.Failed),
                ThreadBlock.Message("**Done**", markdown = true),
                ThreadBlock.Note("No credits", failed = true),
            ),
            a.blocks,
        )
        assertNull(answer("""{"kind":"output","pane":"w1:p1"}"""))
        assertNull(answer("""{"kind":"thread"}"""))
    }

    /** The calls between 2 messages make 1 row, the edits make 1 summary, and a call that runs shows alone. */
    @Test
    fun groupsTheCalls() {
        val blocks = logBlocks(
            listOf(
                tool("Read", "a.kt"), tool("Edit", "a.kt", path = "a.kt", added = 2, removed = 1), tool("Bash", "npm test"),
                tool("Edit", "a.kt", id = "e2", path = "a.kt", added = 1), tool("Edit", "b.kt", state = ToolState.Failed, path = "b.kt"),
                tool("Bash", "npm run dev", state = ToolState.Running),
                LogItem("text", text = "Done"),
                tool("Bash", "ls"),
            ),
        )
        assertEquals(5, blocks.size)
        val steps = blocks[0] as ThreadBlock.Steps
        assertEquals("Read 1 file, ran 1 command, tried 1 edit", stepsText(steps.tools))
        assertEquals(listOf(FileChange("a.kt", 3, 1)), (blocks[1] as ThreadBlock.Changes).files)
        assertEquals(ToolState.Running, (blocks[2] as ThreadBlock.Tool).state)
        assertEquals("ls", (blocks[4] as ThreadBlock.Tool).args)
    }

    @Test
    fun showsOnlyTheLastPlan() {
        val blocks = logBlocks(listOf(tool("Bash", "a"), tool("Plan", "● One\n○ Two"), tool("Bash", "b"), tool("Plan", "✓ One\n● Two\n○ Three", id = "p2")))
        assertEquals(2, (blocks[0] as ThreadBlock.Steps).tools.size)
        assertEquals(listOf(PlanStep("One", ToolState.Done), PlanStep("Two", ToolState.Running), PlanStep("Three", null)), (blocks[1] as ThreadBlock.Plan).steps)
        assertEquals(2, blocks.size)
    }

    @Test
    fun stepsTextStaysShort() {
        val tools = logBlocks(
            listOf(tool("Bash", "a"), tool("Bash", "b"), tool("Read", "x", id = "1"), tool("Read", "x", id = "2"), tool("Fetch", "u"), tool("Agent", "c"), tool("my server · get")),
        )[0] as ThreadBlock.Steps
        assertEquals("Ran 2 commands, read 1 file, 3 more", stepsText(tools.tools))
    }

    @Test
    fun tellsTheStep() {
        val call = tool("Bash", "npm test\nls", state = ToolState.Running)
        assertEquals("Bash npm test", logStep(logBlocks(listOf(call))))
        assertEquals("Run the tests", logStep(logBlocks(listOf(call.copy(note = "Run the tests")))))
        assertEquals("Two", logStep(logBlocks(listOf(tool("Plan", "✓ One\n● Two"), call))))
        assertEquals("", logStep(logBlocks(listOf(call, LogItem("prompt", text = "Next")))))
    }

    /** An answer changes only the log of its own request. */
    @Test
    fun appliesAnAnswer() {
        val waiting = AgentLog("w1:p1", request = 7)
        val first = answer("""{"kind":"thread","pane":"w1:p1","request":7,"rev":"r1","items":[{"kind":"text","text":"Hi"}]}""")!!
        val log = first.apply(waiting)!!
        assertEquals(1, log.blocks!!.size)
        assertFalse(log.loading)
        assertNull(first.apply(waiting.copy(request = 8)))
        assertNull(first.apply(waiting.copy(pane = "w1:p2")))

        val next = log.copy(request = 8, loading = true)
        val same = answer("""{"kind":"thread","pane":"w1:p1","request":8,"rev":"r1","same":true}""")!!.apply(next)!!
        assertEquals(log.blocks, same.blocks)
        assertFalse(same.loading)
        val busy = answer("""{"kind":"thread","pane":"w1:p1","request":8,"error":"busy"}""")!!
        assertEquals("a busy computer keeps the thread", log.blocks, busy.apply(next)!!.blocks)
        assertFalse(busy.apply(next)!!.failed)
        assertTrue("without a thread, the screen shows", busy.apply(waiting.copy(request = 8))!!.failed)
        val none = answer("""{"kind":"thread","pane":"w1:p1","request":8,"error":"no log","code":"none"}""")!!.apply(next)!!
        assertTrue(none.failed && none.blocks == null)
    }

    @Test
    fun aGrownBlockStaysTheSame() {
        val a = logBlocks(listOf(tool("Bash", "a", state = ToolState.Running)))[0]
        val b = logBlocks(listOf(tool("Bash", "a"), tool("Bash", "b")))[0]
        assertTrue(sameBlock(a, b))
        assertFalse(sameBlock(ThreadBlock.Message("a"), ThreadBlock.Message("b")))
    }

    private fun menu(text: String) = findCursorMenu(parseAnsi(text, 100))

    /** The quota menu of agy: a dim line under each choice describes it. */
    @Test
    fun readsTheMenuOfAgy() {
        val m = menu(
            "> \n────\nAntigravity CLI  quota limit reached\n\u001b[1mQuota limit reached\u001b[0m  \u001b[2m(Google AI Pro)\u001b[0m\n\n" +
                "\u001b[38;5;12m> Upgrade\u001b[0m\n  \u001b[2mHigher limits\u001b[0m\n  Add credits\n  \u001b[2mPurchase credits\u001b[0m\n  Not now\n  \u001b[2mWait\u001b[0m\n\n" +
                "Keyboard: ↑/↓ Navigate  enter Select  esc Close\n\n                 auto · high",
        )!!
        assertEquals("Quota limit reached (Google AI Pro)", m.title)
        assertEquals(listOf("Upgrade", "Add credits", "Not now"), m.choices.map { it.label })
        assertEquals(listOf("Higher limits", "Purchase credits", "Wait"), m.choices.map { it.detail })
        assertEquals(listOf("down", "down", "enter"), m.choices[2].keys)
    }

    @Test
    fun readsTheFolderQuestionOfClaude() {
        val m = menu(" Do you trust this folder?\n\n   Yes, I trust this folder\n ❯ No, exit\n\n Enter to confirm · Esc to cancel")!!
        assertEquals("Do you trust this folder?", m.title)
        assertEquals(listOf("up", "enter"), m.choices[0].keys)
        assertEquals(listOf("enter"), m.choices[1].keys)
        assertTrue(m.choices[1].selected)
    }

    @Test
    fun aQuoteIsNotAMenu() {
        assertNull(menu("The user said:\n> hello\n  more text\n\nDone."))
        assertNull(menu("❯ \n\n  ? for shortcuts"))
        assertNull(menu("Press enter to select it:\n\n❯ One"))
    }
}
