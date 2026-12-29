package dev.herdrmobile.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Chat
import androidx.compose.material.icons.automirrored.filled.Notes
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.AttachFile
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Difference
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MicNone
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.LockOpen
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.herdrmobile.AppModel
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import dev.herdrmobile.bridge.Risk
import dev.herdrmobile.bridge.isYes
import dev.herdrmobile.bridge.matchSpokenOption
import dev.herdrmobile.AuthWindow
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.bridge.Prompt
import dev.herdrmobile.bridge.PromptOption
import dev.herdrmobile.bridge.Screen
import dev.herdrmobile.bridge.Status
import dev.herdrmobile.bridge.withImageRef
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AgentDetailScreen(model: AppModel, paneId: String, onBack: () -> Unit, onChat: () -> Unit, onNotes: () -> Unit, onChanges: () -> Unit) {
    val client = model.client ?: return
    val scope = rememberCoroutineScope()
    val agent = model.agents.firstOrNull { it.paneId == paneId }
    val status = agent?.status ?: Status.Unknown
    val gone = model.loaded && agent == null

    var screen by remember { mutableStateOf<Screen?>(null) }
    var updated by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var problem by remember { mutableStateOf<String?>(null) }
    var sendError by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }
    var lines by remember { mutableIntStateOf(200) }
    var confirmStop by remember { mutableStateOf(false) }
    var dictated by remember { mutableStateOf(false) }
    val dictation = rememberDictation(onText = { draft = (draft.trim() + " " + it).trim(); dictated = true }, onError = { sendError = it })
    var uploading by remember { mutableStateOf(false) }
    val ctx = LocalContext.current
    val pickImage = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) {
            uploading = true; sendError = null
            scope.launch {
                try {
                    val jpeg = try { prepareImage(ctx, uri) } catch (e: CancellationException) { throw e } catch (e: Exception) { throw IllegalStateException("Couldn't read that image.") }
                    draft = withImageRef(draft, client.upload(paneId, jpeg).path)
                } catch (e: CancellationException) { throw e } catch (e: Exception) { sendError = e.friendly() }
                uploading = false
            }
        }
    }

    suspend fun load() {
        try { screen = client.screen(paneId, lines); updated = System.currentTimeMillis(); problem = null; model.markRead(paneId) }
        catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
    }

    LaunchedEffect(paneId, lines) {
        while (true) { load(); delay(if (model.agents.firstOrNull { it.paneId == paneId }?.status == Status.Working) 1000 else 2000) }
    }

    fun send(keys: List<String>? = null, text: String? = null) {
        val rev = screen?.revision ?: return
        busy = true; sendError = null
        scope.launch {
            try {
                keys?.let { client.sendKeys(it, paneId, rev) }
                text?.let { client.prompt(it, paneId, rev); draft = ""; dictated = false }
            } catch (e: CancellationException) { throw e } catch (e: Exception) { sendError = e.friendly() }
            busy = false
            load(); model.refresh()
        }
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title = { Text(agent?.displayName ?: "Agent") },
                navigationIcon = { BackButton(onBack) },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
                actions = {
                    IconButton(onClick = onChat) { Icon(Icons.AutoMirrored.Filled.Chat, contentDescription = "Chat history") }
                    IconButton(onClick = onNotes) { Icon(Icons.AutoMirrored.Filled.Notes, contentDescription = "Notes") }
                    IconButton(onClick = onChanges) { Icon(Icons.Filled.Difference, contentDescription = "Changes") }
                },
            )
        },
        bottomBar = {
            Surface(color = MaterialTheme.colorScheme.surfaceContainer, tonalElevation = 2.dp) {
                Column(Modifier.navigationBarsPadding().imePadding().padding(horizontal = 16.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    if (!client.canWrite) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Filled.Lock, null, Modifier.size(18.dp))
                            Text("Read-only. Pair the write key in Settings to answer agents.", style = MaterialTheme.typography.bodySmall)
                        }
                    } else {
                        // Only offered while the agent is waiting: a stray "y" sent to an idle agent would be typed into its prompt.
                        if (status == Status.Blocked) {
                            val p = screen?.prompt
                            val ok = !busy && screen != null && !gone
                            if (p != null) PromptCard(p, ok, onError = { sendError = it }) { send(listOf(it)) }
                            else AnswerRow(enabled = ok, onNo = { send(listOf("n")) }, onYes = { send(listOf("y")) })
                        }
                        // Dictation never sends by itself: one deliberate tap, after you have read what was heard.
                        if (dictated && draft.isNotBlank() && !busy && screen != null && !gone) {
                            androidx.compose.material3.FilledTonalButton(onClick = { send(text = draft) }, Modifier.fillMaxWidth()) {
                                Text("Send: " + draft, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                        }
                        KeyBar(enabled = screen != null && !gone && !busy, onKey = { send(listOf(it)) }, onStop = { confirmStop = true })
                        Composer(draft, { draft = it }, busy, status == Status.Working, enabled = screen != null && !gone, dictation = dictation,
                            uploading = uploading, onAttach = { pickImage.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                            onSend = { send(text = draft) }, onStop = { confirmStop = true })
                        UnlockChip()
                    }
                }
            }
        },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            StatusStrip(status, updated, gone, sendError ?: problem)
            if (!gone) {
                MergeCard(client, paneId)
                if (client.canWrite) AutoApproveRow(client, paneId) { sendError = it }
            }
            val scroll = rememberScrollState()
            LaunchedEffect(screen?.text) { scroll.scrollTo(scroll.maxValue) }
            Column(Modifier.weight(1f).verticalScroll(scroll)) {
                ScreenCard(screen?.text.orEmpty(), older = screen?.truncated == true && lines < MAX_LINES) { lines = (lines * 3).coerceAtMost(MAX_LINES) }
            }
        }
    }

    if (confirmStop) AlertDialog(
        onDismissRequest = { confirmStop = false },
        title = { Text("Interrupt this agent?") }, text = { Text("This stops what the agent is doing right now.") },
        confirmButton = { TextButton(onClick = { confirmStop = false; send(listOf("ctrl+c")) }) { Text("Send Ctrl-C", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = { confirmStop = false }) { Text("Cancel") } },
    )
}

