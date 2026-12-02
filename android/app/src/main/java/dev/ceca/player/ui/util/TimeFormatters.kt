package dev.ceca.player.ui.util

import java.util.Locale
import kotlin.math.roundToLong

object TimeFormatters {

    fun formatTrackTimeMs(ms: Long): String {
        val totalSeconds = (ms.coerceAtLeast(0L) / 1000L)
        val hours = totalSeconds / 3600L
        val minutes = (totalSeconds % 3600L) / 60L
        val seconds = totalSeconds % 60L
        return if (hours > 0L) {
            String.format(Locale.US, "%d:%02d:%02d", hours, minutes, seconds)
        } else {
            String.format(Locale.US, "%d:%02d", minutes, seconds)
        }
    }

    fun formatTrackTimeSecs(secs: Double?): String {
        if (secs == null || secs <= 0.0) return "–:––"
        return formatTrackTimeMs((secs * 1000.0).roundToLong())
    }

    fun formatAlbumDuration(totalSecs: Double): String {
        val totalMins = (totalSecs / 60.0).roundToLong().coerceAtLeast(1L)
        val hours = totalMins / 60L
        val mins = totalMins % 60L
        return if (hours > 0L) {
            "${hours} godz. ${mins} min"
        } else {
            "$mins min"
        }
    }

    fun formatTrackCountPl(count: Int): String {
        val mod10 = count % 10
        val mod100 = count % 100
        return when {
            count == 1 -> "1 utwór"
            mod10 in 2..4 && mod100 !in 12..14 -> "$count utwory"
            else -> "$count utworów"
        }
    }

    fun formatAlbumCountPl(count: Int): String {
        val mod10 = count % 10
        val mod100 = count % 100
        return when {
            count == 1 -> "1 album"
            mod10 in 2..4 && mod100 !in 12..14 -> "$count albumy"
            else -> "$count albumów"
        }
    }
}
