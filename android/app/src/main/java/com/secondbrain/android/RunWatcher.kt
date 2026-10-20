package com.secondbrain.android

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.secondbrain.android.data.Run
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * Checks the server every 15 minutes (Android's minimum, batched with other
 * apps to save battery) for agent runs that finished since the last check,
 * and posts a notification for the ones worth a look. Uses the system's
 * JobScheduler, so there's no extra service or library on the phone.
 */
class RunWatcher : JobService() {
    private var job: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        job = CoroutineScope(Dispatchers.IO).launch {
            runCatching { check(applicationContext) }
            jobFinished(params, false)
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        job?.cancel()
        return true // try again next period
    }

    companion object {
        private const val JOB_ID = 4201
        private const val CHANNEL = "agents"

        fun schedule(context: Context, on: Boolean) {
            val js = context.getSystemService(JobScheduler::class.java)
            if (!on) return js.cancel(JOB_ID)
            js.schedule(
                JobInfo.Builder(JOB_ID, ComponentName(context, RunWatcher::class.java))
                    .setPeriodic(15 * 60 * 1000L)
                    .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                    .setPersisted(true)
                    .build()
            )
        }

        suspend fun check(context: Context) {
            val app = context.brain
            if (!app.settings.config.value.isConfigured) return
            val prefs = context.getSharedPreferences("runs", Context.MODE_PRIVATE)
            val seen = prefs.getLong("last_seen", -1)
            val runs = app.api.runs(limit = 30).filter { it.status == "ok" || it.status == "error" }
            val newest = runs.maxOfOrNull { it.id } ?: return
            // The first check only records where we are: no flood of old runs.
            if (seen >= 0) runs.filter { it.id > seen && shouldNotify(it) }.sortedBy { it.id }.forEach { notify(context, it) }
            prefs.edit().putLong("last_seen", maxOf(seen, newest)).apply()
        }

        /**
         * Decides which finished runs are worth interrupting the user for.
         */
        fun shouldNotify(run: Run): Boolean = when {
            run.status == "error" -> true                              // failures: always
            run.agent.endsWith("/Daily Briefing.md") -> true           // the briefing: always
            else -> run.status == "ok" && run.outputs.isNotEmpty()     // others: only with new notes
        }

        private fun notify(context: Context, run: Run) {
            if (Build.VERSION.SDK_INT >= 33 &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
            val nm = context.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CHANNEL, context.getString(R.string.channel_agents), NotificationManager.IMPORTANCE_DEFAULT))
            val name = run.agent.substringAfterLast('/').removeSuffix(".md")
            val title = when {
                run.status == "error" -> "$name failed"
                run.outputs.size == 1 -> "$name: 1 new note"
                else -> "$name: ${run.outputs.size} new notes"
            }
            val open = Intent(context, MainActivity::class.java)
                .putExtra(MainActivity.EXTRA_OPEN, run.outputs.firstOrNull().orEmpty())
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
            val n = NotificationCompat.Builder(context, CHANNEL)
                .setSmallIcon(R.drawable.ic_capture)
                .setContentTitle(title)
                .setContentText(run.message)
                .setStyle(NotificationCompat.BigTextStyle().bigText(run.message))
                .setContentIntent(PendingIntent.getActivity(context, run.id.toInt(), open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
                .setAutoCancel(true)
                .build()
            NotificationManagerCompat.from(context).notify(run.id.toInt(), n)
        }
    }
}
