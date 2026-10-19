package com.secondbrain.android

import android.app.Application
import android.content.Context
import com.secondbrain.android.data.BrainApi
import com.secondbrain.android.data.SettingsStore
import com.secondbrain.android.media.Speaker

class BrainApp : Application() {
    val settings by lazy { SettingsStore(this) }
    val api by lazy { BrainApi({ settings.config.value }) }
    val speaker by lazy { Speaker(this) }
}

val Context.brain: BrainApp get() = applicationContext as BrainApp
