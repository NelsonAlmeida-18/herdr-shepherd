package dev.herdrmobile.ui

import android.net.Uri
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material.icons.filled.PushPin
import androidx.compose.material3.Button
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.navigation.navArgument
import dev.herdrmobile.AppModel
import dev.herdrmobile.Link
import dev.herdrmobile.friendly
import dev.herdrmobile.bridge.Agent
import dev.herdrmobile.bridge.DispatchTemplate
import kotlinx.coroutines.CancellationException
import dev.herdrmobile.bridge.Status
import kotlinx.coroutines.launch

@Composable
fun HerdrApp(model: AppModel) {
    if (model.client == null) { SetupScreen(model); return }
    val nav = rememberNavController()
    val pane = navArgument("pane") { type = NavType.StringType }
    androidx.compose.runtime.LaunchedEffect(model.openPane) {
        model.openPane?.let { nav.navigate("agent/" + Uri.encode(it)); model.openPane = null }
    }
    NavHost(nav, startDestination = "list") {
        composable("list") {
            AgentListScreen(model, onAgent = { nav.navigate("agent/" + Uri.encode(it)) }, onTerminal = { nav.navigate("terminal/" + Uri.encode(it)) }, onSettings = { nav.navigate("settings") })
        }
        composable("agent/{pane}", listOf(pane)) { e ->
            val id = e.arguments!!.getString("pane")!!
            AgentDetailScreen(model, id, onBack = { nav.popBackStack() }, onChat = { nav.navigate("chat/" + Uri.encode(id)) }, onNotes = { nav.navigate("notes/" + Uri.encode(id)) }, onChanges = { nav.navigate("changes/" + Uri.encode(id)) })
        }
        composable("terminal/{pane}", listOf(pane)) { e -> TerminalScreen(model, e.arguments!!.getString("pane")!!) { nav.popBackStack() } }
        composable("chat/{pane}", listOf(pane)) { e -> ChatScreen(model, e.arguments!!.getString("pane")!!) { nav.popBackStack() } }
        composable("notes/{pane}", listOf(pane)) { e -> NotesScreen(model, e.arguments!!.getString("pane")!!) { nav.popBackStack() } }
        composable("changes/{pane}", listOf(pane)) { e ->
            val id = e.arguments!!.getString("pane")!!
            ChangesScreen(model, id, onBack = { nav.popBackStack() }, onFile = { nav.navigate("file/" + Uri.encode(id) + "?path=" + Uri.encode(it)) })
        }
        composable("file/{pane}?path={path}", listOf(pane, navArgument("path") { type = NavType.StringType })) { e ->
            FileScreen(model, e.arguments!!.getString("pane")!!, e.arguments!!.getString("path")!!) { nav.popBackStack() }
        }
        composable("settings") { SettingsScreen(model, { nav.popBackStack() }, { nav.navigate("security") }) }
        composable("security") { SecurityScreen(model) { nav.popBackStack() } }
    }
}

@Composable
fun BackButton(onBack: () -> Unit) =
    IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back") }

@Composable
fun ConnectionPill(link: Link) {
    val (color, text) = when (link) {
        Link.Live -> Status.Done.color to "Live"
        Link.Connecting -> MaterialTheme.colorScheme.onSurfaceVariant to "Connecting"
        is Link.Offline -> Status.Blocked.color to "Offline"
        Link.Idle -> MaterialTheme.colorScheme.onSurfaceVariant to "Paused"
    }
    Row(
        Modifier.clip(CircleShape).background(color.copy(alpha = 0.14f)).padding(horizontal = 10.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Box(Modifier.size(8.dp).clip(CircleShape).background(color))
        Text(text, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Medium)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AgentListScreen(model: AppModel, onAgent: (String) -> Unit, onTerminal: (String) -> Unit, onSettings: () -> Unit) {
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    var templates by remember { mutableStateOf<List<DispatchTemplate>>(emptyList()) }
    var newAgent by remember { mutableStateOf(false) }
    val live = model.link == Link.Live
    LaunchedEffect(model.client, live) {
        val c = model.client ?: return@LaunchedEffect
        if (live) try { templates = c.dispatchTemplates().let { if (it.available) it.templates else emptyList() } } catch (e: CancellationException) { throw e } catch (_: Exception) { }
    }
    var escError by remember { mutableStateOf<String?>(null) }
    val groups = listOf(
        Triple("Needs you", Status.Blocked, model.agents.filter { it.status == Status.Blocked }),
        Triple("Done", Status.Done, model.agents.filter { it.status == Status.Done }),
        Triple("Working", Status.Working, model.agents.filter { it.status == Status.Working }),
        Triple("Idle", Status.Idle, model.agents.filter { it.status !in setOf(Status.Blocked, Status.Done, Status.Working) }),
    ).map { Triple(it.first, it.second, model.inbox.sorted(it.third)) }.filter { it.third.isNotEmpty() }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title = { Text("Agents", fontWeight = FontWeight.SemiBold) },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
                actions = {
                    ConnectionPill(model.link)
                    if (templates.isNotEmpty() && model.client?.canWrite == true) IconButton(onClick = { newAgent = true }) { Icon(Icons.Filled.Add, contentDescription = "New agent") }
                    IconButton(onClick = onSettings) { Icon(Icons.Filled.Settings, contentDescription = "Settings") }
                },
            )
        },
    ) { pad ->
        PullToRefreshBox(refreshing, { scope.launch { refreshing = true; model.refresh(); refreshing = false } }, Modifier.padding(pad).fillMaxSize()) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                (model.link as? Link.Offline)?.let { item { Banner(it.reason) } }
                model.battery?.warning?.let { item { Banner(it) } }
                escError?.let { item { Banner(it) } }
                for ((title, status, list) in groups) {
                    item(key = "h-$title") { SectionHeader(title, list.size, status) }
                    items(list, key = { it.paneId }) { a ->
                        SwipeRow(model, a, onError = { escError = it }) {
                            AgentRow(a, model.questions[a.paneId], unread = a.paneId in model.inbox.unread, pinned = a.paneId in model.inbox.pinned) { onAgent(a.paneId) }
                        }
                    }
                }
                if (model.terminals.isNotEmpty()) {
                    item(key = "h-term") { SectionHeader("Terminals · read-only", model.terminals.size, null) }
                    items(model.terminals, key = { "t-" + it.paneId }) { t ->
                        Row(
                            Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surfaceContainer)
                                .clickable { onTerminal(t.paneId) }.padding(14.dp),
                            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Icon(Icons.Filled.Terminal, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            Column {
                                Text(t.displayName, style = MaterialTheme.typography.titleMedium)
                                t.cwd?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                            }
                        }
                    }
                }
                if (model.loaded && model.agents.isEmpty() && model.terminals.isEmpty()) item { Empty("No agents running", "Start an agent in herdr on your computer. It shows up here.") }
                if (!model.loaded && model.link is Link.Offline) item {
                    Empty("Can't reach your computer", "Check that the bridge is running and that Tailscale is connected.") {
                        Button(onClick = { scope.launch { model.refresh() } }) { Text("Try again") }
                    }
                }
            }
        }
    }

    if (newAgent && templates.isNotEmpty()) DispatchDialog(model, templates, onDone = { newAgent = false }, onAgent = onAgent)
}

