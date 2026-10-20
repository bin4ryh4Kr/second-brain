package com.secondbrain.android

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.Context
import android.content.Intent
import android.os.Build
import android.service.quicksettings.TileService
import android.widget.RemoteViews

/** Intents that open the capture dialog, plain or recording a voice memo. */
object QuickCapture {
    fun intent(context: Context, voice: Boolean): Intent =
        Intent(context, CaptureActivity::class.java)
            .setAction(if (voice) "com.secondbrain.CAPTURE_VOICE" else "com.secondbrain.CAPTURE")
            .putExtra(CaptureActivity.EXTRA_VOICE, voice)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)

    fun pending(context: Context, voice: Boolean): PendingIntent = PendingIntent.getActivity(
        context, if (voice) 2 else 1, intent(context, voice), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )
}

/** Home-screen widget with "Note" and "Voice memo" buttons. */
class CaptureWidget : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, ids: IntArray) {
        val views = RemoteViews(context.packageName, R.layout.widget_capture).apply {
            setOnClickPendingIntent(R.id.widget_note, QuickCapture.pending(context, voice = false))
            setOnClickPendingIntent(R.id.widget_voice, QuickCapture.pending(context, voice = true))
        }
        ids.forEach { manager.updateAppWidget(it, views) }
    }
}

/** Quick-settings tile: capture from anywhere by pulling down the shade. */
class CaptureTileService : TileService() {
    override fun onClick() {
        super.onClick()
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(QuickCapture.pending(this, voice = false))
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(QuickCapture.intent(this, voice = false))
        }
    }
}
