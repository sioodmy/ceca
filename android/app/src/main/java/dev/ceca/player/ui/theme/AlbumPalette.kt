package dev.ceca.player.ui.theme

import android.content.Context
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.luminance
import androidx.palette.graphics.Palette
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.InputStream
import java.util.concurrent.ConcurrentHashMap

/**
 * Extracted album-art accent pair used to give Album Detail and Now Playing
 * a restrained, breathable tonal atmosphere without sacrificing minimalism or legibility.
 */
@Immutable
data class AlbumAccent(
    val seed: Color,
    val secondary: Color,
) {
    fun surfaceTint(baseSurface: Color, isDark: Boolean): Color {
        val factor = if (isDark) 0.16f else 0.08f
        return lerp(baseSurface, seed, factor)
    }

    fun containerTint(baseContainer: Color, isDark: Boolean): Color {
        val factor = if (isDark) 0.24f else 0.14f
        return lerp(baseContainer, seed, factor)
    }

    fun accentForText(fallback: Color, isDark: Boolean): Color {
        val target = if (isDark) {
            if (seed.luminance() < 0.35f) lerp(seed, Color.White, 0.52f) else lerp(seed, Color.White, 0.25f)
        } else {
            if (seed.luminance() > 0.35f) lerp(seed, Color.Black, 0.45f) else seed
        }
        return target.takeIf { it.alpha > 0f } ?: fallback
    }
}

class AlbumPaletteExtractor(private val context: Context) {

    private val cache = ConcurrentHashMap<Long, AlbumAccent?>()

    suspend fun extract(albumId: Long, coverModel: Any?): AlbumAccent? {
        if (coverModel == null) return null
        if (cache.containsKey(albumId)) return cache[albumId]

        val extracted = withContext(Dispatchers.IO) {
            runCatching {
                val openStream: () -> InputStream? = when (coverModel) {
                    is File -> { { if (coverModel.isFile) coverModel.inputStream() else null } }
                    is Uri -> { { context.contentResolver.openInputStream(coverModel) } }
                    else -> return@runCatching null
                }

                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                openStream()?.use { BitmapFactory.decodeStream(it, null, bounds) }
                if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return@runCatching null

                var sampleSize = 1
                while (bounds.outWidth / sampleSize > 160 || bounds.outHeight / sampleSize > 160) {
                    sampleSize *= 2
                }
                val opts = BitmapFactory.Options().apply { inSampleSize = sampleSize }
                val bmp = openStream()?.use { BitmapFactory.decodeStream(it, null, opts) }
                    ?: return@runCatching null

                try {
                    val palette = Palette.from(bmp).maximumColorCount(12).generate()
                    val primarySwatch = palette.vibrantSwatch
                        ?: palette.mutedSwatch
                        ?: palette.lightVibrantSwatch
                        ?: palette.darkVibrantSwatch
                        ?: palette.dominantSwatch
                    val secondarySwatch = palette.mutedSwatch
                        ?: palette.darkMutedSwatch
                        ?: palette.dominantSwatch
                        ?: primarySwatch

                    if (primarySwatch != null) {
                        AlbumAccent(
                            seed = Color(primarySwatch.rgb),
                            secondary = Color((secondarySwatch ?: primarySwatch).rgb),
                        )
                    } else {
                        null
                    }
                } finally {
                    bmp.recycle()
                }
            }.getOrNull()
        }

        cache[albumId] = extracted
        return extracted
    }
}
