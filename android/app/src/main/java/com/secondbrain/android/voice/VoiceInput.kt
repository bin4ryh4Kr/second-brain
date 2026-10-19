package com.secondbrain.android.voice

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.Context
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
import com.secondbrain.android.brain

/** True when this phone can recognize speech without sending audio anywhere (Android 12+). */
fun onDeviceRecognitionAvailable(context: Context): Boolean =
    Build.VERSION.SDK_INT >= 31 && SpeechRecognizer.isOnDeviceRecognitionAvailable(context)

/** Dictation state for a screen. Recognition runs on the device's speech service, not on the brain server. */
class VoiceInput internal constructor() {
    var listening by mutableStateOf(false)
        internal set
    /** Live transcript while the user is still speaking. */
    var partial by mutableStateOf("")
        internal set
    internal var startImpl: () -> Unit = {}
    internal var stopImpl: () -> Unit = {}
    fun start() = startImpl()
    fun stop() = stopImpl()
}

/**
 * Wires up SpeechRecognizer with the RECORD_AUDIO permission flow. Falls back
 * to the system's recognizer activity when no in-process service is available.
 */
@Composable
fun rememberVoiceInput(onResult: (String) -> Unit, onError: (String) -> Unit): VoiceInput {
    val context = LocalContext.current
    val voice = remember { VoiceInput() }
    val result by rememberUpdatedState(onResult)
    val error by rememberUpdatedState(onError)

    val fallback = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val text = r.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        if (r.resultCode == Activity.RESULT_OK && !text.isNullOrBlank()) result(text)
    }

    // "On-device only" (the default) uses the on-device recognizer where the
    // phone has one; otherwise it asks the system recognizer to stay offline,
    // which most honour once the offline language pack is downloaded.
    val onDevice = context.brain.settings.onDeviceDictation
    val recognizer = remember(onDevice) {
        when {
            onDevice && onDeviceRecognitionAvailable(context) -> SpeechRecognizer.createOnDeviceSpeechRecognizer(context)
            SpeechRecognizer.isRecognitionAvailable(context) -> SpeechRecognizer.createSpeechRecognizer(context)
            else -> null
        }
    }

    fun intent() = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
        putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
        putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
        if (onDevice) putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, true)
    }

    fun listen() {
        if (recognizer == null) {
            runCatching { fallback.launch(intent()) }.onFailure { error("No speech recognizer on this device") }
            return
        }
        voice.partial = ""
        voice.listening = true
        recognizer.startListening(intent())
    }

    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) listen() else error("Microphone permission is needed for voice capture")
    }

    DisposableEffect(recognizer) {
        recognizer?.setRecognitionListener(object : RecognitionListener {
            override fun onResults(results: Bundle?) {
                voice.listening = false
                val text = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()
                voice.partial = ""
                if (!text.isNullOrBlank()) result(text)
            }
            override fun onPartialResults(partialResults: Bundle?) {
                voice.partial = partialResults?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)
                    ?.firstOrNull().orEmpty()
            }
            override fun onError(code: Int) {
                voice.listening = false
                voice.partial = ""
                if (code != SpeechRecognizer.ERROR_NO_MATCH && code != SpeechRecognizer.ERROR_CLIENT) {
                    error(errorText(code))
                }
            }
            override fun onEndOfSpeech() { voice.listening = false }
            override fun onReadyForSpeech(params: Bundle?) {}
            override fun onBeginningOfSpeech() {}
            override fun onRmsChanged(rmsdB: Float) {}
            override fun onBufferReceived(buffer: ByteArray?) {}
            override fun onEvent(eventType: Int, params: Bundle?) {}
        })
        onDispose { recognizer?.destroy() }
    }

    voice.startImpl = {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
            listen()
        } else {
            permission.launch(Manifest.permission.RECORD_AUDIO)
        }
    }
    voice.stopImpl = {
        recognizer?.stopListening()
        voice.listening = false
    }
    return voice
}

private fun errorText(code: Int) = when (code) {
    SpeechRecognizer.ERROR_AUDIO -> "Audio recording error"
    SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS -> "Microphone permission denied"
    SpeechRecognizer.ERROR_NETWORK, SpeechRecognizer.ERROR_NETWORK_TIMEOUT ->
        "Speech service needs a network connection. For offline dictation, download the language in your phone's speech settings"
    SpeechRecognizer.ERROR_LANGUAGE_NOT_SUPPORTED, SpeechRecognizer.ERROR_LANGUAGE_UNAVAILABLE ->
        "This language isn't available for on-device dictation yet. Download it in your phone's speech settings"
    SpeechRecognizer.ERROR_SPEECH_TIMEOUT -> "Didn't hear anything"
    SpeechRecognizer.ERROR_RECOGNIZER_BUSY -> "Speech recognizer is busy"
    else -> "Speech recognition failed ($code)"
}