@Composable
private fun SectionHeader(title: String, count: Int, status: Status?) {
    Row(Modifier.padding(top = 12.dp, bottom = 2.dp, start = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
        Text(count.toString(), style = MaterialTheme.typography.labelLarge, color = status?.color ?: MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Swipe right: pin or unpin (and mark read). Swipe left: send Esc. Both snap back. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SwipeRow(model: AppModel, a: Agent, onError: (String?) -> Unit, content: @Composable () -> Unit) {
    val scope = rememberCoroutineScope()
    val canEsc = model.client?.canWrite == true
    val state = rememberSwipeToDismissBoxState(confirmValueChange = { v ->
        when (v) {
            SwipeToDismissBoxValue.StartToEnd -> { model.togglePin(a.paneId); model.markRead(a.paneId) }
            SwipeToDismissBoxValue.EndToStart -> if (canEsc) scope.launch {
                try { model.escape(a.paneId); onError(null) } catch (e: CancellationException) { throw e } catch (e: Exception) { onError("Esc not sent: " + e.friendly()) }
            }
            else -> {}
        }
        false
    })
    SwipeToDismissBox(state, enableDismissFromEndToStart = canEsc, backgroundContent = {
        Box(Modifier.fillMaxSize().clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.secondaryContainer).padding(horizontal = 20.dp),
            contentAlignment = if (state.dismissDirection == SwipeToDismissBoxValue.EndToStart) Alignment.CenterEnd else Alignment.CenterStart) {
            if (state.dismissDirection == SwipeToDismissBoxValue.EndToStart) Text("Esc", fontWeight = FontWeight.SemiBold)
            else Icon(Icons.Filled.PushPin, contentDescription = if (a.paneId in model.inbox.pinned) "Unpin" else "Pin")
        }
    }, content = { content() })
}

@Composable
private fun AgentRow(a: Agent, question: String?, unread: Boolean, pinned: Boolean, onClick: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surfaceContainer)
            .clickable(onClick = onClick).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(if (unread) MaterialTheme.colorScheme.primary else androidx.compose.ui.graphics.Color.Transparent))
            StatusGlyph(a.status)
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(a.displayName, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    if (pinned) Icon(Icons.Filled.PushPin, contentDescription = "Pinned", Modifier.size(14.dp), tint = MaterialTheme.colorScheme.primary)
                }
                Text(listOfNotNull(a.folder, a.status.label, if (unread) "unread" else null).joinToString(" · "), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
            }
        }
        if (a.status == Status.Blocked && !question.isNullOrBlank()) {
            Text(question, style = MaterialTheme.typography.bodySmall, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace, maxLines = 2, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(Status.Blocked.color.copy(alpha = 0.10f)).padding(10.dp))
        }
    }
}

@Composable
fun Banner(text: String) {
    Text(text, color = Status.Blocked.color, style = MaterialTheme.typography.bodyMedium,
        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Status.Blocked.color.copy(alpha = 0.12f)).padding(12.dp))
}

@Composable
fun Empty(title: String, detail: String, action: (@Composable () -> Unit)? = null) {
    Column(Modifier.fillMaxWidth().padding(vertical = 48.dp, horizontal = 16.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        Text(detail, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
        if (action != null) { Spacer(Modifier.width(1.dp)); action() }
    }
}
