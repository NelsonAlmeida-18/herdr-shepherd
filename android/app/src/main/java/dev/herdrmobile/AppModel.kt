package dev.herdrmobile

import android.app.Application
import android.os.Build
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.herdrmobile.bridge.Agent
import dev.herdrmobile.bridge.BridgeClient
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.bridge.Inbox
import dev.herdrmobile.bridge.Pairing
import dev.herdrmobile.bridge.PairingOffer
import dev.herdrmobile.bridge.Status
import dev.herdrmobile.bridge.Terminal
import dev.herdrmobile.bridge.tail
import kotlinx.coroutines.CancellationException
import dev.herdrmobile.bridge.BatteryStatus
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

sealed interface Link {
    data object Idle : Link
    data object Connecting : Link
    data object Live : Link
    data class Offline(val reason: String) : Link

    val label get() = when (this) { Idle -> "Not connected"; Connecting -> "Connecting"; Live -> "Live"; is Offline -> "Offline" }
}

fun Throwable.friendly() = message?.takeIf { it.isNotBlank() } ?: javaClass.simpleName

class AppModel(app: Application) : AndroidViewModel(app) {
    private val prefs = app.getSharedPreferences("herdr", 0)
    val vault = KeyVault(app)

    var client by mutableStateOf<BridgeClient?>(null); private set
    var agents by mutableStateOf<List<Agent>>(emptyList()); private set
    var battery by mutableStateOf<BatteryStatus?>(null); private set
    private var batteryAt = 0L
    var terminals by mutableStateOf<List<Terminal>>(emptyList()); private set
    var link by mutableStateOf<Link>(Link.Idle); private set
    var loaded by mutableStateOf(false); private set
    var hardwareBacked by mutableStateOf(true); private set

    /** Pairing code handed in by a `herdrbridge://pair` link. */
    var incomingCode by mutableStateOf<String?>(null)

    /** Agent to open, handed in by a `herdrbridge://agent` link from a push alert. */
    var openPane by mutableStateOf<String?>(null)

    /** What each blocked agent is asking, so the list can show it without opening the agent. */
    val questions = mutableStateMapOf<String, String>()
    private val questionAt = mutableMapOf<String, Long>()
    private var loop: Job? = null

    var inbox by mutableStateOf(Inbox(prefs.getStringSet("unread", null).orEmpty(), prefs.getStringSet("pinned", null).orEmpty())); private set
    private fun saveInbox(i: Inbox) {
        inbox = i
        prefs.edit().putStringSet("unread", i.unread).putStringSet("pinned", i.pinned).apply()
    }
    fun markRead(id: String) { if (id in inbox.unread) saveInbox(inbox.markRead(id)) }
    fun togglePin(id: String) = saveInbox(inbox.togglePin(id))

    /** Swipe action: Esc without opening the agent, so the revision is read just before sending. */
    suspend fun escape(pane: String) {
        val c = client ?: return
        c.sendKeys(listOf("esc"), pane, c.screen(pane, 1).revision)
        refresh()
    }

    init { configure() }

    fun configure(): Boolean {
        val url = prefs.getString(URL_KEY, null)
        val r = if (url != null) vault.signer(vault.readId, false) else null
        if (url == null || r == null) { client = null; return false }
        val w = vault.signer(vault.writeId, false)
        hardwareBacked = r.hardwareBacked && (w?.hardwareBacked ?: true)
        client = runCatching { BridgeClient(BridgeClient.checkBase(url), r, w) }.getOrNull()
        return client != null
    }

    val url: String? get() = prefs.getString(URL_KEY, null)

    fun reset() {
        stop(); vault.forget()
        prefs.edit().remove(URL_KEY).apply()
        agents = emptyList(); terminals = emptyList(); questions.clear(); loaded = false; client = null
    }

    /** Creates this install's keys, sends only the public halves, then connects. */
    suspend fun pair(offer: PairingOffer) {
        if (!vault.hasKeys()) vault.newIdentity(Build.MODEL)
        val (r, w) = try {
            vault.signer(vault.readId, true)!! to vault.signer(vault.writeId, true)!!
        } catch (e: Exception) {
            vault.forget()
            throw BridgeException(BridgeException.Kind.Server, "Couldn't create the keys (${e.friendly()}). Set a screen lock (PIN, pattern or biometrics) in Android settings, then try again.")
        }
        try { Pairing.enroll(offer, r, w) } catch (e: BridgeException) {
            if (e.kind == BridgeException.Kind.AlreadyPaired) vault.forget()
            throw e
        }
        prefs.edit().putString(URL_KEY, offer.base.toString().trimEnd('/')).apply()
        configure(); start()
    }

    fun start() {
        val c = client ?: return
        if (loop?.isActive == true) return
        link = Link.Connecting
        loop = viewModelScope.launch {
            var wait = 2000L
            while (true) {
                try {
                    c.events().collect { opened ->
                        if (opened) { wait = 2000; link = Link.Live }
                        refresh()
                    }
                    throw BridgeException(BridgeException.Kind.Offline, "Connection closed.")
                } catch (e: CancellationException) { throw e } catch (e: Exception) {
                    link = Link.Offline(e.friendly())
                    if ((e as? BridgeException)?.kind == BridgeException.Kind.Unauthorized) return@launch // retrying can't fix it
                    delay(wait); wait = (wait * 2).coerceAtMost(30_000)
                }
            }
        }
    }

    fun stop() { loop?.cancel(); loop = null; link = Link.Idle }

    suspend fun refresh() {
        val c = client ?: return
        try {
            agents = c.agents(); loaded = true
            inbox.update(agents).let { if (it != inbox) saveInbox(it) }
            if (link is Link.Offline) link = Link.Live
        } catch (e: CancellationException) { throw e } catch (e: Exception) { link = Link.Offline(e.friendly()); return }
        terminals = runCatching { c.terminals() }.getOrDefault(emptyList())
        if (System.currentTimeMillis() - batteryAt > 20_000) {
            batteryAt = System.currentTimeMillis()
            battery = runCatching { c.battery() }.getOrNull()
        }
        val blocked = agents.filter { it.status == Status.Blocked }.take(5)
        questions.keys.retainAll(blocked.map { it.paneId }.toSet())
        for (a in blocked) {
            val now = System.currentTimeMillis()
            if (now - (questionAt[a.paneId] ?: 0) < 2000) continue
            questionAt[a.paneId] = now
            runCatching { c.screen(a.paneId) }.getOrNull()?.let { questions[a.paneId] = it.prompt?.question?.ifBlank { null } ?: it.text.tail(2) }
        }
    }

    companion object { const val URL_KEY = "bridgeURL" }
}
