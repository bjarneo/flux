package org.omarchy.flux.core

import android.content.ContentResolver
import android.graphics.Bitmap
import android.net.Uri
import android.provider.OpenableColumns
import android.util.Log
import android.webkit.MimeTypeMap
import androidx.core.net.toUri
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import org.omarchy.flux.net.Payload
import org.omarchy.flux.protocol.Packet
import org.omarchy.flux.protocol.Types
import org.omarchy.flux.protocol.bodyOf
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.net.ServerSocket
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong

private const val TAG = "FluxAgentFiles"

/** The most files of 1 prompt. fluxd has the same limit. */
const val AGENT_FILES_MAX = 10

/** The largest file for an agent, in bytes. fluxd has the same limit. */
const val AGENT_FILE_MAX = 64L shl 20

/** How long a sent file waits for the answer of the computer. */
private const val ATTACHED_TIMEOUT_MS = 15_000L

/** The quality of a photo that the phone encodes as a JPEG. */
private const val PHOTO_QUALITY = 90

/**
 * A file that the user attached to the next prompt of an agent. [key] is
 * different for each file. [uri] is the address of the content on the phone. [sent] of [size] bytes went to the computer.
 * [id] is the ID that the computer gave the file, or null until the
 * computer has it. [error] tells why the upload failed.
 */
data class AgentFile(
    val key: Long,
    val uri: String,
    val name: String,
    val image: Boolean,
    val size: Long = 0,
    val sent: Long = 0,
    val id: String? = null,
    val error: String? = null,
) {
    /** True when the computer has the file. */
    val ready: Boolean get() = id != null

    /** The part of the upload from 0 to 1, or null when the size is not known. */
    val progress: Float? get() = if (size > 0) (sent.toFloat() / size).coerceIn(0f, 1f) else null
}

/**
 * The files for the next prompt of each agent. A file goes to the computer
 * when the user picks it, so that Send does not wait for the transfer. The
 * computer keeps it in a private folder and answers with an ID. The prompt
 * then names the IDs. The files of an agent stay here until the computer
 * takes the prompt or the user removes them.
 */
object AgentFiles {
    private val state = MutableStateFlow<Map<String, List<AgentFile>>>(emptyMap())

    /** The files by [slot]. */
    val files: StateFlow<Map<String, List<AgentFile>>> = state.asStateFlow()

    private val keys = AtomicLong()

    /** The payload servers of the uploads that run, by the key of the file. */
    private val servers = ConcurrentHashMap<Long, ServerSocket>()

    /** fluxd takes 4 files of 1 phone at a time. */
    private val uploads = Executors.newFixedThreadPool(3) { Thread(it, "flux-agent-file").apply { isDaemon = true } }

    /** The key of [files] for the agent in [pane] on the computer [deviceId]. */
    fun slot(deviceId: String, pane: String) = "$deviceId|$pane"

    /** Attaches [uris] to the next prompt of the agent in [pane] and sends them to the computer. */
    fun add(core: FluxCore, deviceId: String, pane: String, uris: List<Uri>) {
        val slot = slot(deviceId, pane)
        val free = AGENT_FILES_MAX - state.value[slot].orEmpty().size
        if (uris.size > free) core.toast("Attach at most $AGENT_FILES_MAX files")
        for (uri in uris.take(maxOf(free, 0))) {
            val mime = runCatching { core.app.contentResolver.getType(uri) }.getOrNull().orEmpty()
            val file = AgentFile(keys.incrementAndGet(), uri.toString(), uri.lastPathSegment ?: "file", image = mime.startsWith("image/"))
            state.update { it + (slot to it[slot].orEmpty() + file) }
            uploads.execute { upload(core, deviceId, pane, file, mime) }
        }
    }

    /** Sends the file [key] again after an error. */
    fun retry(core: FluxCore, deviceId: String, pane: String, key: Long) {
        val file = find(key)?.takeIf { it.error != null } ?: return
        change(key) { it.copy(error = null, sent = 0) }
        val mime = runCatching { core.app.contentResolver.getType(file.uri.toUri()) }.getOrNull().orEmpty()
        uploads.execute { upload(core, deviceId, pane, file, mime) }
    }

    /** Removes the files [gone] of the agent in [pane]. An upload that runs stops. */
    fun remove(deviceId: String, pane: String, gone: Collection<Long>) {
        val slot = slot(deviceId, pane)
        state.update { all ->
            val left = all[slot].orEmpty().filter { it.key !in gone }
            if (left.isEmpty()) all - slot else all + (slot to left)
        }
        gone.forEach { stop(it) }
    }

    /** Removes the files for all agents of a computer that is no longer paired. */
    fun forget(deviceId: String) {
        val gone = state.value.filterKeys { it.startsWith("$deviceId|") }
        state.update { it - gone.keys }
        gone.values.flatten().forEach { stop(it.key) }
    }

    /** Handles attached, the answer of the computer to a file. */
    fun onAttached(p: Packet) {
        val key = p.long("request") ?: return
        val id = p.string("file")?.takeIf { it.isNotEmpty() }
        val error = p.string("error")?.takeIf { it.isNotEmpty() } ?: "The computer did not take the file".takeIf { id == null }
        change(key) { if (error == null) it.copy(id = id, error = null) else it.copy(error = error) }
        // After a refusal, the computer does not fetch the file.
        if (error != null) stop(key)
    }

    /** Debug builds only: shows [sample] in the place of picked files. */
    internal fun show(deviceId: String, pane: String, sample: List<AgentFile>) {
        state.update { it + (slot(deviceId, pane) to sample) }
    }

