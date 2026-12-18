package dev.herdrmobile

import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.ui.HerdrApp
import dev.herdrmobile.ui.HerdrTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

class MainActivity : FragmentActivity() {
    private val model: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        handle(intent)
        AuthWindow.prompt = { verify() }
        setContent { HerdrTheme { HerdrApp(model) } }
    }

    override fun onNewIntent(intent: android.content.Intent) {
        super.onNewIntent(intent)
        handle(intent)
    }

    private fun handle(i: android.content.Intent?) {
        if (i?.action != android.content.Intent.ACTION_VIEW) return
        val uri = i.data ?: return
        // herdrbridge://agent?p=<pane> (from a push alert) only opens the agent; it never answers anything.
        if (uri.host == "agent") model.openPane = uri.getQueryParameter("p") else model.incomingCode = i.dataString
    }

    override fun onStart() { super.onStart(); model.start() }

    // Leaving the app closes the approval window and the live connection.
    override fun onStop() { AuthWindow.lockNow(); model.stop(); super.onStop() }

    override fun onDestroy() { if (isFinishing) AuthWindow.prompt = null; super.onDestroy() }

    private suspend fun verify() = withContext(Dispatchers.Main) {
        suspendCancellableCoroutine { cont ->
            val prompt = BiometricPrompt(this@MainActivity, ContextCompat.getMainExecutor(this@MainActivity), object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) { cont.resume(Unit) }
                override fun onAuthenticationError(code: Int, msg: CharSequence) {
                    if (cont.isActive) cont.resumeWithException(BridgeException(BridgeException.Kind.Cancelled, "Approval cancelled."))
                }
            })
            prompt.authenticate(
                BiometricPrompt.PromptInfo.Builder()
                    .setTitle("Approve action")
                    .setSubtitle("Authorize actions on your agents")
                    .setAllowedAuthenticators(BIOMETRIC_STRONG or DEVICE_CREDENTIAL)
                    .build(),
            )
            cont.invokeOnCancellation { prompt.cancelAuthentication() }
        }
    }
}
