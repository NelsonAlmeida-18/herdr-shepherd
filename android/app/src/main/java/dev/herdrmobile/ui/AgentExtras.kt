package dev.herdrmobile.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color as AndroidColor
import android.graphics.ImageDecoder
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.filled.HelpOutline
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MicNone
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.VerifiedUser
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.herdrmobile.AppModel
import dev.herdrmobile.bridge.AutoApproveStatus
import dev.herdrmobile.bridge.BridgeClient
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.bridge.DispatchTemplate
import dev.herdrmobile.bridge.MAX_UPLOAD_BYTES
import dev.herdrmobile.bridge.MergePr
import dev.herdrmobile.bridge.Readiness
import dev.herdrmobile.bridge.Status
import dev.herdrmobile.bridge.checksText
import dev.herdrmobile.bridge.clockTime
import dev.herdrmobile.bridge.fitWithin
import dev.herdrmobile.bridge.readiness
import dev.herdrmobile.bridge.sampleSize
import dev.herdrmobile.bridge.threadsText
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream

/** Pull request readiness for the agent's branch. Hidden unless the branch has a PR. */
@Composable
fun MergeCard(client: BridgeClient, paneId: String) {
    var pr by remember(paneId) { mutableStateOf<MergePr?>(null) }
    var error by remember(paneId) { mutableStateOf<String?>(null) }
    var loading by remember(paneId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    suspend fun load() {
        loading = true
        try { pr = client.merge(paneId); error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.friendly() }
        loading = false
    }
    LaunchedEffect(paneId) { load() }

    val p = pr ?: return
    // A failed refresh must not leave a stale "Ready" on screen.
    val verdict = if (error != null) Readiness.Unknown else p.readiness
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceContainer).padding(start = 12.dp, top = 4.dp, bottom = 10.dp, end = 4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("#${p.number} ${p.title}", Modifier.weight(1f), style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (loading) CircularProgressIndicator(Modifier.padding(12.dp).size(24.dp), strokeWidth = 2.dp)
            else IconButton(onClick = { scope.launch { load() } }) { Icon(Icons.Filled.Refresh, contentDescription = "Refresh merge status") }
        }
        Column(Modifier.padding(end = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            ReadinessBadge(verdict)
            Text("${p.checksText} · Review threads: ${p.threadsText} · To-dos: ${p.openTodos}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (verdict == Readiness.Unknown) Text(error?.let { "Couldn't refresh: $it" } ?: "Some inputs are unknown, so this can't be called ready.", style = MaterialTheme.typography.bodySmall)
            if (verdict == Readiness.Blocked) p.blockers.forEach { Text("• $it", style = MaterialTheme.typography.bodySmall) }
        }
    }
}

@Composable
private fun ReadinessBadge(r: Readiness) {
    val (icon, color, text) = when (r) {
        Readiness.Ready -> Triple(Icons.Filled.CheckCircle, Status.Done.color, "Ready to merge")
        Readiness.Blocked -> Triple(Icons.Filled.Error, MaterialTheme.colorScheme.error, "Blocked")
        Readiness.Unknown -> Triple(Icons.Filled.HelpOutline, MaterialTheme.colorScheme.onSurfaceVariant, "Can't tell yet")
    }
    Row(
        Modifier.clip(CircleShape).background(color.copy(alpha = 0.14f)).padding(horizontal = 10.dp, vertical = 4.dp).clearAndSetSemantics { contentDescription = text },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(16.dp))
        Text(text, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Medium)
    }
}

/** Shown only when the Mac's owner opted in. The phone can ask for a time-boxed window but never widens what is approved. */
@Composable
fun AutoApproveRow(client: BridgeClient, paneId: String, onError: (String) -> Unit) {
    var st by remember(paneId) { mutableStateOf<AutoApproveStatus?>(null) }
    var busy by remember(paneId) { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(paneId) {
        while (true) {
            try { st = client.autoApprove(paneId) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            delay(15_000)
        }
    }

    fun set(minutes: Int) {
        busy = true
        scope.launch {
            try { st = client.setAutoApprove(paneId, minutes).copy(available = true, approved = if (minutes == 0) 0 else st?.approved ?: 0) }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) {
                if ((e as? BridgeException)?.kind == BridgeException.Kind.Forbidden) st = st?.copy(available = false)
                onError(e.friendly())
            }
            busy = false
        }
    }

    val s = st?.takeIf { it.available } ?: return
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceContainer).padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Filled.VerifiedUser, null, Modifier.size(20.dp), tint = if (s.enabled) Status.Done.color else MaterialTheme.colorScheme.onSurfaceVariant)
            if (s.enabled) {
                Text("Auto-approving safe read-only commands until ${clockTime(s.until)}" + if (s.approved > 0) " · ${s.approved} approved" else "",
                    Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
                TextButton(onClick = { set(0) }, enabled = !busy, modifier = Modifier.heightIn(min = 48.dp)) { Text("Stop", color = MaterialTheme.colorScheme.error) }
            } else {
                Text("Auto-approve safe commands", Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
                Box {
                    OutlinedButton(onClick = { menu = true }, enabled = !busy, modifier = Modifier.heightIn(min = 48.dp)) { Text(if (busy) "Starting…" else "Turn on") }
                    DropdownMenu(menu, { menu = false }) {
                        listOf(5 to "5 minutes", 15 to "15 minutes", 60 to "1 hour").forEach { (m, label) ->
                            DropdownMenuItem(text = { Text(label) }, onClick = { menu = false; set(m) })
                        }
                    }
                }
            }
        }
        Text("Only low-risk, read-only commands are approved. Anything else still waits for you.", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Decodes with the photo's rotation applied, fits [fitWithin] and re-encodes as JPEG under [MAX_UPLOAD_BYTES]. */
suspend fun prepareImage(ctx: Context, uri: Uri): ByteArray = withContext(Dispatchers.Default) {
    val bmp = ImageDecoder.decodeBitmap(ImageDecoder.createSource(ctx.contentResolver, uri)) { d, info, _ ->
        d.setAllocator(ImageDecoder.ALLOCATOR_SOFTWARE)
        d.setTargetSampleSize(sampleSize(info.size.width, info.size.height))
    }
    val (w, h) = fitWithin(bmp.width, bmp.height)
    // JPEG has no alpha: flatten onto white so transparent PNGs don't turn black.
    val flat = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
    Canvas(flat).apply { drawColor(AndroidColor.WHITE); drawBitmap(Bitmap.createScaledBitmap(bmp, w, h, true), 0f, 0f, null) }
    var q = 85
    var bytes: ByteArray
    do {
        bytes = ByteArrayOutputStream().also { flat.compress(Bitmap.CompressFormat.JPEG, q, it) }.toByteArray()
        q -= 15
    } while (bytes.size >= MAX_UPLOAD_BYTES && q >= 40)
    bytes
}

/** Starts an agent from a template the Mac's owner defined. Starting can take up to ~40 s. */
@Composable
fun DispatchDialog(model: AppModel, templates: List<DispatchTemplate>, onDone: () -> Unit, onAgent: (String) -> Unit) {
    val client = model.client ?: return
    val scope = rememberCoroutineScope()
    var picked by remember { mutableStateOf(templates.first().name) }
    var prompt by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val dictation = rememberDictation(onText = { prompt = (prompt.trim() + " " + it).trim() }, onError = { problem = it })

    AlertDialog(
        onDismissRequest = { if (!busy) onDone() },
        title = { Text("New agent") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                templates.forEach { t ->
                    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).selectable(picked == t.name, enabled = !busy, role = Role.RadioButton) { picked = t.name },
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        RadioButton(picked == t.name, onClick = null, enabled = !busy)
                        Column {
                            Text(t.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(listOf(t.agent, t.repo).filter { it.isNotEmpty() }.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
                Row(verticalAlignment = Alignment.Top) {
                    OutlinedTextField(prompt, { prompt = it }, Modifier.weight(1f), label = { Text("What should it do?") }, minLines = 3, maxLines = 6, enabled = !busy)
                    if (dictation != null) IconButton(onClick = dictation.toggle, enabled = !busy) {
                        Icon(if (dictation.listening) Icons.Filled.Mic else Icons.Filled.MicNone, contentDescription = if (dictation.listening) "Stop dictating" else "Dictate",
                            tint = if (dictation.listening) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
                    }
                }
                if (busy) Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    Text("Starting… this can take up to 40 seconds.", style = MaterialTheme.typography.bodySmall)
                }
                problem?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
            }
        },
        confirmButton = {
            TextButton(enabled = !busy && prompt.isNotBlank(), onClick = {
                busy = true; problem = null
                scope.launch {
                    try {
                        val r = client.dispatch(picked, prompt.trim())
                        model.refresh(); onAgent(r.pane); onDone()
                    } catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
                    busy = false
                }
            }) { Text("Start") }
        },
        dismissButton = { TextButton(onClick = onDone, enabled = !busy) { Text("Cancel") } },
    )
}
