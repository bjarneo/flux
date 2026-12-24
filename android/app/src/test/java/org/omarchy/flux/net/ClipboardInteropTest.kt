package org.omarchy.flux.net

import org.junit.Assume.assumeNotNull
import org.junit.Test
import org.omarchy.flux.core.ClipImage
import org.omarchy.flux.protocol.Identity
import org.omarchy.flux.protocol.LocalCertificate
import org.omarchy.flux.protocol.Packet
import org.omarchy.flux.protocol.Types
import org.omarchy.flux.protocol.bodyOf
import org.omarchy.flux.protocol.commonName
import org.omarchy.flux.protocol.verificationKey
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.Base64

/** JVM side of scripts/test-direct-clipboard.sh. Only the test pairing uses the shared directory. */
class ClipboardInteropTest {
    @Test
    fun testSwift() {
        val path = System.getenv("FLUX_CLIPBOARD_TEST_DIR")
        assumeNotNull(path)
        val root = File(path!!)
        val me = LocalCertificate.generate("abcdef0123456789abcdef0123456789")
        val tls = Tls(me)
        val local = InetAddress.getByName("127.0.0.1")
        val mac = DatagramSocket(0, local).use { udp ->
            udp.soTimeout = 90000
            File(root, "port").apply { writeText(udp.localPort.toString()) }.renameTo(File(root, "udp"))
            val dp = DatagramPacket(ByteArray(8192), 8192)
            udp.receive(dp)
            Identity.from(Packet.parse(String(dp.data, 0, dp.length))!!)!!.admitted()!!
        }
        check(mac.directClipboard && Types.FLUX_CLIPBOARD_IMAGE in mac.incoming)
        val phone = Identity.self(me.deviceId, "Android JVM", 0, clipboardImages = true)
        val socket = Socket(local, mac.tcpPort)
        socket.getOutputStream().write(phone.toPacket(target = mac).serialize().toByteArray())
        tls.wrap(socket, server = true).use { ssl ->
            ssl.soTimeout = 20000
            val reader = ssl.inputStream.bufferedReader()
            val cert = Tls.peerCertificate(ssl)!!
            fun send(packet: Packet) {
                ssl.outputStream.write(packet.serialize().toByteArray())
                ssl.outputStream.flush()
            }
            fun read() = Packet.parse(reader.readLine()!!)!!
            send(phone.toPacket())
            check(Identity.from(read())!!.admitted()!!.deviceId == mac.deviceId && commonName(cert) == mac.deviceId)
            val ts = System.currentTimeMillis() / 1000
            File(root, "key").writeText(verificationKey(me.certificate, cert, ts))
            send(Packet.of(Types.PAIR, "pair" to true, "timestamp" to ts))
            check(read().bool("pair") == true)
            send(Packet.of(Types.CLIPBOARD, "content" to "Kotlin 📋"))
            check(read().string("content") == "Swift 📋")
            val png = Base64.getDecoder().decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
            val server = PAYLOAD_PORTS.firstNotNullOf { runCatching { ServerSocket(it, 1, local) }.getOrNull() }
            server.soTimeout = 15000
            send(Packet(Types.FLUX_CLIPBOARD_IMAGE, bodyOf("mime" to "image/png"), payloadSize = png.size.toLong(), payloadPort = server.localPort))
            Payload.send(tls, server, png.inputStream(), png.size.toLong(), cert, peer = local)
            val image = read()
            check(image.type == Types.FLUX_CLIPBOARD_IMAGE && ClipImage.accepts(image, direct = true))
            val bytes = ByteArrayOutputStream()
            Payload.receive(tls, local, image.payloadPort, cert, image.payloadSize, bytes)
            check(bytes.toByteArray().contentEquals(png))
            send(Packet.of(Types.PAIR, "pair" to false))
        }
    }
}
