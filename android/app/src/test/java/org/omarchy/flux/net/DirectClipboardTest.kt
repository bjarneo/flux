package org.omarchy.flux.net

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.omarchy.flux.core.ClipImage
import org.omarchy.flux.core.TrustedDevice
import org.omarchy.flux.protocol.Identity
import org.omarchy.flux.protocol.LocalCertificate
import org.omarchy.flux.protocol.Packet
import org.omarchy.flux.protocol.Types
import org.omarchy.flux.protocol.bodyOf
import org.omarchy.flux.protocol.json
import java.io.ByteArrayOutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

class DirectClipboardTest {
    private val id = "0123456789abcdef0123456789abcdef"
    private val text = listOf(Types.CLIPBOARD, Types.CLIPBOARD_CONNECT)
    private val clips = text + Types.FLUX_CLIPBOARD_IMAGE
    private val mac = Identity(id, "Mac", "laptop", 8, clips + Types.FLUX_HERDR, clips + Types.SHARE, app = "macos", directClipboard = true)

    @Test
    fun authenticatedMacIsRestrictedEvenWhenItAdvertisesOtherFeatures() {
        for (type in listOf("desktop", "laptop")) {
            val packet = mac.copy(deviceType = type).toPacket()
            val peer = Identity.from(Packet.parse(packet.serialize())!!)!!.admitted()!!
            assertEquals(clips, peer.incoming)
            assertEquals(clips, peer.outgoing)
            for (allowed in clips + Types.PAIR + Types.IDENTITY) assertTrue(peer.permits(allowed))
            for (blocked in listOf(Types.SHARE, Types.FLUX_TUNNEL, Types.FLUX_APPROVE, Types.NOTIFICATION, Types.SMS_MESSAGES, "unknown")) {
                assertFalse(peer.permits(blocked))
            }
        }
        assertEquals(text, mac.copy(incoming = text).admitted()!!.incoming)
        assertNull(mac.copy(app = "ios").admitted())
        assertNull(mac.copy(deviceType = "phone").admitted())
        assertNull(mac.copy(protocolVersion = 7).admitted())
        assertNull(mac.copy(directClipboard = false).admitted())
        assertNull(mac.copy(outgoing = emptyList()).admitted())
        assertNull(mac.copy(incoming = emptyList()).admitted())
        val desktop = mac.copy(app = "fluxd", directClipboard = false)
        assertEquals(desktop, desktop.admitted())
        assertTrue(desktop.permits(Types.SHARE))
    }

    @Test
    fun advertiseInDiscoveryAndInsideTLSAndRememberPermissions() {
        val phone = Identity.self(id, "Phone", 12100, clipboardImages = true)
        for (udp in listOf(false, true)) {
            val back = Identity.from(Packet.parse(phone.toPacket(withPort = udp).serialize())!!)!!
            assertTrue(back.directClipboard)
            assertTrue(back.incoming.containsAll(clips) && back.outgoing.containsAll(clips))
        }
        val old = """{"id":"pc","name":"PC","type":"desktop","certificate":"abc"}"""
        val desktop = json.decodeFromString(TrustedDevice.serializer(), old)
        assertFalse(desktop.clipboardOnly)
        val saved = json.encodeToString(TrustedDevice.serializer(), desktop.copy(clipboardOnly = true))
        assertTrue(json.decodeFromString(TrustedDevice.serializer(), saved).clipboardOnly)
    }

