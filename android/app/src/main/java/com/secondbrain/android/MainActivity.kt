package com.secondbrain.android

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import com.secondbrain.android.ui.BrainNavHost
import com.secondbrain.android.ui.BrainTheme

class MainActivity : ComponentActivity() {
    companion object {
        /** A note path to open, from a notification. */
        const val EXTRA_OPEN = "open"
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Light system-bar icons: the app is always dark.
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(android.graphics.Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(android.graphics.Color.TRANSPARENT),
        )
        brain.live // load the cached theme before the first frame
        takePairing(intent)
        val open = intent?.getStringExtra(EXTRA_OPEN).orEmpty()
        setContent { BrainTheme { BrainNavHost(openOnStart = open) } }
    }

    override fun onNewIntent(intent: android.content.Intent) {
        super.onNewIntent(intent)
        takePairing(intent)
    }

    /** A pairing QR code opened from the camera app: prefill Settings (nothing is saved yet). */
    private fun takePairing(intent: android.content.Intent?) {
        val data = intent?.data?.toString() ?: return
        com.secondbrain.android.data.parsePairing(data)?.let { brain.pendingPairing.value = it }
    }

    // Live updates only while the app is visible.
    override fun onStart() {
        super.onStart()
        if (brain.settings.config.value.isConfigured) brain.live.start()
    }

    override fun onStop() {
        super.onStop()
        brain.live.stop()
    }
}
