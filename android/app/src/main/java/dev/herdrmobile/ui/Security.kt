package dev.herdrmobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.herdrmobile.AppModel
import dev.herdrmobile.bridge.AuditEntry
import dev.herdrmobile.bridge.BluetoothLid
import dev.herdrmobile.bridge.DeviceInfo
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private sealed interface Ask {
    data class Revoke(val d: DeviceInfo) : Ask
    data object Panic : Ask
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SecurityScreen(model: AppModel, onBack: () -> Unit) {
    val client = model.client ?: return
    val scope = rememberCoroutineScope()
    var devices by remember { mutableStateOf<List<DeviceInfo>>(emptyList()) }
    var audit by remember { mutableStateOf<List<AuditEntry>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var ask by remember { mutableStateOf<Ask?>(null) }
    var bt by remember { mutableStateOf<BluetoothLid?>(null) }

    // Routine polling is hidden: only writes, failures and security events are interesting.
    suspend fun load() {
        try { devices = client.devices(); audit = client.audit(200).filter { it.method != "GET" || (it.status ?: 200) >= 400 }.take(40); error = null }
        catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.friendly() }
    }
    LaunchedEffect(Unit) { load(); bt = runCatching { client.bluetoothLid() }.getOrNull() }

    // Revoking this phone (or panic) also removes the keys here; anything else just refreshes.
    fun act(a: Ask) = scope.launch {
        try {
            when (a) {
                is Ask.Revoke -> { client.revoke(a.d.id); if (a.d.self) { model.reset(); return@launch } }
                Ask.Panic -> { client.panic(); model.reset(); return@launch }
            }
            load()
        } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.friendly() }
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text("Devices & activity") }, navigationIcon = { BackButton(onBack) },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Column(Modifier.padding(pad).verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium) }
            bt?.takeIf { it.available }?.let { b ->
                Card("Computer") {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text("Disconnect Bluetooth audio when the lid closes", style = MaterialTheme.typography.bodyLarge)
                            Text("Headphones and earbuds only. Lets them switch back to your phone while the computer keeps running closed.",
                                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Switch(b.enabled, enabled = client.canWrite, onCheckedChange = { on ->
                            scope.launch {
                                try { bt = client.setBluetoothLid(on); error = null }
                                catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.friendly() }
                            }
                        })
                    }
                }
            }
            Card("Paired devices") {
                if (devices.isEmpty()) Text("Loading…", color = MaterialTheme.colorScheme.onSurfaceVariant)
                devices.groupBy { it.name }.forEach { (name, keys) ->
                    val me = keys.first()
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(name + if (keys.any { it.self }) "  ·  this phone" else "", style = MaterialTheme.typography.bodyLarge)
                            Text(keys.joinToString(" + ") { it.scope }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (client.canWrite) TextButton({ ask = Ask.Revoke(me.copy(self = keys.any { it.self })) }) { Text("Revoke", color = MaterialTheme.colorScheme.error) }
                    }
                }
                if (!client.canWrite) Text("This phone is read-only, so it can't revoke devices. Use herdr-bridge devices rm on the computer.", style = MaterialTheme.typography.bodySmall)
            }
            Card("Recent activity") {
                if (audit.isEmpty()) Text("Nothing yet.", color = MaterialTheme.colorScheme.onSurfaceVariant)
                audit.forEach {
                    val what = if (it.method != null) "${it.method} ${it.path}" else it.msg
                    Text("${it.time?.take(19)?.replace('T', ' ') ?: ""}  ${it.key ?: ""}\n$what  ${it.status ?: ""}", fontFamily = FontFamily.Monospace, fontSize = 11.sp,
                        color = if ((it.status ?: 200) >= 400 || it.msg == "panic") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface)
                }
            }
            if (client.canWrite) OutlinedButton({ ask = Ask.Panic }, Modifier.fillMaxWidth(),
                colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error)) { Text("Panic: revoke every device") }
        }
    }

    ask?.let { a ->
        AlertDialog(
            onDismissRequest = { ask = null },
            title = { Text(when { a is Ask.Revoke && a.d.self -> "Revoke this phone?"; a is Ask.Revoke -> "Revoke ${a.d.name}?"; else -> "Revoke every device?" }) },
            text = { Text(if (a is Ask.Revoke) "That device stops working immediately." else "Every phone, including this one, is cut off at once. Pairing again needs your computer.") },
            confirmButton = { TextButton({ ask = null; act(a) }) { Text("Revoke", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton({ ask = null }) { Text("Cancel") } },
        )
    }
}
