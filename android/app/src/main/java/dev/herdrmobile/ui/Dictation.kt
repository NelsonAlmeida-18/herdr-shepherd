package dev.herdrmobile.ui

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat

class Dictation(val listening: Boolean, val toggle: () -> Unit)

/**
 * Speech to text through the on-device recognizer only, so audio never leaves the phone.
 * Returns null when this phone has no on-device recognizer (the keyboard's own mic still works).
 * The result goes to [onText] for the user to review; it is never sent automatically.
 */
@Composable
fun rememberDictation(onText: (String) -> Unit, onError: (String) -> Unit): Dictation? {
    val ctx = LocalContext.current
    if (Build.VERSION.SDK_INT < 31 || !SpeechRecognizer.isOnDeviceRecognitionAvailable(ctx)) return null
    var listening by remember { mutableStateOf(false) }
    val text by rememberUpdatedState(onText)
    val fail by rememberUpdatedState(onError)
    val rec = remember {
        SpeechRecognizer.createOnDeviceSpeechRecognizer(ctx).also {
            it.setRecognitionListener(object : RecognitionListener {
                override fun onResults(r: Bundle?) {
                    listening = false
                    r?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()?.let(text)
                }
                override fun onError(error: Int) {
                    listening = false
                    if (error != SpeechRecognizer.ERROR_NO_MATCH && error != SpeechRecognizer.ERROR_SPEECH_TIMEOUT && error != SpeechRecognizer.ERROR_CLIENT) fail("Dictation failed (code $error).")
                }
                override fun onReadyForSpeech(p: Bundle?) {}
                override fun onBeginningOfSpeech() {}
                override fun onRmsChanged(v: Float) {}
                override fun onBufferReceived(b: ByteArray?) {}
                override fun onEndOfSpeech() {}
                override fun onPartialResults(p: Bundle?) {}
                override fun onEvent(t: Int, p: Bundle?) {}
            })
        }
    }
    DisposableEffect(rec) { onDispose { rec.destroy() } }

    val intent = remember {
        Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
            .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
    }
    fun begin() { listening = true; rec.startListening(intent) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        if (ok) begin() else fail("Allow the microphone for herdr in Settings to dictate.")
    }
    return Dictation(listening) {
        when {
            listening -> { rec.stopListening() }
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED -> begin()
            else -> ask.launch(Manifest.permission.RECORD_AUDIO)
        }
    }
}
