package dev.ceca.player.data

import android.net.Uri
import dev.ceca.player.data.db.CecaDatabaseReader
import dev.ceca.player.data.lyrics.LyricsParser
import dev.ceca.player.data.model.LibrarySnapshot
import dev.ceca.player.data.model.LibrarySource
import dev.ceca.player.data.model.SyncedLyrics
import dev.ceca.player.data.model.Track
import dev.ceca.player.data.storage.LibraryStorage
import dev.ceca.player.data.storage.PreferencesStore
import dev.ceca.player.data.storage.SavedPlaybackState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.concurrent.ConcurrentHashMap

class CecaRepository(
    val storage: LibraryStorage,
    val preferences: PreferencesStore,
) {
    private val dbReader = CecaDatabaseReader(storage)
    private val lyricsCache = ConcurrentHashMap<Long, SyncedLyrics>()
    private val coverBytesCache = ConcurrentHashMap<Long, ByteArray>()

    fun resolveConfiguredOrDefaultSource(): LibrarySource? {
        val saved = preferences.getLibrarySource()
        if (saved != null) {
            // Upgrade SAF source to direct directory automatically if user granted All Files Access
            if (saved is LibrarySource.SafTree) {
                val upgraded = storage.tryResolveTreeUriToDirect(Uri.parse(saved.treeUriString))
                if (upgraded != null && storage.hasCecaDatabase(upgraded)) {
                    preferences.setLibrarySource(upgraded)
                    return upgraded
                }
            }
            if (storage.hasCecaDatabase(saved)) return saved
        }

        val discovered = storage.discoverDefaultDirectSource()
        if (discovered != null) {
            preferences.setLibrarySource(discovered)
            return discovered
        }
        return saved
    }

    fun selectFolderUri(treeUri: Uri): LibrarySource {
        val direct = storage.tryResolveTreeUriToDirect(treeUri)
        val source = direct ?: LibrarySource.SafTree(treeUri.toString())
        preferences.setLibrarySource(source)
        storage.clearCaches()
        lyricsCache.clear()
        coverBytesCache.clear()
        return source
    }

    suspend fun loadLibrary(
        source: LibrarySource,
        previousFingerprint: String? = null,
    ): LibrarySnapshot? = withContext(Dispatchers.IO) {
        val snapshot = storage.snapshotDatabase(source) ?: return@withContext null
        if (previousFingerprint != null && snapshot.fingerprint == previousFingerprint) {
            return@withContext null
        }
        lyricsCache.clear()
        val albums = dbReader.readLibrary(snapshot.file, source)
        val totalTracks = albums.sumOf { it.tracks.size }
        LibrarySnapshot(
            albums = albums,
            totalTracks = totalTracks,
            source = source,
            fingerprint = snapshot.fingerprint,
        )
    }

    suspend fun loadLyrics(source: LibrarySource, track: Track): SyncedLyrics =
        withContext(Dispatchers.IO) {
            lyricsCache[track.id]?.let { return@withContext it }
            val raw = storage.readLyricsText(
                source = source,
                lyricsPath = track.lyricsPath,
                trackFilePath = track.filePath,
                trackTitle = track.title,
            )
            val parsed = if (raw != null) LyricsParser.parse(raw) else SyncedLyrics(emptyList())
            lyricsCache[track.id] = parsed
            parsed
        }

    suspend fun loadCoverBytes(albumId: Long, coverModel: Any?): ByteArray? =
        withContext(Dispatchers.IO) {
            coverBytesCache[albumId]?.let { return@withContext it }
            val bytes = storage.loadCoverArtworkBytes(coverModel)
            if (bytes != null) {
                if (coverBytesCache.size > 32) coverBytesCache.clear()
                coverBytesCache[albumId] = bytes
            }
            bytes
        }

    fun getSavedPlaybackState(): SavedPlaybackState? = preferences.getSavedPlaybackState()

    fun savePlaybackState(albumId: Long, trackId: Long, positionMs: Long) {
        preferences.savePlaybackState(albumId, trackId, positionMs)
    }
}
