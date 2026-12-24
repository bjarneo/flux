package org.omarchy.flux.core

import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.core.content.FileProvider
import org.omarchy.flux.net.Link
import org.omarchy.flux.net.PAYLOAD_PORTS
import org.omarchy.flux.net.Payload
import org.omarchy.flux.net.Tls
import org.omarchy.flux.net.Tunnel
import org.omarchy.flux.protocol.Packet
import org.omarchy.flux.protocol.TunnelPackets
import org.omarchy.flux.protocol.Types
import org.omarchy.flux.protocol.bodyOf
import java.io.ByteArrayOutputStream
import java.io.DataInputStream
import java.io.File
import java.util.concurrent.atomic.AtomicLong

private const val TAG = "FluxClipImage"

/**
 * Images on the clipboard: flux.clipboard.image. The payload is a PNG,
 * JPEG, GIF, or WebP image, and the body names its MIME type. A received
 * image lives in the cache folder, and the clipboard holds its address.
 */
object ClipImage {
    /** The largest image that Flux syncs. fluxd uses the same limit. */
    const val MAX_BYTES = 16L shl 20

    /** The image types that Flux syncs. */
    val TYPES = listOf("image/png", "image/jpeg", "image/gif", "image/webp")

    /** The cache folder of received images. res/xml/clipboard_paths.xml shares it. */
    private const val DIR = "clipboard"

    /** The last image that a computer put on the clipboard. Flux does not send it back. */
    @Volatile var lastRemote: Uri? = null

    private val generation = AtomicLong()

    /** A later copy must win even if an older download finishes last. */
    fun supersede() { generation.incrementAndGet() }

    internal fun accepts(p: Packet, direct: Boolean): Boolean =
        p.payloadSize in 1..MAX_BYTES && if (direct) {
            p.payloadPort in PAYLOAD_PORTS && p.payloadTunnel == null && p.string("mime") in TYPES
        } else {
            p.payloadTunnel != null && p.payloadPort == 0
        }

    /** Check a direct offer before exposing its file through the clipboard provider. */
    internal fun matches(header: ByteArray, mime: String): Boolean {
        if (header.size < 12) return false
        val signature = String(header, Charsets.ISO_8859_1)
        return when (mime) {
            "image/png" -> signature.startsWith("\u0089PNG\r\n\u001a\n")
            "image/jpeg" -> signature.startsWith("\u00ff\u00d8\u00ff")
            "image/gif" -> signature.startsWith("GIF87a") || signature.startsWith("GIF89a")
            "image/webp" -> signature.startsWith("RIFF") && signature.startsWith("WEBP", 8)
            else -> false
        }
    }

    private val main by lazy { Handler(Looper.getMainLooper()) }

    /** Returns the first type in [types] that Flux syncs, or null. */
    fun pickType(types: List<String?>): String? = types.firstOrNull { it in TYPES }

    /** Returns the file name extension for an image type. */
    fun extension(mime: String): String = when (mime) {
        "image/jpeg" -> "jpg"
        "image/gif" -> "gif"
        "image/webp" -> "webp"
        else -> "png"
    }

    /**
     * Handles an image from a computer. The core lock is held, so the
     * transfer runs on the IO pool.
     */
    fun receive(core: FluxCore, d: Device, p: Packet) {
        val direct = d.identity.directClipboard
        if (!core.settings.syncClipboard || !accepts(p, direct)) {
            if (!direct) p.payloadTunnel?.let { d.send(TunnelPackets.failed(it, "the phone does not accept this clipboard image")) }
            return
        }
        val link = d.link ?: return
        val tls = core.tls ?: return
        val ticket = generation.incrementAndGet()
        core.io.execute {
            if (ticket == generation.get()) download(core, d, link, p, tls, ticket)
        }
    }

    private fun download(core: FluxCore, d: Device, link: Link, p: Packet, tls: Tls, ticket: Long) {
        val mime = p.string("mime")?.takeIf { it in TYPES } ?: "image/png"
        val dir = File(core.app.cacheDir, DIR).apply { mkdirs() }
        val file = File(dir, "clip-${System.currentTimeMillis()}-$ticket.${extension(mime)}")
        val ok = runCatching {
            file.outputStream().use { out ->
                if (p.payloadTunnel != null) {
                    Tunnel.receive(tls, link.peerCertificate, p.payloadTunnel, p.payloadSize, out, announce = { d.send(it) })
                } else {
                    Payload.receive(tls, link.address, p.payloadPort, link.peerCertificate, p.payloadSize, out)
                }
            }
            if (p.payloadTunnel == null) {
                val header = ByteArray(12)
                DataInputStream(file.inputStream()).use { it.readFully(header) }
                require(matches(header, mime)) { "invalid clipboard image" }
            }
        }.onFailure { Log.w(TAG, "receive from ${d.identity.deviceName} failed", it) }.isSuccess
        if (!ok) {
            file.delete()
            return
        }
        val uri = FileProvider.getUriForFile(core.app, authority(core.app), file)
        main.post {
            if (ticket != generation.get() || !core.settings.syncClipboard || !core.locked { d.paired && d.link === link }) {
                file.delete()
                return@post
            }
            lastRemote = uri
            core.settings.clipboardTimestamp = System.currentTimeMillis()
            InboxFeed.clipReceived(d.id, d.identity.deviceName, null)
            Android.setClipboardImage(core.app, uri)
            // Never remove a newer transfer still in progress.
            core.io.execute {
                dir.listFiles()?.filter { it != file && it.lastModified() < file.lastModified() }?.forEach { it.delete() }
            }
        }
    }

