package dev.ceca.player

import android.app.Application
import android.content.Context
import coil3.ImageLoader
import coil3.SingletonImageLoader
import coil3.disk.DiskCache
import coil3.memory.MemoryCache
import coil3.request.allowHardware
import coil3.request.crossfade
import dev.ceca.player.audio.AudioOutputMonitor
import dev.ceca.player.data.CecaRepository
import dev.ceca.player.data.storage.LibraryStorage
import dev.ceca.player.data.storage.PreferencesStore
import dev.ceca.player.ui.theme.AlbumPaletteExtractor
import okio.Path.Companion.toOkioPath

class CecaApplication : Application(), SingletonImageLoader.Factory {
    lateinit var repository: CecaRepository
        private set
    lateinit var audioOutputMonitor: AudioOutputMonitor
        private set
    lateinit var paletteExtractor: AlbumPaletteExtractor
        private set

    override fun onCreate() {
        super.onCreate()
        val storage = LibraryStorage(this)
        val preferences = PreferencesStore(this)
        repository = CecaRepository(storage, preferences)
        audioOutputMonitor = AudioOutputMonitor(this)
        paletteExtractor = AlbumPaletteExtractor(this)
    }

    override fun newImageLoader(context: Context): ImageLoader {
        return ImageLoader.Builder(context)
            .allowHardware(true)
            .crossfade(160)
            .memoryCache {
                MemoryCache.Builder()
                    .maxSizePercent(context, 0.28)
                    .build()
            }
            .diskCache {
                DiskCache.Builder()
                    .directory(context.cacheDir.resolve("coil_covers").toOkioPath())
                    .maxSizeBytes(64L * 1024L * 1024L)
                    .build()
            }
            .build()
    }
}
