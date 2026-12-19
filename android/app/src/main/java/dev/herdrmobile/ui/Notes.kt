package dev.herdrmobile.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.herdrmobile.AppModel
import dev.herdrmobile.bridge.SessionNote
import dev.herdrmobile.bridge.clockTime
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/** Free-text notes kept on the computer for this agent session; the Mac side can add them too (`herdr-bridge notes`). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NotesScreen(model: AppModel, paneId: String, onBack: () -> Unit) {
    val client = model.client ?: return
    val scope = rememberCoroutineScope()
    var notes by remember { mutableStateOf<List<SessionNote>?>(null) }
    var draft by remember { mutableStateOf("") }
    var problem by remember { mutableStateOf<String?>(null) }

    fun run(block: suspend () -> List<SessionNote>) = scope.launch {
        try { notes = block(); problem = null }
        catch (e: CancellationException) { throw e } catch (e: Exception) { problem = e.friendly() }
    }
    LaunchedEffect(paneId) { run { client.notes(paneId) } }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text("Notes") }, navigationIcon = { BackButton(onBack) },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            problem?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium) }
            if (client.canWrite) {
                OutlinedTextField(draft, { draft = it }, Modifier.fillMaxWidth(), placeholder = { Text("Write a note…") }, minLines = 2, maxLines = 6)
                Button({ val t = draft; draft = ""; run { client.addNote(paneId, t) } }, enabled = draft.isNotBlank()) { Text("Save note") }
            } else Text("Read-only. Pair the write key to add notes.", style = MaterialTheme.typography.bodySmall)
            if (notes?.isEmpty() == true) Text("No notes yet.", color = MaterialTheme.colorScheme.onSurfaceVariant)
            LazyColumn(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                items(notes ?: emptyList(), key = { it.id }) { n ->
                    Row(verticalAlignment = Alignment.Top) {
                        Column(Modifier.weight(1f)) {
                            SelectionContainer { Text(n.text, style = MaterialTheme.typography.bodyLarge) }
                            Text("${if (n.from == "pc") "Computer" else "Phone"} · ${clockTime(n.time)}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (client.canWrite) TextButton({ run { client.deleteNote(paneId, n.id) } }) { Text("Delete", color = MaterialTheme.colorScheme.error) }
                    }
                }
            }
        }
    }
}