    @Test
    fun imagePortIsUsedOnlyForDirectClipboardOffers() {
        val p = Packet(Types.FLUX_CLIPBOARD_IMAGE, bodyOf("mime" to "image/png"), payloadSize = 128, payloadPort = 12070)
        val parsed = Packet.parse(p.serialize())!!
        assertTrue(ClipImage.accepts(parsed, direct = true))
        assertFalse(ClipImage.accepts(parsed, direct = false))
        val tunnel = parsed.copy(payloadPort = 0, payloadTunnel = "t")
        assertTrue(ClipImage.accepts(tunnel, direct = false))
        assertFalse(ClipImage.accepts(tunnel, direct = true))
        for (bad in listOf(0, 22, 12069, 12100, 65536)) assertFalse(ClipImage.accepts(p.copy(payloadPort = bad), true))
        assertFalse(ClipImage.accepts(p.copy(payloadTunnel = "t"), true))
        assertFalse(ClipImage.accepts(p.copy(body = bodyOf("mime" to "text/html")), true))
        assertFalse(ClipImage.accepts(p.copy(payloadSize = 0), true))
        assertFalse(ClipImage.accepts(p.copy(payloadSize = ClipImage.MAX_BYTES + 1), true))
        assertTrue(ClipImage.accepts(p.copy(payloadSize = ClipImage.MAX_BYTES, payloadPort = 12099), true))
        assertEquals(0, Packet.parse(p.copy(type = Types.SHARE).serialize())!!.payloadPort)
    }

    @Test
    fun clipboardFileMustMatchItsMimeType() {
        for ((mime, signature) in mapOf(
            "image/png" to "\u0089PNG\r\n\u001a\n",
            "image/jpeg" to "\u00ff\u00d8\u00ff",
            "image/gif" to "GIF89a",
            "image/webp" to "RIFF....WEBP",
        )) {
            val header = signature.padEnd(12).toByteArray(Charsets.ISO_8859_1)
            assertTrue(ClipImage.matches(header, mime))
            assertFalse(ClipImage.matches(header, "text/html"))
            assertFalse(ClipImage.matches(ByteArray(12), mime))
            assertFalse(ClipImage.matches(header.copyOf(3), mime))
        }
    }

    @Test
    fun unpairWhileWaitingCancelsTheImageBeforeAnyByteGoesOut() {
        val phone = LocalCertificate.generate(id)
        val computer = LocalCertificate.generate(id.reversed())
        val address = InetAddress.getByName("127.0.0.1")
        val server = PAYLOAD_PORTS.firstNotNullOf { runCatching { ServerSocket(it, 1, address) }.getOrNull() }
        val data = byteArrayOf(1, 2, 3)
        server.soTimeout = 5000
        val sent = CompletableFuture.supplyAsync {
            assertThrows(IllegalStateException::class.java) {
                Payload.send(Tls(phone), server, data.inputStream(), data.size.toLong(), computer.certificate, peer = address) { false }
            }
        }
        val bytes = ByteArrayOutputStream()
        assertThrows(IllegalStateException::class.java) {
            Payload.receive(Tls(computer), address, server.localPort, phone.certificate, data.size.toLong(), bytes)
        }
        assertEquals("transfer cancelled", sent.get(5, TimeUnit.SECONDS).message)
        assertEquals(0, bytes.size())
    }

    @Test
    fun imageTransferRequiresThePinnedServerCertificateAndAllBytes() {
        val phone = LocalCertificate.generate(id)
        val computer = LocalCertificate.generate(id.reversed())
        val address = InetAddress.getByName("127.0.0.1")
        val data = ByteArray(128 * 1024 + 1) { it.toByte() }
        fun fetch(pin: LocalCertificate, size: Long, output: ByteArrayOutputStream) {
            val server = PAYLOAD_PORTS.firstNotNullOf { runCatching { ServerSocket(it, 1, address) }.getOrNull() }
            server.use {
                server.soTimeout = 5000
                val sent = CompletableFuture.runAsync {
                    Payload.send(Tls(computer), server, data.inputStream(), data.size.toLong(), phone.certificate, peer = address)
                }
                Payload.receive(Tls(phone), address, server.localPort, pin.certificate, size, output)
                sent.get(5, TimeUnit.SECONDS)
            }
        }
        val bytes = ByteArrayOutputStream()
        fetch(computer, data.size.toLong(), bytes)
        assertArrayEquals(data, bytes.toByteArray())
        bytes.reset()
        assertThrows(WrongPeerException::class.java) { fetch(phone, data.size.toLong(), bytes) }
        assertEquals(0, bytes.size())
        assertThrows(IllegalStateException::class.java) { fetch(computer, data.size + 1L, bytes) }
    }
}