@Composable
private fun StatusStrip(status: Status, updated: Long, gone: Boolean, problem: String?) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) { while (true) { now = System.currentTimeMillis(); delay(1000) } }
    val age = ((now - updated) / 1000).toInt()
    Column(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainer).padding(horizontal = 16.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            StatusPill(status)
            Row(Modifier.weight(1f), horizontalArrangement = Arrangement.End) {
                Text(if (age < 6) "Live" else "Updated ${age}s ago", style = MaterialTheme.typography.labelMedium,
                    color = if (age < 15) MaterialTheme.colorScheme.onSurfaceVariant else Status.Blocked.color)
            }
        }
        if (gone) Text("This agent has exited.", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        if (problem != null) Text(problem, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
    }
}

/** The agent's own choices. Each button sends that option's digit, so "Yes, and don't ask again" is reachable. */
@Composable
private fun PromptCard(p: Prompt, enabled: Boolean, onError: (String) -> Unit, onPick: (String) -> Unit) {
    var heard by remember(p) { mutableStateOf<PromptOption?>(null) }
    var missed by remember(p) { mutableStateOf(false) }
    var confirm by remember(p) { mutableStateOf<PromptOption?>(null) }
    val dictation = rememberDictation(onText = { t -> heard = matchSpokenOption(t, p.options); missed = heard == null }, onError = onError)
    val high = p.risk?.level == "high"

    fun pick(o: PromptOption) {
        heard = null; missed = false
        if (high && o.isYes) confirm = o else onPick(o.key)
    }

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.Top) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val title = if (p.kind == "plan") "Plan ready for review" else p.question
                if (title.isNotBlank()) Text(title, style = MaterialTheme.typography.titleSmall, maxLines = 4)
                p.risk?.let { RiskBadge(it) }
            }
            if (dictation != null) IconButton(onClick = { heard = null; missed = false; dictation.toggle() }, enabled = enabled) {
                Icon(if (dictation.listening) Icons.Filled.Mic else Icons.Filled.MicNone, contentDescription = if (dictation.listening) "Stop listening" else "Answer by voice",
                    tint = if (dictation.listening) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
            }
        }
        when {
            p.kind == "command" && !p.command.isNullOrBlank() -> CodeBox(p.command)
            p.kind == "plan" && p.context.isNotBlank() ->
                Text(p.context.trim(), Modifier.heightIn(max = 160.dp).verticalScroll(rememberScrollState()), style = MaterialTheme.typography.bodySmall)
        }
        heard?.let { o ->
            androidx.compose.material3.FilledTonalButton(onClick = { pick(o) }, enabled = enabled, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) {
                Text("Send: " + o.label, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        if (missed) Text("Didn't match an option", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        p.options.forEachIndexed { i, o ->
            val primary = i == 0
            (if (primary) Button(onClick = { pick(o) }, enabled = enabled, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) { OptionLabel(o) }
            else OutlinedButton(onClick = { pick(o) }, enabled = enabled, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)) { OptionLabel(o) })
        }
    }

    confirm?.let { o ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text("Approve high-risk action?") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    p.risk?.let { RiskBadge(it) }
                    if (!p.command.isNullOrBlank()) CodeBox(p.command)
                    Text("This will send \"${o.label}\" to the agent.", style = MaterialTheme.typography.bodySmall)
                }
            },
            confirmButton = { TextButton(onClick = { confirm = null; onPick(o.key) }) { Text("Approve", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { confirm = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun CodeBox(text: String) {
    Text(text.trim(), Modifier.fillMaxWidth().heightIn(max = 120.dp).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceContainerHigh)
        .verticalScroll(rememberScrollState()).padding(10.dp), fontFamily = FontFamily.Monospace, fontSize = 12.sp)
}

@Composable
private fun RiskBadge(risk: Risk) {
    val text = (listOf(risk.label) + risk.tags).joinToString(" · ")
    Row(
        Modifier.clip(CircleShape).background(risk.color.copy(alpha = 0.14f)).padding(horizontal = 10.dp, vertical = 4.dp).clearAndSetSemantics { contentDescription = text },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(risk.icon, contentDescription = null, tint = risk.color, modifier = Modifier.size(16.dp))
        Text(text, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Medium)
    }
}

@Composable
private fun OptionLabel(o: PromptOption) {
    Text("${o.key}  ${o.label}", maxLines = 2, modifier = Modifier.fillMaxWidth())
}

@Composable
private fun AnswerRow(enabled: Boolean, onNo: () -> Unit, onYes: () -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        OutlinedButton(onClick = onNo, enabled = enabled, modifier = Modifier.weight(1f).heightIn(min = 48.dp)) {
            Icon(Icons.Filled.Close, null, Modifier.size(18.dp)); Text("  No")
        }
        Button(onClick = onYes, enabled = enabled, modifier = Modifier.weight(1f).heightIn(min = 48.dp)) {
            Icon(Icons.Filled.Check, null, Modifier.size(18.dp)); Text("  Yes")
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Composer(draft: String, onDraft: (String) -> Unit, busy: Boolean, working: Boolean, enabled: Boolean, dictation: Dictation?,
                     uploading: Boolean, onAttach: () -> Unit, onSend: () -> Unit, onStop: () -> Unit) {
    Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        if (uploading) CircularProgressIndicator(Modifier.padding(12.dp).size(24.dp), strokeWidth = 2.dp)
        else IconButton(onClick = onAttach, enabled = enabled && !busy) { Icon(Icons.Filled.AttachFile, contentDescription = "Attach image") }
        if (working) IconButton(onClick = onStop, enabled = enabled) { Icon(Icons.Filled.Stop, contentDescription = "Stop the agent", tint = MaterialTheme.colorScheme.error) }
        TextField(
            draft, onDraft, Modifier.weight(1f), placeholder = { Text("Message the agent") }, maxLines = 4, enabled = enabled,
            shape = RoundedCornerShape(24.dp),
            colors = TextFieldDefaults.colors(focusedIndicatorColor = androidx.compose.ui.graphics.Color.Transparent, unfocusedIndicatorColor = androidx.compose.ui.graphics.Color.Transparent,
                disabledIndicatorColor = androidx.compose.ui.graphics.Color.Transparent),
            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
        )
        if (dictation != null) IconButton(onClick = dictation.toggle, enabled = enabled && !busy) {
            Icon(if (dictation.listening) Icons.Filled.Mic else Icons.Filled.MicNone, contentDescription = if (dictation.listening) "Stop dictating" else "Dictate",
                tint = if (dictation.listening) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
        }
        if (busy) CircularProgressIndicator(Modifier.padding(12.dp).size(24.dp), strokeWidth = 2.dp)
        else IconButton(onClick = onSend, enabled = enabled && draft.isNotBlank()) { Icon(Icons.AutoMirrored.Filled.Send, contentDescription = "Send", tint = MaterialTheme.colorScheme.primary) }
    }
}

/** Always-visible terminal keys. Only keys the bridge allowlists; Ctrl-C asks first. */
@Composable
private fun KeyBar(enabled: Boolean, onKey: (String) -> Unit, onStop: () -> Unit) {
    val keys = listOf("Esc" to "esc", "Tab" to "tab", "⇧Tab" to "shift+tab", "←" to "left", "↓" to "down", "↑" to "up", "→" to "right", "⏎" to "enter", "1" to "1", "2" to "2", "3" to "3")
    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        for ((label, key) in keys) OutlinedButton(onClick = { onKey(key) }, enabled = enabled, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp),
            modifier = Modifier.heightIn(min = 40.dp).semantics { contentDescription = "Key $label" }) { Text(label, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace) }
        OutlinedButton(onClick = onStop, enabled = enabled, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp), modifier = Modifier.heightIn(min = 40.dp).semantics { contentDescription = "Interrupt, Control C" },
            colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error)) { Text("^C", fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace) }
    }
}

/** Shows the approval window the user opened, with a way to close it early. */
@Composable
private fun UnlockChip() {
    val until by AuthWindow.unlockedUntil.collectAsState()
    var left by remember { mutableIntStateOf(0) }
    LaunchedEffect(until) { while (true) { left = AuthWindow.remainingSeconds(); delay(500) } }
    if (left > 0) {
        OutlinedButton(onClick = { AuthWindow.lockNow() }, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp, vertical = 2.dp)) {
            Icon(Icons.Filled.LockOpen, null, Modifier.size(16.dp))
            Text("  Approvals unlocked %d:%02d · Lock".format(left / 60, left % 60), style = MaterialTheme.typography.labelMedium)
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TerminalScreen(model: AppModel, paneId: String, onBack: () -> Unit) {
    val client = model.client ?: return
    val term = model.terminals.firstOrNull { it.paneId == paneId }
    var screen by remember { mutableStateOf<Screen?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var lines by remember { mutableIntStateOf(200) }
    LaunchedEffect(paneId, lines) {
        while (true) {
            try { screen = client.screen(paneId, lines, terminal = true); problem = null }
            catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
            delay(1000)
        }
    }
    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text(term?.displayName ?: "Terminal") }, navigationIcon = { BackButton(onBack) },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            Text(problem ?: "Read-only: the bridge has no input route for plain terminals.", style = MaterialTheme.typography.bodySmall,
                color = if (problem != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
            val scroll = rememberScrollState()
            LaunchedEffect(screen?.text) { scroll.scrollTo(scroll.maxValue) }
            Column(Modifier.weight(1f).verticalScroll(scroll)) {
                ScreenCard(screen?.text.orEmpty(), older = screen?.truncated == true && lines < MAX_LINES) { lines = (lines * 3).coerceAtMost(MAX_LINES) }
            }
        }
    }
}
