package dev.ceca.player.data

import dev.ceca.player.data.model.AlbumWithTracks
import dev.ceca.player.data.model.SearchResults
import dev.ceca.player.data.model.Track
import java.text.Normalizer
import java.util.Locale

/**
 * Fast, diacritic-insensitive matcher for albums & tracks (handles Polish ł/ą/ć/ę/ń/ó/ś/ź/ż,
 * Latin accents, and Cyrillic cleanly).
 */
object SearchMatcher {

    private val combiningMarksRegex = Regex("\\p{InCombiningDiacriticalMarks}+")

    fun normalize(text: String): String {
        val folded = text
            .lowercase(Locale.ROOT)
            .replace('ł', 'l')
            .replace('ё', 'е')
        val decomposed = Normalizer.normalize(folded, Normalizer.Form.NFD)
        return combiningMarksRegex.replace(decomposed, "").trim()
    }

    fun search(query: String, albums: List<AlbumWithTracks>): SearchResults {
        val cleanQuery = query.trim()
        if (cleanQuery.isEmpty()) return SearchResults(query = "")

        val tokens = normalize(cleanQuery).split(Regex("\\s+")).filter { it.isNotEmpty() }
        if (tokens.isEmpty()) return SearchResults(query = cleanQuery)

        val matchedAlbums = albums
            .mapNotNull { entry ->
                val titleNorm = normalize(entry.album.title)
                val artistNorm = normalize(entry.album.artistName)
                val yearStr = entry.album.year?.toString().orEmpty()
                val haystack = "$titleNorm $artistNorm $yearStr"
                if (tokens.all { haystack.contains(it) }) {
                    val score = when {
                        titleNorm.startsWith(tokens.first()) -> 3
                        artistNorm.startsWith(tokens.first()) -> 2
                        titleNorm.contains(tokens.first()) -> 1
                        else -> 0
                    }
                    score to entry
                } else {
                    null
                }
            }
            .sortedWith(compareByDescending<Pair<Int, AlbumWithTracks>> { it.first }
                .thenBy { it.second.album.title.lowercase(Locale.ROOT) })
            .map { it.second }

        val matchedTracks = albums
            .asSequence()
            .flatMap { it.tracks.asSequence() }
            .mapNotNull { track ->
                val titleNorm = normalize(track.title)
                val artistNorm = normalize(track.artistName)
                val albumNorm = normalize(track.albumTitle)
                val haystack = "$titleNorm $artistNorm $albumNorm"
                if (tokens.all { haystack.contains(it) }) {
                    val score = when {
                        titleNorm.startsWith(tokens.first()) -> 4
                        titleNorm.contains(tokens.first()) -> 3
                        artistNorm.startsWith(tokens.first()) -> 2
                        else -> 1
                    }
                    score to track
                } else {
                    null
                }
            }
            .sortedWith(compareByDescending<Pair<Int, Track>> { it.first }
                .thenBy { it.second.title.lowercase(Locale.ROOT) })
            .take(60)
            .map { it.second }
            .toList()

        return SearchResults(
            query = cleanQuery,
            albums = matchedAlbums,
            tracks = matchedTracks,
        )
    }
}
