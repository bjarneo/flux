package org.omarchy.flux.ui

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import org.omarchy.flux.core.AGENT_FILES_MAX
import org.omarchy.flux.core.AgentFile

/** The height of an attached file above the composer. */
private val FileTile = 64.dp

/**
 * The attach key at the start of the composer. A tap opens a menu with
 * Photos and Files. [onPicked] gets the files that the user picked. In the
 * demo, [sample] takes the tap, because a sample computer takes no file.
 */
@Composable
internal fun AttachKey(enabled: Boolean, sample: (() -> Unit)?, onPicked: (List<Uri>) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(AGENT_FILES_MAX)) { if (it.isNotEmpty()) onPicked(it) }
    val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { if (it.isNotEmpty()) onPicked(it) }
    Box {
        Box(
            Modifier.size(48.dp).clip(CircleShape)
                .clickable(enabled = enabled, onClickLabel = "Attach photos or files", role = Role.Button) { if (sample != null) sample() else open = true }
                .semantics { contentDescription = "Attach" },
            contentAlignment = Alignment.Center,
        ) { Sym(Ic.add, tint = if (enabled) Tn.text else Tn.sub, size = 22.dp) }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            DropdownMenuItem(text = { Text("Photos") }, leadingIcon = { Sym(Ic.gallery) }, onClick = {
                open = false
                photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
            })
            DropdownMenuItem(text = { Text("Files") }, leadingIcon = { Sym(Ic.file) }, onClick = {
                open = false
                files.launch(arrayOf("*/*"))
            })
        }
    }
}

/**
 * The files for the next prompt, in 1 row that scrolls. An image shows its
 * picture, and each other file shows its name and size. A ring shows the
 * upload. A file that did not upload has a red border, and a tap on it
 * tries again.
 */
@Composable
internal fun AttachedFiles(files: List<AgentFile>, onRemove: (AgentFile) -> Unit, onRetry: (AgentFile) -> Unit) {
    val scroll = rememberScrollState()
    // A new file shows at the end of the row.
    LaunchedEffect(files.size) { scroll.animateScrollTo(scroll.maxValue) }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(Modifier.fillMaxWidth().horizontalScroll(scroll), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for (f in files) FileCell(f, { onRemove(f) }, { onRetry(f) })
        }
        files.firstOrNull { it.error != null }?.let { f ->
            T("${f.name}: ${f.error}. Tap it to try again.", Modifier.padding(horizontal = 4.dp), size = 12, color = Tn.red, lineHeight = 1.3f)
        }
    }
}

@Composable
private fun FileCell(f: AgentFile, onRemove: () -> Unit, onRetry: () -> Unit) {
    val shape = RoundedCornerShape(12.dp)
    val state = when {
        f.error != null -> "Not sent"
        f.ready -> "Attached"
        else -> "Uploads"
    }
    val picture = if (f.image) rememberThumbnail(f.uri, 192) else null
    Box(
        Modifier.height(FileTile).clip(shape).background(Tn.bg).border(1.dp, if (f.error != null) Tn.red else Tn.lineHi, shape)
            .then(if (f.error != null) Modifier.clickable(onClickLabel = "Try again", role = Role.Button, onClick = onRetry) else Modifier)
            .semantics(mergeDescendants = false) {
                contentDescription = f.name
                stateDescription = state
            },
    ) {
        if (f.image) {
            Box(Modifier.size(FileTile), contentAlignment = Alignment.Center) {
                if (picture != null) Image(picture, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) else Stripes(Modifier.fillMaxSize())
                // The picture is dim until the computer has it.
                if (!f.ready) Box(Modifier.fillMaxSize().background(Tn.bg.copy(alpha = 0.6f)))
                FileState(f)
            }
        } else {
            Row(
                Modifier.height(FileTile).padding(start = 12.dp, end = 34.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.size(24.dp), contentAlignment = Alignment.Center) { if (f.ready) Sym(Ic.file, tint = Tn.blue, size = 22.dp) else FileState(f) }
                Column(Modifier.widthIn(max = 148.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    T(f.name, size = 13, weight = FontWeight.Medium, maxLines = 1)
                    T(if (f.error != null) "Not sent" else if (f.size > 0) bytes(f.size) else "File", size = 11, color = Tn.sub, maxLines = 1)
                }
            }
        }
        // The key is 24 dp, and its touch area reaches the corner of the tile.
        Box(
            Modifier.align(Alignment.TopEnd).size(34.dp).clickable(onClickLabel = "Remove ${f.name}", role = Role.Button, onClick = onRemove)
                .semantics { contentDescription = "Remove ${f.name}" },
            contentAlignment = Alignment.Center,
        ) {
            Box(Modifier.size(20.dp).clip(CircleShape).background(Tn.tile).border(1.dp, Tn.lineHi, CircleShape), contentAlignment = Alignment.Center) {
                Sym(Ic.close, tint = Tn.text, size = 13.dp)
            }
        }
    }
}

/** The upload of a file: a ring that fills, or the retry icon after an error. A file that the computer has shows nothing. */
@Composable
private fun FileState(f: AgentFile) {
    val part = f.progress
    when {
        f.ready -> Unit
        f.error != null -> Sym(Ic.refresh, tint = Tn.red, size = 22.dp)
        // The computer still saves the file after its last byte.
        part == null || part >= 1f -> RingSpinner(22.dp, color = Tn.blue)
        else -> UploadRing(part, Tn.blue, Tn.lineHi)
    }
}

@Composable
private fun UploadRing(part: Float, color: Color, track: Color) {
    Box(
        Modifier.size(22.dp).drawBehind {
            val w = 2.5.dp.toPx()
            val box = Size(size.width - w, size.height - w)
            drawArc(track, 0f, 360f, useCenter = false, topLeft = Offset(w / 2, w / 2), size = box, style = Stroke(w))
            drawArc(color, -90f, 360f * part, useCenter = false, topLeft = Offset(w / 2, w / 2), size = box, style = Stroke(w, cap = StrokeCap.Round))
        },
    )
}