    private fun authority(context: Context) = "${context.packageName}.clipboard"

    /**
     * True when [uri] is the address of a file in the clipboard folder, which
     * holds only images from a computer. Another app cannot put this address
     * on the clipboard, because Android makes the app that sets a clip prove
     * that it can grant the address.
     */
    private fun received(context: Context, uri: Uri): Boolean {
        if (uri.authority != authority(context)) return false
        val files = File(context.cacheDir, DIR).listFiles() ?: return false
        return files.any { it.isFile && runCatching { FileProvider.getUriForFile(context, authority(context), it) }.getOrNull() == uri }
    }

    /**
     * Sends the image at [uri] to each device in [devices]. [onDone] runs
     * on an IO thread with the devices that got the image, or null
     * when the image is larger than [MAX_BYTES]. Only a content address of
     * another app goes out, because a file address opens a path with the
     * rights of Flux. Of the addresses of Flux, only [lastRemote] goes out,
     * so that the user can send an image from 1 computer to another. The
     * clipboard sync does not send [lastRemote] back.
     *
     * [manual] is true for Send clipboard. It also sends an image from a
     * computer that is still in the clipboard folder, because [lastRemote]
     * is empty after Flux starts again.
     */
    fun send(core: FluxCore, devices: List<Device>, uri: Uri, mime: String, manual: Boolean = false, onDone: (List<Device>?) -> Unit) {
        core.io.execute {
            // The clipboard gives the app that reads it a read grant for a content address.
            val shared = Share.acceptShared(uri.scheme, uri.authority, core.app.packageName, granted = true)
            if (uri != lastRemote && !shared && !(manual && received(core.app, uri))) {
                Log.i(TAG, "ignored a clipboard image at ${uri.scheme}:")
                onDone(emptyList())
                return@execute
            }
            val read = runCatching { read(core.app, uri) }
            val data = read.getOrElse {
                Log.w(TAG, "read $uri failed", it)
                onDone(if (it is TooLarge) null else emptyList())
                return@execute
            }
            // A sleeping computer can keep its payload offer open for a minute.
            // Start every offer before waiting, sharing the same read-only bytes.
            val offers = devices.map { d ->
                core.io.submit<Device?> {
                    runCatching {
                        sendTo(core, d, data, mime, manual)
                        d
                    }
                    .onFailure { Log.w(TAG, "send to ${d.identity.deviceName} failed", it) }
                    .getOrNull()
                }
            }
            onDone(offers.mapNotNull { it.get() })
        }
    }

    private class TooLarge : Exception("the image is larger than ${MAX_BYTES shr 20} MiB")

    /** Reads an image. It throws [TooLarge] for an image larger than [MAX_BYTES]. */
    private fun read(context: Context, uri: Uri): ByteArray {
        val input = context.contentResolver.openInputStream(uri) ?: error("cannot open $uri")
        input.use {
            val out = ByteArrayOutputStream()
            val buf = ByteArray(64 * 1024)
            while (true) {
                val n = it.read(buf)
                if (n < 0) break
                if (out.size() + n > MAX_BYTES) throw TooLarge()
                out.write(buf, 0, n)
            }
            return out.toByteArray()
        }
    }

    /** Sends the image to [d]. The [manual] flag puts it on the clipboard of the computer also while its automatic sync is off. */
    private fun sendTo(core: FluxCore, d: Device, data: ByteArray, mime: String, manual: Boolean) {
        val tls = core.tls ?: error("no TLS")
        val server = Payload.openServer()
        val body = if (manual) bodyOf("mime" to mime, "manual" to true) else bodyOf("mime" to mime)
        val p = Packet(Types.FLUX_CLIPBOARD_IMAGE, body, payloadSize = data.size.toLong(), payloadPort = server.localPort)
        server.use {
            val link = core.locked {
                check(manual || core.settings.syncClipboard)
                check(d.send(p)) { "Not connected" }
                checkNotNull(d.link)
            }
            Payload.send(tls, server, data.inputStream(), data.size.toLong(), link.peerCertificate, peer = link.address) {
                core.locked { d.link === link && d.paired && (manual || core.settings.syncClipboard) }
            }
        }
    }
}
