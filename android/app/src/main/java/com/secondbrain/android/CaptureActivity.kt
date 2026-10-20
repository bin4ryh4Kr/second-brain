package com.secondbrain.android

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.secondbrain.android.data.Attachment
import com.secondbrain.android.media.Media
import com.secondbrain.android.ui.BrainTheme
import com.secondbrain.android.ui.CaptureDialog

/**
 * Share-sheet target and the home-screen widget / quick-settings tile:
 * shows the capture dialog, prefilled with whatever was shared. A shared
 * web page is reduced to its link, which the server saves as a web clip.
 */
class CaptureActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val shared = clipLink(sharedText(intent))
        val voice = intent?.getBooleanExtra(EXTRA_VOICE, false) == true
        val uris = sharedUris(intent)
        setContent {
            BrainTheme {
                // Shared files are read before the dialog opens so it starts with them attached.
                var attachments by remember { mutableStateOf<List<Attachment>?>(if (uris.isEmpty()) emptyList() else null) }
                LaunchedEffect(Unit) {
                    if (uris.isNotEmpty()) {
                        attachments = uris.mapNotNull { runCatching { Media.attachment(this@CaptureActivity, it) }.getOrNull() }
                        if (attachments!!.size < uris.size) {
                            Toast.makeText(this@CaptureActivity, "Some shared files couldn't be read", Toast.LENGTH_SHORT).show()
                        }
                    }
                }
                attachments?.let { atts ->
                    CaptureDialog(
                        initial = shared,
                        source = "android-share",
                        initialAttachments = atts,
                        autoRecord = voice,
                        onDismiss = { finish() },
                        onSaved = { note ->
                            Toast.makeText(this, "Saved to ${note.path}", Toast.LENGTH_SHORT).show()
                            finish()
                        },
                    )
                }
            }
        }
    }

    /** "Page title\nhttps://…" from a browser becomes just the link, so it's clipped. */
    private fun clipLink(text: String): String {
        val url = Regex("""https?://\S+""").find(text)?.value ?: return text
        return if (text.replace(url, "").trim().length <= 160) url else text
    }

    companion object {
        const val EXTRA_VOICE = "voice"
    }

    private fun sharedText(intent: Intent?): String {
        if (intent?.action != Intent.ACTION_SEND) return ""
        val text = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString().orEmpty().trim()
        val subject = intent.getStringExtra(Intent.EXTRA_SUBJECT).orEmpty().trim()
        // Browsers share a page as subject = title, text = URL.
        return if (subject.isNotEmpty() && !text.startsWith(subject)) "$subject\n$text" else text
    }

    @Suppress("DEPRECATION")
    private fun sharedUris(intent: Intent?): List<Uri> = when (intent?.action) {
        Intent.ACTION_SEND -> listOfNotNull(
            if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
            else intent.getParcelableExtra(Intent.EXTRA_STREAM)
        )
        Intent.ACTION_SEND_MULTIPLE ->
            (if (Build.VERSION.SDK_INT >= 33) intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
            else intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM)).orEmpty().take(8)
        else -> emptyList()
    }
}
