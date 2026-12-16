package dev.herdrmobile.ui

import android.Manifest
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.QrCodeScanner
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import com.google.mlkit.vision.barcode.BarcodeScannerOptions
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage
import dev.herdrmobile.AppModel
import dev.herdrmobile.AuthWindow
import dev.herdrmobile.bridge.PairingOffer
import dev.herdrmobile.friendly
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import java.util.concurrent.Executors

@Composable
fun SetupScreen(model: AppModel) {
    val scope = rememberCoroutineScope()
    var code by remember { mutableStateOf("") }
    var offer by remember { mutableStateOf<PairingOffer?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var scanning by remember { mutableStateOf(false) }

    fun review(s: String) {
        error = null
        offer = PairingOffer.parse(s) ?: run { error = "That isn't a herdr pairing code."; null }
    }
    // A herdrbridge://pair link opened from the system camera or a message.
    LaunchedEffect(model.incomingCode) { model.incomingCode?.let { code = it; review(it); model.incomingCode = null } }

    if (scanning) { QrScanner(onCode = { scanning = false; code = it; review(it) }, onClose = { scanning = false }); return }

    Scaffold(containerColor = MaterialTheme.colorScheme.background) { pad ->
        Column(Modifier.padding(pad).verticalScroll(rememberScrollState()).padding(24.dp), verticalArrangement = Arrangement.spacedBy(20.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(Icons.Filled.QrCodeScanner, null, Modifier.size(56.dp).padding(top = 8.dp), tint = MaterialTheme.colorScheme.primary)
            Text("Connect to your computer", style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
            Text("Nothing is exposed to the internet. This phone reaches your computer over your private Tailscale network.",
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surfaceContainer).padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("On your computer", style = MaterialTheme.typography.titleSmall)
                Text("Press prefix + Option + P inside herdr, or run herdr-bridge pair in any terminal. The code works once and expires in 5 minutes.", style = MaterialTheme.typography.bodyMedium)
            }
            Button({ scanning = true }, Modifier.fillMaxWidth().heightIn(min = 52.dp), enabled = !busy) { Text("Scan QR code") }
            OutlinedTextField(code, { code = it }, Modifier.fillMaxWidth(), label = { Text("Or paste the pairing code") }, singleLine = true, enabled = !busy,
                trailingIcon = { if (code.isNotBlank()) TextButton({ review(code) }) { Text("Continue") } })
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium) }
            if (busy) Text("Pairing…", color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }

    offer?.let { o ->
        AlertDialog(
            onDismissRequest = { offer = null },
            title = { Text("Pair with ${o.host}?") },
            text = { Text("Only continue if you just ran the pair command on your own computer.") },
            confirmButton = {
                TextButton({
                    offer = null; busy = true; error = null
                    scope.launch {
                        try { model.pair(o); code = "" } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.friendly() }
                        busy = false
                    }
                }) { Text("Pair") }
            },
            dismissButton = { TextButton({ offer = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun QrScanner(onCode: (String) -> Unit, onClose: () -> Unit) {
    val ctx = LocalContext.current
    var granted by remember { mutableStateOf(ContextCompat.checkSelfPermission(ctx, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted = it; if (!it) onClose() }
    LaunchedEffect(Unit) { if (!granted) ask.launch(Manifest.permission.CAMERA) }
    val owner = LocalLifecycleOwner.current

    Box(Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Color.Black)) {
        if (granted) AndroidView(modifier = Modifier.fillMaxSize(), factory = { c ->
            val view = PreviewView(c)
            val scanner = BarcodeScanning.getClient(BarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build())
            val exec = Executors.newSingleThreadExecutor()
            ProcessCameraProvider.getInstance(c).apply {
                addListener({
                    val analysis = ImageAnalysis.Builder().setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST).build()
                    var done = false
                    analysis.setAnalyzer(exec) { proxy ->
                        val img = proxy.image
                        if (img == null || done) { proxy.close(); return@setAnalyzer }
                        scanner.process(InputImage.fromMediaImage(img, proxy.imageInfo.rotationDegrees))
                            .addOnSuccessListener { list ->
                                list.firstNotNullOfOrNull { it.rawValue }?.takeIf { PairingOffer.parse(it) != null }?.let { done = true; onCode(it) }
                            }
                            .addOnCompleteListener { proxy.close() }
                    }
                    val provider = get()
                    provider.unbindAll()
                    provider.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }, analysis)
                }, ContextCompat.getMainExecutor(c))
            }
            view
        })
        Row(Modifier.statusBarsPadding().padding(8.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClose) { Icon(Icons.Filled.Close, "Close scanner", tint = androidx.compose.ui.graphics.Color.White) }
            Text("Point at the QR code on your computer", color = androidx.compose.ui.graphics.Color.White, style = MaterialTheme.typography.bodyMedium)
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(model: AppModel, onBack: () -> Unit) {
    val ctx = LocalContext.current
    var ttl by remember { mutableStateOf(AuthWindow.ttl(ctx)) }
    var confirm by remember { mutableStateOf(false) }
    val vault = model.vault

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = { TopAppBar(title = { Text("Settings") }, navigationIcon = { BackButton(onBack) },
            colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background)) },
    ) { pad ->
        Column(Modifier.padding(pad).verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
            Card("Connection") {
                Text(model.url ?: "", fontFamily = FontFamily.Monospace, fontSize = 13.sp)
                Text(model.link.label + (if (model.client?.canWrite == true) " · can answer agents" else " · read-only"), style = MaterialTheme.typography.bodyMedium)
                Text(
                    if (model.hardwareBacked) "Keys live in this phone's secure hardware and can't be copied off it."
                    else "This phone has no secure hardware, so keys are protected by the Android Keystore in software.",
                    style = MaterialTheme.typography.bodySmall, color = if (model.hardwareBacked) MaterialTheme.colorScheme.onSurfaceVariant else Status_Blocked(),
                )
            }
            Card("Approval window") {
                Text("Approving an action asks for your fingerprint, face or screen lock. Choose how long that stays valid.", style = MaterialTheme.typography.bodyMedium)
                val options = listOf(0 to "Every action", 15 to "15 s", 60 to "1 min", 120 to "2 min", 300 to "5 min")
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    options.forEach { (s, label) -> FilterChip(ttl == s, { ttl = s; AuthWindow.setTtl(ctx, s) }, { Text(label) }) }
                }
                Text("The window closes when you leave the app.", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Card("Revoke this phone") {
                val cmd = "herdr-bridge devices rm --id ${vault.writeId}\nherdr-bridge devices rm --id ${vault.readId}"
                Text("Run on your computer to cut this phone off:", style = MaterialTheme.typography.bodyMedium)
                Text(cmd, fontFamily = FontFamily.Monospace, fontSize = 12.sp)
                OutlinedButton({ (ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager).setPrimaryClip(ClipData.newPlainText("revoke", cmd)) }) { Text("Copy commands") }
            }
            OutlinedButton({ confirm = true }, Modifier.fillMaxWidth(), colors = androidx.compose.material3.ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error)) { Text("Forget this computer") }
            Text("Herdr Mobile 0.1.0", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.align(Alignment.CenterHorizontally))
        }
    }
    if (confirm) AlertDialog(
        onDismissRequest = { confirm = false },
        title = { Text("Forget this computer?") },
        text = { Text("This deletes the keys on this phone. Remove them from the computer too (see Revoke) so they stop working there.") },
        confirmButton = { TextButton({ confirm = false; model.reset() }) { Text("Forget", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton({ confirm = false }) { Text("Cancel") } },
    )
}

@Composable
private fun Status_Blocked() = dev.herdrmobile.bridge.Status.Blocked.color

@Composable
private fun Card(title: String, content: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surfaceContainer).padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text(title, style = MaterialTheme.typography.titleSmall)
        content()
    }
}
