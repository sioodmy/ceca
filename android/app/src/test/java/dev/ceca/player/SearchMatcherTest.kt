package dev.ceca.player

import dev.ceca.player.data.SearchMatcher
import dev.ceca.player.data.model.Album
import dev.ceca.player.data.model.AlbumWithTracks
import dev.ceca.player.data.model.Track
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class SearchMatcherTest {

    private fun sampleLibrary(): List<AlbumWithTracks> {
        val album1 = Album(
            id = 1,
            artistId = 1,
            artistName = "Fagata",
            title = "DEKADENTKA",
            isSingles = false,
            coverPath = null,
            year = 2026,
            trackCount = 2,
            totalDurationSecs = 300.0,
            coverModel = null,
        )
        val album2 = Album(
            id = 2,
            artistId = 2,
            artistName = "Głos ludu",
            title = "Radio Ludowe",
            isSingles = false,
            coverPath = null,
            year = 1917,
            trackCount = 1,
            totalDurationSecs = 180.0,
            coverModel = null,
        )
        val album3 = Album(
            id = 3,
            artistId = 3,
            artistName = "Кино",
            title = "Звезда по имени Солнце",
            isSingles = false,
            coverPath = null,
            year = 1989,
            trackCount = 1,
            totalDurationSecs = 225.0,
            coverModel = null,
        )

        return listOf(
            AlbumWithTracks(
                album = album1,
                tracks = listOf(
                    Track(1, 1, "Fagata", "DEKADENTKA", "Życie jest za krótkie", 1, 1, 156.0, "a.opus", "a.yaml", "file:///a.opus", null),
                    Track(2, 1, "Fagata", "DEKADENTKA", "Wyglądam Dobrze", 2, 1, 144.0, "b.opus", null, "file:///b.opus", null),
                ),
            ),
            AlbumWithTracks(
                album = album2,
                tracks = listOf(
                    Track(3, 2, "Głos ludu", "Radio Ludowe", "Pieśń pracy", 1, 1, 180.0, "c.opus", null, "file:///c.opus", null),
                ),
            ),
            AlbumWithTracks(
                album = album3,
                tracks = listOf(
                    Track(4, 3, "Кино", "Звезда по имени Солнце", "Пачка сигарет", 1, 1, 225.0, "d.opus", null, "file:///d.opus", null),
                ),
            ),
        )
    }

    @Test
    fun matchesPolishDiacriticsInsensitively() {
        val lib = sampleLibrary()

        val trackHit = SearchMatcher.search("zycie krotkie", lib)
        assertEquals(1, trackHit.tracks.size)
        assertEquals("Życie jest za krótkie", trackHit.tracks.first().title)

        val artistHit = SearchMatcher.search("glos ludu", lib)
        assertEquals(1, artistHit.albums.size)
        assertEquals("Radio Ludowe", artistHit.albums.first().album.title)
    }

    @Test
    fun matchesCyrillicQueries() {
        val lib = sampleLibrary()
        val hit = SearchMatcher.search("солнце", lib)
        assertEquals(1, hit.albums.size)
        assertEquals("Кино", hit.albums.first().album.artistName)
        assertTrue(hit.tracks.isNotEmpty())
    }
}