    private fun find(key: Long): AgentFile? = state.value.values.firstNotNullOfOrNull { l -> l.firstOrNull { it.key == key } }

    private fun change(key: Long, edit: (AgentFile) -> AgentFile) {
        state.update { all ->
            all.mapValues { (_, l) -> if (l.any { it.key == key }) l.map { if (it.key == key) edit(it) else it } else l }
        }
    }

    private fun stop(key: Long) {
        servers.remove(key)?.let { runCatching { it.close() } }
    }

    /** Sends 1 file. It runs on [uploads]. */
    private fun upload(core: FluxCore, deviceId: String, pane: String, file: AgentFile, mime: String) {
        val key = file.key
        fun fail(why: String) = change(key) { if (it.ready || it.error != null) it else it.copy(error = why) }
        if (find(key) == null) return
        val d = core.device(deviceId)
        val name = d?.identity?.deviceName ?: "The computer"
        val cert = d?.certificate
        val tls = FluxCore.tls
        if (d == null || cert == null || tls == null) return fail("$name is not reachable")
        var temp: File? = null
        try {
            val source = try {
                open(core.app.contentResolver, file.uri.toUri(), mime) { File.createTempFile("flux-agent", null, core.app.cacheDir).also { temp = it } }
            } catch (e: Exception) {
                Log.w(TAG, "read the file failed", e)
                return fail("The phone could not read the file")
            }
            source.stream.use { input ->
                if (source.size <= 0) return fail("The file is empty")
                if (source.size > AGENT_FILE_MAX) return fail("The file is larger than ${AGENT_FILE_MAX shr 20} MB")
                change(key) { it.copy(name = source.name, size = source.size) }
                val server = Payload.openServer()
                servers[key] = server
                // The user can remove the file before its server is in the map.
                if (find(key) == null) return stop(key)
                val body = bodyOf("kind" to "attach", "pane" to pane, "name" to source.name, "request" to key)
                if (!d.send(Packet(Types.FLUX_HERDR, body, payloadSize = source.size, payloadPort = server.localPort))) {
                    return fail("$name is not reachable")
                }
                Payload.send(tls, server, input, source.size, cert, progress = { n -> change(key) { it.copy(sent = n) } })
                change(key) { it.copy(sent = source.size) }
            }
            core.scheduler.schedule({ fail("$name did not answer") }, ATTACHED_TIMEOUT_MS, TimeUnit.MILLISECONDS)
        } catch (e: Exception) {
            // A file that the user removed, or that the computer refused, already has its end.
            Log.w(TAG, "send the file failed", e)
            fail("The file did not get to $name")
        } finally {
            stop(key)
            temp?.delete()
        }
    }

    /** The content of a file for the computer. */
    private class Source(val name: String, val size: Long, val stream: InputStream)

    /**
     * Opens [uri]. A photo becomes at most [TERMINAL_IMAGE_SIDE] pixels
     * long, because an agent reads no more, and it loses the place and the
     * other data of the camera. A HEIF photo becomes a JPEG, because no
     * agent reads HEIF. Each other file stays as it is.
     */
    private fun open(resolver: ContentResolver, uri: Uri, mime: String, temp: () -> File): Source {
        var name = uri.lastPathSegment ?: "file"
        var size = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                c.getString(0)?.let { name = it }
                if (!c.isNull(1)) size = c.getLong(1)
            }
        }
        name = agentFileName(Share.sanitize(name), MimeTypeMap.getSingleton().getExtensionFromMimeType(mime))
        encoding(mime)?.let { (format, ext) ->
            val data = runCatching { encode(resolver, uri, format) }.getOrNull()
            if (data != null) return Source(name.substringBeforeLast('.') + "." + ext, data.size.toLong(), data.inputStream())
        }
        // The protocol needs the exact size before the transfer. A source without a size goes through a cache file.
        if (size >= 0) return Source(name, size, resolver.openInputStream(uri) ?: throw IOException("no content"))
        val t = temp()
        (resolver.openInputStream(uri) ?: throw IOException("no content")).use { src -> t.outputStream().use { src.copyTo(it) } }
        return Source(name, t.length(), t.inputStream())
    }

    private fun encode(resolver: ContentResolver, uri: Uri, format: Bitmap.CompressFormat): ByteArray {
        val bitmap = boundedBitmap(resolver, uri)
        try {
            val out = ByteArrayOutputStream()
            if (!bitmap.compress(format, PHOTO_QUALITY, out)) throw IOException("the encoder failed")
            return out.toByteArray()
        } finally {
            bitmap.recycle()
        }
    }

    /** How the phone encodes an image of the type [mime], with its extension, or null to send the file as it is. */
    private fun encoding(mime: String): Pair<Bitmap.CompressFormat, String>? = when (mime) {
        "image/png" -> Bitmap.CompressFormat.PNG to "png"
        "image/jpeg", "image/webp", "image/heic", "image/heif", "image/avif" -> Bitmap.CompressFormat.JPEG to "jpg"
        else -> null
    }
}

/** The [name] of a file, with the extension [ext] of its type when it has none, so that the agent knows the type. */
internal fun agentFileName(name: String, ext: String?): String =
    if (ext.isNullOrEmpty() || name.substringAfterLast('.', "").length in 1..12) name else "$name.$ext"

/** True when Send can go out: no file still uploads or failed, and the prompt has text or a file. */
fun agentPromptReady(text: String, files: List<AgentFile>): Boolean =
    files.all { it.ready } && (text.isNotBlank() || files.isNotEmpty())
