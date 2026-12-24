package org.omarchy.flux.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.omarchy.flux.protocol.Packet

class AgentFilesTest {
    private fun packet(body: String) = Packet.parse("""{"id":1,"type":"flux.herdr","body":$body}""")!!
    private fun file(key: Long, id: String? = null, error: String? = null) = AgentFile(key, "content://a", "a.png", image = true, size = 200, sent = 50, id = id, error = error)
    private fun files() = AgentFiles.files.value["pc|w1:p1"].orEmpty()

    @Test
    fun theAnswerOfTheComputerEndsTheUpload() {
        AgentFiles.show("pc", "w1:p1", listOf(file(1), file(2), file(3)))
        AgentFiles.onAttached(packet("""{"kind":"attached","pane":"w1:p1","request":1,"file":"0123456789abcdef","name":"a.png"}"""))
        AgentFiles.onAttached(packet("""{"kind":"attached","pane":"w1:p1","request":2,"error":"The file is larger than 64 MB"}"""))
        AgentFiles.onAttached(packet("""{"kind":"attached","pane":"w1:p1","request":9,"file":"fedcba9876543210"}"""))
        assertEquals(listOf("0123456789abcdef", null, null), files().map { it.id })
        assertEquals(listOf(null, "The file is larger than 64 MB", null), files().map { it.error })
        AgentFiles.remove("pc", "w1:p1", listOf(1, 2))
        assertEquals(listOf(3L), files().map { it.key })
        AgentFiles.forget("pc")
        assertTrue(files().isEmpty())
    }

    @Test
    fun sendWaitsForEachFile() {
        assertFalse(agentPromptReady(" ", emptyList()))
        assertTrue(agentPromptReady("Go", emptyList()))
        assertTrue("a file needs no text", agentPromptReady("", listOf(file(1, id = "x"))))
        assertFalse("a file uploads", agentPromptReady("Go", listOf(file(1, id = "x"), file(2))))
        assertFalse("a file failed", agentPromptReady("Go", listOf(file(1, error = "The file is empty"))))
        assertEquals(0.25f, file(1).progress)
        assertNull(file(1).copy(size = 0).progress)
    }

    @Test
    fun aNameGetsTheExtensionOfItsType() {
        assertEquals("a.txt", agentFileName("a.txt", "pdf"))
        assertEquals("report.pdf", agentFileName("report", "pdf"))
        assertEquals("report", agentFileName("report", null))
        assertEquals("v1.a long tail with words.pdf", agentFileName("v1.a long tail with words", "pdf"))
    }

    @Test
    fun thePromptNamesTheFiles() {
        assertEquals("""{"kind":"prompt","pane":"w1:p1","text":"Look","files":["a","b"]}""", herdrPromptBody("w1:p1", "Look", answer = false, files = listOf("a", "b")).toString())
        assertEquals("""{"kind":"prompt","pane":"w1:p1","text":"Look"}""", herdrPromptBody("w1:p1", "Look", answer = false).toString())
    }

    @Test
    fun theStateTellsThatTheComputerTakesFiles() {
        fun state(body: String) = parseHerdrState(packet(body).body)!!
        assertTrue(state("""{"kind":"state","enabled":true,"control":true,"attach":true}""").attach)
        assertFalse(state("""{"kind":"state","enabled":true,"control":true}""").attach)
        assertFalse(state("""{"kind":"state","enabled":true,"control":false,"attach":true}""").attach)
    }
}
