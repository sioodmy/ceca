package dev.ceca.player.data.db

import android.database.sqlite.SQLiteDatabase
import dev.ceca.player.data.model.Album
import dev.ceca.player.data.model.AlbumWithTracks
import dev.ceca.player.data.model.LibrarySource
import dev.ceca.player.data.model.Track
import dev.ceca.player.data.storage.LibraryStorage
import java.io.File

/**
 * Reads Ceca's SQLite database (`artists`, `albums`, `tracks`) directly.
 * Completely independent of Android MediaStore.
 */
class CecaDatabaseReader(
    private val storage: LibraryStorage,
) {
    private data class RawAlbum(
        val id: Long,
        val artistId: Long,
        val artistName: String,
        val title: String,
        val isSingles: Boolean,
        val coverPath: String?,
        val year: Int?,
    )

    fun readLibrary(dbFile: File, source: LibrarySource): List<AlbumWithTracks> {
        val db = SQLiteDatabase.openDatabase(
            dbFile.absolutePath,
            null,
            SQLiteDatabase.OPEN_READONLY or SQLiteDatabase.NO_LOCALIZED_COLLATORS,
        )

        return db.use { sqlite ->
            val rawAlbums = LinkedHashMap<Long, RawAlbum>()
            sqlite.rawQuery(
                """
                SELECT al.id, al.artist_id, a.name, al.title, al.is_singles, al.cover_path, al.year
                FROM albums al
                JOIN artists a ON al.artist_id = a.id
                ORDER BY al.id DESC
                """.trimIndent(),
                null,
            ).use { cursor ->
                while (cursor.moveToNext()) {
                    val album = RawAlbum(
                        id = cursor.getLong(0),
                        artistId = cursor.getLong(1),
                        artistName = cursor.getString(2) ?: "Unknown Artist",
                        title = cursor.getString(3) ?: "Unknown Album",
                        isSingles = cursor.getInt(4) != 0,
                        coverPath = if (cursor.isNull(5)) null else cursor.getString(5),
                        year = if (cursor.isNull(6)) null else cursor.getInt(6),
                    )
                    rawAlbums[album.id] = album
                }
            }

            val tracksByAlbum = HashMap<Long, MutableList<Track>>(rawAlbums.size)
            val coverCache = HashMap<Long, Any?>(rawAlbums.size)

            sqlite.rawQuery(
                """
                SELECT t.id, t.album_id, t.title, t.track_number, t.disc_number,
                       t.duration_secs, t.file_path, t.lyrics_path
                FROM tracks t
                ORDER BY t.album_id, COALESCE(t.disc_number, 1), COALESCE(t.track_number, 0), t.id
                """.trimIndent(),
                null,
            ).use { cursor ->
                while (cursor.moveToNext()) {
                    val trackId = cursor.getLong(0)
                    val albumId = cursor.getLong(1)
                    val rawAlbum = rawAlbums[albumId] ?: continue
                    val title = cursor.getString(2) ?: "Unknown Track"
                    val trackNumber = if (cursor.isNull(3)) null else cursor.getInt(3)
                    val discNumber = if (cursor.isNull(4)) 1 else cursor.getInt(4).coerceAtLeast(1)
                    val durationSecs = if (cursor.isNull(5)) null else cursor.getDouble(5)
                    val filePath = cursor.getString(6) ?: continue
                    val lyricsPath = if (cursor.isNull(7)) null else cursor.getString(7)

                    val mediaUri = storage.resolveTrackUri(source, filePath) ?: continue
                    val coverModel = coverCache.getOrPut(albumId) {
                        storage.resolveCoverModel(
                            source = source,
                            coverPath = rawAlbum.coverPath,
                            fallbackTrackPath = filePath,
                        )
                    }

                    val track = Track(
                        id = trackId,
                        albumId = albumId,
                        artistName = rawAlbum.artistName,
                        albumTitle = rawAlbum.title,
                        title = title,
                        trackNumber = trackNumber,
                        discNumber = discNumber,
                        durationSecs = durationSecs,
                        filePath = filePath,
                        lyricsPath = lyricsPath,
                        mediaUriString = mediaUri.toString(),
                        coverModel = coverModel,
                    )
                    tracksByAlbum.getOrPut(albumId) { mutableListOf() }.add(track)
                }
            }

            rawAlbums.values.mapNotNull { raw ->
                val tracks = tracksByAlbum[raw.id].orEmpty()
                if (tracks.isEmpty()) return@mapNotNull null
                val totalDuration = tracks.sumOf { it.durationSecs ?: 0.0 }
                val coverModel = coverCache[raw.id] ?: storage.resolveCoverModel(
                    source = source,
                    coverPath = raw.coverPath,
                    fallbackTrackPath = tracks.firstOrNull()?.filePath,
                )
                AlbumWithTracks(
                    album = Album(
                        id = raw.id,
                        artistId = raw.artistId,
                        artistName = raw.artistName,
                        title = raw.title,
                        isSingles = raw.isSingles,
                        coverPath = raw.coverPath,
                        year = raw.year,
                        trackCount = tracks.size,
                        totalDurationSecs = totalDuration,
                        coverModel = coverModel,
                    ),
                    tracks = tracks,
                )
            }
        }
    }
}
