package dev.ceca.player.data.model

import androidx.compose.runtime.Immutable

@Immutable
data class Artist(
    val id: Long,
    val name: String,
)

@Immutable
data class Album(
    val id: Long,
    val artistId: Long,
    val artistName: String,
    val title: String,
    val isSingles: Boolean,
    val coverPath: String?,
    val year: Int?,
    val trackCount: Int,
    val totalDurationSecs: Double,
    val coverModel: Any?,
)

@Immutable
data class Track(
    val id: Long,
    val albumId: Long,
    val artistName: String,
    val albumTitle: String,
    val title: String,
    val trackNumber: Int?,
    val discNumber: Int,
    val durationSecs: Double?,
    val filePath: String,
    val lyricsPath: String?,
    val mediaUriString: String,
    val coverModel: Any?,
) {
    val hasLyrics: Boolean get() = !lyricsPath.isNullOrBlank()
    val durationMs: Long get() = ((durationSecs ?: 0.0) * 1000.0).toLong().coerceAtLeast(0L)
}

@Immutable
data class AlbumWithTracks(
    val album: Album,
    val tracks: List<Track>,
) {
    val hasMultipleDiscs: Boolean
        get() = tracks.asSequence().map { it.discNumber }.distinct().take(2).count() > 1
}

@Immutable
data class LyricsLine(
    val timeMs: Long,
    val text: String,
    val transliteration: String? = null,
) {
    val isInstrumental: Boolean get() = text.isBlank()
}

@Immutable
data class SyncedLyrics(
    val lines: List<LyricsLine>,
) {
    val isEmpty: Boolean get() = lines.isEmpty()

    /**
     * Returns index of the currently active line at [positionMs], or -1 if before the first line.
     */
    fun activeIndexAt(positionMs: Long): Int {
        if (lines.isEmpty()) return -1
        if (positionMs < lines.first().timeMs) return -1

        var low = 0
        var high = lines.lastIndex
        var result = -1
        while (low <= high) {
            val mid = (low + high) ushr 1
            if (lines[mid].timeMs <= positionMs) {
                result = mid
                low = mid + 1
            } else {
                high = mid - 1
            }
        }
        return result
    }
}

enum class AlbumSortOrder(val label: String) {
    RECENTLY_ADDED("Ostatnie"),
    TITLE("Alfabetycznie"),
    ARTIST("Artysta"),
    YEAR_DESC("Rok"),
}

sealed class LibrarySource {
    data class DirectDirectory(val path: String) : LibrarySource()
    data class SafTree(val treeUriString: String) : LibrarySource()

    val displayName: String
        get() = when (this) {
            is DirectDirectory -> path.substringAfterLast('/').ifBlank { path }
            is SafTree -> java.net.URLDecoder.decode(treeUriString, "UTF-8")
                .substringAfterLast(':').substringAfterLast('/')
                .ifBlank { "Wybrany folder" }
        }
}

@Immutable
data class SearchResults(
    val query: String = "",
    val albums: List<AlbumWithTracks> = emptyList(),
    val tracks: List<Track> = emptyList(),
) {
    val isEmpty: Boolean get() = albums.isEmpty() && tracks.isEmpty()
}

@Immutable
data class LibrarySnapshot(
    val albums: List<AlbumWithTracks>,
    val totalTracks: Int,
    val source: LibrarySource,
    val fingerprint: String,
)
