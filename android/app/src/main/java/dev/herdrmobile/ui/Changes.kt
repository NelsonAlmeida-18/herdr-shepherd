package dev.herdrmobile.ui

import android.annotation.SuppressLint
import android.graphics.BitmapFactory
import android.util.Base64
import android.webkit.WebResourceRequest
import android.webkit.WebView
import androidx.activity.compose.BackHandler
import android.webkit.WebViewClient
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.TextButton
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import dev.herdrmobile.AppModel
import dev.herdrmobile.bridge.Changes
import dev.herdrmobile.bridge.MAX_VIEWED_PATHS
import dev.herdrmobile.bridge.Turn
import dev.herdrmobile.bridge.TurnDiff
import dev.herdrmobile.bridge.clockTime
import dev.herdrmobile.bridge.DiffKind
import dev.herdrmobile.bridge.DiffRef
import dev.herdrmobile.bridge.MAX_COMMENT
import dev.herdrmobile.bridge.numberDiffLines
import dev.herdrmobile.bridge.reviewPrompt
import dev.herdrmobile.bridge.FileContent
import dev.herdrmobile.bridge.FileDiff
import dev.herdrmobile.bridge.Status
import dev.herdrmobile.bridge.parseDiff
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChangesScreen(model: AppModel, paneId: String, onBack: () -> Unit, onFile: (String) -> Unit) {
    val client = model.client ?: return
    val scope = rememberCoroutineScope()
    var changes by remember { mutableStateOf<Changes?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val viewed = remember { mutableStateMapOf<String, Boolean>() }
    var notice by remember { mutableStateOf<String?>(null) }
    var showTurns by remember { mutableStateOf(false) }
    var turns by remember { mutableStateOf<List<Turn>?>(null) }
    var turnsProblem by remember { mutableStateOf<String?>(null) }
    var openTurn by remember { mutableStateOf<Turn?>(null) }
    var turnDiff by remember { mutableStateOf<TurnDiff?>(null) }
    LaunchedEffect(paneId) {
        try { changes = client.changes(paneId).also { c -> c.files.forEach { viewed[it.path] = it.viewed } } } catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
    }
    LaunchedEffect(paneId, showTurns) {
        if (!showTurns) return@LaunchedEffect
        try { turns = client.turns(paneId); turnsProblem = null } catch (e: CancellationException) { throw e } catch (e: Exception) { turnsProblem = e.friendly() }
    }
    LaunchedEffect(paneId, openTurn?.n) {
        turnDiff = null
        val t = openTurn ?: return@LaunchedEffect
        try { turnDiff = client.turn(paneId, t.n) } catch (e: CancellationException) { throw e } catch (e: Exception) { turnsProblem = e.friendly(); openTurn = null }
    }
    BackHandler(openTurn != null) { openTurn = null }
    val diffs = remember(changes) { changes?.let { parseDiff(it.diff) }.orEmpty() }
    val turnDiffs = remember(turnDiff) { turnDiff?.let { parseDiff(it.diff) }.orEmpty() }
    var comment by remember { mutableStateOf<Pair<String, DiffRef>?>(null) }

    // Optimistic: flip now, put the old values back if the bridge refuses.
    fun setViewed(paths: List<String>, value: Boolean) {
        val before = paths.associateWith { viewed[it] ?: false }
        paths.forEach { viewed[it] = value }
        notice = null
        scope.launch {
            try { paths.chunked(MAX_VIEWED_PATHS).forEach { client.setViewed(paneId, it, value) } }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { before.forEach { (p, was) -> viewed[p] = was }; notice = e.friendly() }
        }
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text(openTurn?.let { "Turn ${it.n}" } ?: "Changes") }, navigationIcon = { BackButton { if (openTurn != null) openTurn = null else onBack() } },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            if (openTurn == null) Row(Modifier.padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilterChip(!showTurns, { showTurns = false }, { Text("Uncommitted") })
                FilterChip(showTurns, { showTurns = true }, { Text("Turns") })
            }
            val c = changes
            val t = openTurn
            when {
                t != null -> TurnView(t, turnDiff, turnDiffs, turnsProblem, onFile, onComment = { path, ref -> comment = path to ref })
                showTurns -> TurnList(turns, turnsProblem) { openTurn = it }
                problem != null -> Text(problem!!, Modifier.padding(24.dp), color = MaterialTheme.colorScheme.error)
                c == null -> Text("Loading…", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
                c.files.isEmpty() -> Text("No uncommitted changes on ${c.branch}.", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
                else -> LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    item {
                        val done = c.files.count { viewed[it.path] == true }
                        Row(Modifier.padding(bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text("$done of ${c.files.size} reviewed", style = MaterialTheme.typography.titleSmall)
                                Text("${c.files.size} file${if (c.files.size == 1) "" else "s"} on ${c.branch}" + if (c.truncated) " · diff truncated" else "",
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            TextButton(onClick = { setViewed(c.files.filter { viewed[it.path] != true }.map { it.path }, true) },
                                enabled = client.canWrite && done < c.files.size, modifier = Modifier.heightIn(min = 48.dp)) { Text("Mark all reviewed") }
                        }
                        notice?.let { Text(it, Modifier.padding(bottom = 8.dp), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
                    }
                    val shown = diffs.map { it.path }.toSet()
                    items(diffs, key = { "d-" + it.path }) { d ->
                        DiffCard(d, viewed[d.path], client.canWrite, onReviewed = { setViewed(listOf(d.path), it) }, onOpen = { onFile(d.path) }, onComment = { comment = d.path to it })
                    }
                    // Untracked files have no diff: offer them as plain files.
                    items(c.files.filter { it.path !in shown }, key = { "f-" + it.path }) { f ->
                        Row(Modifier.fillMaxWidth().padding(top = 8.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceContainer)
                            .clickable { onFile(f.path) }.padding(start = 4.dp, end = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            ReviewedBox(f.path, viewed[f.path] == true, client.canWrite) { setViewed(listOf(f.path), it) }
                            Text(if (f.status == "??") "new" else f.status, style = MaterialTheme.typography.labelMedium, color = Status.Done.color)
                            Text(f.path, Modifier.weight(1f), fontFamily = FontFamily.Monospace, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Icon(Icons.Filled.ChevronRight, null)
                        }
                    }
                }
            }
        }
    }

    comment?.let { (path, ref) -> CommentSheet(model, paneId, path, ref) { comment = null } }
}

@Composable
private fun ReviewedBox(path: String, checked: Boolean, enabled: Boolean, onChange: (Boolean) -> Unit) =
    Checkbox(checked, onChange, Modifier.semantics { contentDescription = "Reviewed: $path" }, enabled = enabled)

@Composable
private fun TurnList(turns: List<Turn>?, problem: String?, onOpen: (Turn) -> Unit) {
    when {
        problem != null -> Text(problem, Modifier.padding(24.dp), color = MaterialTheme.colorScheme.error)
        turns == null -> Text("Loading…", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
        turns.isEmpty() -> Text("No turns recorded yet.", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
        else -> LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            items(turns, key = { it.n }) { t ->
                val summary = listOf(clockTime(t.started), "${t.files} file${if (t.files == 1) "" else "s"}").filter { it.isNotEmpty() }.joinToString(" · ")
                Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceContainer)
                    .clickable { onOpen(t) }.padding(14.dp).semantics(mergeDescendants = true) { contentDescription = "Turn ${t.n}, $summary" + if (t.running) ", running" else "" },
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Column(Modifier.weight(1f)) {
                        Text("Turn ${t.n}", style = MaterialTheme.typography.titleSmall)
                        Text(summary, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    if (t.running) {
                        CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp, color = Status.Working.color)
                        Text("Running", style = MaterialTheme.typography.labelMedium, color = Status.Working.color)
                    }
                    Icon(Icons.Filled.ChevronRight, null)
                }
            }
        }
    }
}

@Composable
private fun TurnView(turn: Turn, diff: TurnDiff?, diffs: List<FileDiff>, problem: String?, onFile: (String) -> Unit, onComment: (String, DiffRef) -> Unit) {
    when {
        problem != null -> Text(problem, Modifier.padding(24.dp), color = MaterialTheme.colorScheme.error)
        diff == null -> Text("Loading…", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
        diffs.isEmpty() -> Text("No file changes in this turn.", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
        else -> LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            item {
                Text("${turn.files} file${if (turn.files == 1) "" else "s"}" + (clockTime(turn.started).takeIf { it.isNotEmpty() }?.let { " · started $it" } ?: "") +
                    (if (turn.running) " · still running" else "") + if (diff.truncated) " · diff truncated" else "",
                    style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(bottom = 8.dp))
            }
            items(diffs, key = { "t-" + it.path }) { d -> DiffCard(d, null, false, onReviewed = {}, onOpen = { onFile(d.path) }, onComment = { onComment(d.path, it) }) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CommentSheet(model: AppModel, paneId: String, path: String, ref: DiffRef, onDone: () -> Unit) {
    val client = model.client ?: return
    val scope = rememberCoroutineScope()
    var text by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var sent by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }

    ModalBottomSheet(onDismissRequest = onDone, containerColor = MaterialTheme.colorScheme.surfaceContainer) {
        Column(Modifier.navigationBarsPadding().imePadding().padding(horizontal = 16.dp).padding(bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("$path · line ${ref.line} (${if (ref.isNew) "new" else "old"})", fontFamily = FontFamily.Monospace, fontSize = 13.sp, fontWeight = FontWeight.Medium)
            Text(ref.text.ifEmpty { " " }, Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceContainerHigh).padding(10.dp),
                fontFamily = FontFamily.Monospace, fontSize = 12.sp, maxLines = 3, overflow = TextOverflow.Ellipsis)
            OutlinedTextField(text, { text = it.take(MAX_COMMENT) }, Modifier.fillMaxWidth(), label = { Text("Comment") }, minLines = 3, maxLines = 6,
                supportingText = { Text("${text.length}/$MAX_COMMENT") }, enabled = !busy && !sent)
            when {
                sent -> Text("Sent to the agent.", color = Status.Done.color, style = MaterialTheme.typography.bodyMedium)
                problem != null -> Text(problem!!, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
                !client.canWrite -> Text("Read-only. Pair the write key in Settings to send comments.", style = MaterialTheme.typography.bodySmall)
            }
            Button(
                onClick = {
                    busy = true; problem = null
                    scope.launch {
                        try {
                            client.prompt(reviewPrompt(path, ref, text), paneId, client.screen(paneId, 1).revision)
                            sent = true; delay(700); onDone()
                        } catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
                        busy = false
                    }
                },
                enabled = client.canWrite && text.isNotBlank() && !busy && !sent, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
            ) { Text(if (busy) "Sending…" else "Send to agent") }
        }
    }
}

@Composable
private fun DiffCard(d: FileDiff, reviewed: Boolean?, canWrite: Boolean, onReviewed: (Boolean) -> Unit, onOpen: () -> Unit, onComment: (DiffRef) -> Unit) {
    var expanded by remember { mutableStateOf(true) }
    val refs = remember(d) { numberDiffLines(d.lines) }
    Column(Modifier.fillMaxWidth().padding(top = 8.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceContainer)) {
        Row(Modifier.fillMaxWidth().clickable { expanded = !expanded }.padding(start = if (reviewed == null) 12.dp else 4.dp, top = 4.dp, bottom = 4.dp, end = 12.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (reviewed != null) ReviewedBox(d.path, reviewed, canWrite, onReviewed)
            Text(d.path, Modifier.weight(1f), fontFamily = FontFamily.Monospace, fontSize = 13.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("+${d.additions}", color = Status.Done.color, style = MaterialTheme.typography.labelMedium)
            Text("−${d.deletions}", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.labelMedium)
            Text("View", color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge, modifier = Modifier.clickable(onClick = onOpen).padding(4.dp))
        }
        if (expanded) Box(Modifier.horizontalScroll(rememberScrollState())) {
            Column(Modifier.padding(bottom = 8.dp)) {
                d.lines.forEachIndexed { i, l ->
                    val (bg, fg) = when (l.kind) {
                        DiffKind.Add -> Status.Done.color.copy(alpha = 0.16f) to MaterialTheme.colorScheme.onSurface
                        DiffKind.Del -> MaterialTheme.colorScheme.error.copy(alpha = 0.14f) to MaterialTheme.colorScheme.onSurface
                        DiffKind.Hunk -> MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) to MaterialTheme.colorScheme.primary
                        else -> Color.Transparent to MaterialTheme.colorScheme.onSurfaceVariant
                    }
                    val ref = refs[i]
                    Text(l.text.ifEmpty { " " }, color = fg, fontFamily = FontFamily.Monospace, fontSize = 11.sp, softWrap = false,
                        modifier = Modifier.fillMaxWidth().background(bg).then(if (ref != null) Modifier.clickable(onClickLabel = "Comment on line ${ref.line}") { onComment(ref) } else Modifier)
                            .padding(horizontal = 12.dp, vertical = 1.dp))
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FileScreen(model: AppModel, paneId: String, path: String, onBack: () -> Unit) {
    val client = model.client ?: return
    var file by remember { mutableStateOf<FileContent?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var preview by remember { mutableStateOf(true) }
    LaunchedEffect(paneId, path) {
        try { file = client.file(paneId, path) } catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
    }
    val renderable = path.substringAfterLast('.').lowercase() in setOf("html", "htm", "svg")

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text(path.substringAfterLast('/'), maxLines = 1, overflow = TextOverflow.Ellipsis) }, navigationIcon = { BackButton(onBack) },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            val f = file
            when {
                problem != null -> Text(problem!!, Modifier.padding(24.dp), color = MaterialTheme.colorScheme.error)
                f == null -> Text("Loading…", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
                f.kind == "image" -> {
                    val bmp = remember(f) { f.base64?.let { runCatching { Base64.decode(it, Base64.DEFAULT) }.getOrNull() }?.let { BitmapFactory.decodeByteArray(it, 0, it.size) } }
                    if (bmp != null) Image(bmp.asImageBitmap(), path, Modifier.fillMaxSize().padding(16.dp)) else Text("This image can't be displayed.", Modifier.padding(24.dp))
                }
                f.kind == "text" -> {
                    if (renderable) Row(Modifier.padding(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(preview, { preview = true }, { Text("Preview") }); FilterChip(!preview, { preview = false }, { Text("Source") })
                    }
                    if (renderable && preview) SafeHtml(f.text.orEmpty())
                    else Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                        Box(Modifier.horizontalScroll(rememberScrollState()).padding(16.dp)) {
                            SelectionContainer { Text(f.text.orEmpty(), fontFamily = FontFamily.Monospace, fontSize = 12.sp, lineHeight = 17.sp, softWrap = false) }
                        }
                    }
                }
                else -> Text("This file type can't be previewed (${f.size} bytes).", Modifier.padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** HTML/SVG rendered with JavaScript off, no network and no navigation: a generated page can't phone home or run code. */
@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun SafeHtml(html: String) {
    val csp = "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'\">"
    AndroidView(modifier = Modifier.fillMaxSize(), factory = { ctx ->
        WebView(ctx).apply {
            settings.javaScriptEnabled = false
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            settings.blockNetworkLoads = true
            settings.setSupportMultipleWindows(false)
            settings.builtInZoomControls = true
            settings.displayZoomControls = false
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) = true
            }
            val page = if (html.trimStart().startsWith("<svg") || html.trimStart().startsWith("<?xml")) "<html><body style='margin:0'>$html</body></html>" else html
            loadDataWithBaseURL(null, csp + page, "text/html", "utf-8", null)
        }
    })
}
