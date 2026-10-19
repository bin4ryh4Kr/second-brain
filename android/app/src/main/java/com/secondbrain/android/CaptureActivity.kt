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

/** Share-sheet target: shows the capture dialog prefilled with the shared text, photos or recordings. */
class CaptureActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val shared = sharedText(intent)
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
