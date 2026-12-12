package com.musicdl.app

import android.content.Context
import android.os.Handler
import android.os.Looper
import java.util.concurrent.Executors

/** One Go runtime per app process. Loading Go and polling /healthz must not block the UI. */
internal object Backend {
    private val worker = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private external fun startNative(files: String, cache: String, libs: String): String

    private external fun checkToolsNative(): Int

    fun checkTools(complete: (Int) -> Unit) {
        worker.execute {
            val result = checkToolsNative()
            main.post { complete(result) }
        }
    }

    fun start(context: Context, ready: (Result<String>) -> Unit) {
        val app = context.applicationContext
        worker.execute {
            val result = runCatching {
                System.loadLibrary("musicdl")
                startNative(app.filesDir.absolutePath, app.cacheDir.absolutePath, app.applicationInfo.nativeLibraryDir)
            }
            main.post { ready(result) }
        }
    }
}

