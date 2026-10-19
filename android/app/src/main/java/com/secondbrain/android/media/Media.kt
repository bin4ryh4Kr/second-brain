package com.secondbrain.android.media

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.media.MediaPlayer
import android.media.MediaRecorder
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.speech.tts.TextToSpeech
import android.util.Base64
import com.secondbrain.android.data.Attachment
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.math.max

/** The server refuses larger files; checking here gives a clearer message. */
const val MAX_ATTACHMENT_BYTES = 25 shl 20

object Media {
    /**
     * Decodes a picked photo, applies its EXIF rotation, scales it so the
     * longer side is at most [maxSide] px and re-encodes it as JPEG. Vision
     * models downscale anyway, and a 12 MP original would be slow to upload.
     */
    suspend fun image(context: Context, uri: Uri, maxSide: Int = 1280): Attachment = withContext(Dispatchers.IO) {
        val src = ImageDecoder.createSource(context.contentResolver, uri)
        val bitmap = ImageDecoder.decodeBitmap(src) { decoder, info, _ ->
            val w = info.size.width
            val h = info.size.height
            val scale = maxSide.toFloat() / max(w, h)
            if (scale < 1f) decoder.setTargetSize((w * scale).toInt().coerceAtLeast(1), (h * scale).toInt().coerceAtLeast(1))
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE // needed to compress
        }
        val out = ByteArrayOutputStream()
        bitmap.compress(Bitmap.CompressFormat.JPEG, 82, out)
        val name = displayName(context, uri)?.substringBeforeLast('.') ?: "photo"
        Attachment("$name.jpg", "image/jpeg", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP))
    }

    /** Reads a recording (or other supported file) as it is. */
    suspend fun file(context: Context, uri: Uri): Attachment = withContext(Dispatchers.IO) {
        val cr = context.contentResolver
        val bytes = cr.openInputStream(uri)?.use { it.readBytes() } ?: error("Couldn't read the file")
        require(bytes.size <= MAX_ATTACHMENT_BYTES) { "That file is over ${MAX_ATTACHMENT_BYTES shr 20} MB" }
        val type = cr.getType(uri) ?: "application/octet-stream"
        Attachment(displayName(context, uri) ?: "recording", type, Base64.encodeToString(bytes, Base64.NO_WRAP))
    }

    /** Photos are shrunk; audio is sent untouched. */
    suspend fun attachment(context: Context, uri: Uri): Attachment {
        val type = context.contentResolver.getType(uri).orEmpty()
        return if (type.startsWith("image/")) image(context, uri) else file(context, uri)
    }

    private fun displayName(context: Context, uri: Uri): String? =
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0) else null
        }

    /** Decodes stored image bytes, subsampled so a big photo can't exhaust memory. */
    fun decode(bytes: ByteArray, maxSide: Int = 1600): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        var sample = 1
        while (max(bounds.outWidth, bounds.outHeight) / sample > maxSide) sample *= 2
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })
    }

    fun decodeBase64(b64: String): Bitmap? = runCatching { decode(Base64.decode(b64, Base64.DEFAULT), 800) }.getOrNull()
}

/** Records a voice memo as AAC in an .m4a file, which the server's ffmpeg reads. */
class MemoRecorder(private val context: Context) {
    private var recorder: MediaRecorder? = null
    private var file: File? = null
    var startedAt = 0L
        private set

    val isRecording get() = recorder != null

    fun start() {
        val f = File.createTempFile("memo-", ".m4a", context.cacheDir)
        @Suppress("DEPRECATION")
        val r = if (Build.VERSION.SDK_INT >= 31) MediaRecorder(context) else MediaRecorder()
        try {
            r.setAudioSource(MediaRecorder.AudioSource.MIC)
            r.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
            r.setAudioEncoder(MediaRecorder.AudioEncoder.AAC)
            r.setAudioChannels(1)
            r.setAudioSamplingRate(44_100)
            r.setAudioEncodingBitRate(64_000)
            r.setOutputFile(f.absolutePath)
            r.prepare()
            r.start()
        } catch (e: Exception) {
            r.release()
            f.delete()
            throw e
        }
        recorder = r
        file = f
        startedAt = System.currentTimeMillis()
    }

    /** Stops and returns the memo, or null if it was too short to keep. */
    fun stop(): Attachment? {
        val r = recorder ?: return null
        val f = file
        recorder = null
        file = null
        val ok = runCatching { r.stop() }.isSuccess // throws if stopped right after starting
        r.release()
        if (f == null) return null
        try {
            if (!ok || f.length() < 1000) return null
            val stamp = SimpleDateFormat("yyyy-MM-dd HHmm", Locale.US).format(Date())
            return Attachment("Voice memo $stamp.m4a", "audio/mp4", Base64.encodeToString(f.readBytes(), Base64.NO_WRAP))
        } finally {
            f.delete()
        }
    }

    fun cancel() { stop() }
}

/** Reads answers aloud with the phone's text-to-speech engine (on-device on most phones). */
class Speaker(context: Context) {
    private var ready = false
    private val tts = TextToSpeech(context.applicationContext) { status -> ready = status == TextToSpeech.SUCCESS }

    fun speak(markdown: String) {
        if (!ready) return
        tts.speak(plain(markdown), TextToSpeech.QUEUE_FLUSH, null, "answer")
    }

    fun stop() { if (ready) tts.stop() }

    companion object {
        /** Strips Markdown so the voice doesn't read out symbols. */
        fun plain(md: String): String = md
            .replace(Regex("""\[\[([^\]|]+)(\|([^\]]+))?]]""")) { it.groupValues[3].ifEmpty { it.groupValues[1] } }
            .replace(Regex("""\[([^\]]+)]\([^)]+\)"""), "$1")
            .replace(Regex("""[#*_`>]+"""), "")
            .trim()
    }
}

/** Plays a recording fetched from the vault. */
class Player(private val context: Context) {
    private var player: MediaPlayer? = null
    val isPlaying get() = player?.isPlaying == true

    fun play(bytes: ByteArray, ext: String, onDone: () -> Unit) {
        stop()
        val f = File(context.cacheDir, "play.$ext").apply { writeBytes(bytes) }
        player = MediaPlayer().apply {
            setDataSource(f.absolutePath)
            setOnCompletionListener { onDone(); stop() }
            prepare()
            start()
        }
    }

    fun stop() {
        player?.runCatching { stop(); release() }
        player = null
    }
}
