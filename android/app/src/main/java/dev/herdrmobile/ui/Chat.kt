package dev.herdrmobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import dev.herdrmobile.AppModel
import dev.herdrmobile.bridge.Transcript
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(model: AppModel, paneId: String, onBack: () -> Unit) {
    val client = model.client ?: return
    var t by remember { mutableStateOf<Transcript?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var limit by remember { mutableIntStateOf(60) }
    val list = rememberLazyListState()

    LaunchedEffect(paneId, limit) {
        while (true) {
            try { t = client.transcript(paneId, limit); problem = null }
            catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
            delay(2000)
        }
    }
    val last = t?.messages?.lastOrNull()?.i
    // Follow new messages only if the reader is already near the bottom (or this is the first load).
    LaunchedEffect(last) {
        val n = list.layoutInfo.totalItemsCount
        val seen = list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1
        if (n > 0 && (seen < 0 || seen >= n - 3)) list.scrollToItem(n - 1)
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text("Chat history") }, navigationIcon = { BackButton(onBack) },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Box(Modifier.padding(pad).fillMaxSize()) {
            val msgs = t?.messages.orEmpty()
            if (msgs.isEmpty()) {
                Text(problem ?: if (t == null) "Loading…" else "No messages yet.", Modifier.align(Alignment.Center).padding(24.dp),
                    color = if (problem != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
            } else {
                LazyColumn(Modifier.fillMaxSize(), list, contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (t?.hasMore == true && limit < 500) item(key = "more") {
                        TextButton(onClick = { limit = (limit * 2).coerceAtMost(500) }) { Text("Load earlier messages") }
                    }
                    items(msgs, key = { it.i }) { m ->
                        when (m.role) {
                            "user" -> Bubble(m.text, mine = true)
                            "assistant" -> Bubble(m.text, mine = false)
                            else -> Text(m.text, style = MaterialTheme.typography.labelSmall, fontFamily = FontFamily.Monospace, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(horizontal = 4.dp), maxLines = 2)
                        }
                    }
                }
            }
            if (problem != null && msgs.isNotEmpty()) Text(problem!!, Modifier.align(Alignment.BottomCenter).padding(12.dp), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun Bubble(text: String, mine: Boolean) {
    Box(Modifier.fillMaxWidth(), contentAlignment = if (mine) Alignment.CenterEnd else Alignment.CenterStart) {
        SelectionContainer {
            Text(
                text, style = MaterialTheme.typography.bodyMedium,
                color = if (mine) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.widthIn(max = 340.dp).clip(RoundedCornerShape(18.dp))
                    .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceContainer).padding(horizontal = 14.dp, vertical = 10.dp),
            )
        }
    }
}
