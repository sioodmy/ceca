package dev.ceca.player.data.storage

import android.content.Context
import dev.ceca.player.data.model.AlbumSortOrder
import dev.ceca.player.data.model.LibrarySource

data class SavedPlaybackState(
    val albumId: Long,
    val trackId: Long,
    val positionMs: Long,
)

class PreferencesStore(context: Context) {
    private val prefs = context.getSharedPreferences("ceca_prefs", Context.MODE_PRIVATE)

    fun getLibrarySource(): LibrarySource? {
        val type = prefs.getString(KEY_SOURCE_TYPE, null) ?: return null
        val value = prefs.getString(KEY_SOURCE_VALUE, null) ?: return null
        return when (type) {
            TYPE_DIRECT -> LibrarySource.DirectDirectory(value)
            TYPE_SAF -> LibrarySource.SafTree(value)
            else -> null
        }
    }

    fun setLibrarySource(source: LibrarySource?) {
        val editor = prefs.edit()
        when (source) {
            null -> editor.remove(KEY_SOURCE_TYPE).remove(KEY_SOURCE_VALUE)
            is LibrarySource.DirectDirectory -> editor
                .putString(KEY_SOURCE_TYPE, TYPE_DIRECT)
                .putString(KEY_SOURCE_VALUE, source.path)
            is LibrarySource.SafTree -> editor
                .putString(KEY_SOURCE_TYPE, TYPE_SAF)
                .putString(KEY_SOURCE_VALUE, source.treeUriString)
        }
        editor.apply()
    }

    fun getSortOrder(): AlbumSortOrder {
        val raw = prefs.getString(KEY_SORT_ORDER, null)
        return AlbumSortOrder.entries.firstOrNull { it.name == raw } ?: AlbumSortOrder.RECENTLY_ADDED
    }

    fun setSortOrder(order: AlbumSortOrder) {
        prefs.edit().putString(KEY_SORT_ORDER, order.name).apply()
    }

    fun getSavedPlaybackState(): SavedPlaybackState? {
        val albumId = prefs.getLong(KEY_LAST_ALBUM_ID, -1L)
        val trackId = prefs.getLong(KEY_LAST_TRACK_ID, -1L)
        if (albumId <= 0L || trackId <= 0L) return null
        val positionMs = prefs.getLong(KEY_LAST_POSITION_MS, 0L).coerceAtLeast(0L)
        return SavedPlaybackState(albumId, trackId, positionMs)
    }

    fun savePlaybackState(albumId: Long, trackId: Long, positionMs: Long) {
        prefs.edit()
            .putLong(KEY_LAST_ALBUM_ID, albumId)
            .putLong(KEY_LAST_TRACK_ID, trackId)
            .putLong(KEY_LAST_POSITION_MS, positionMs.coerceAtLeast(0L))
            .apply()
    }

    private companion object {
        const val KEY_SOURCE_TYPE = "source_type"
        const val KEY_SOURCE_VALUE = "source_value"
        const val TYPE_DIRECT = "direct"
        const val TYPE_SAF = "saf"
        const val KEY_SORT_ORDER = "sort_order"
        const val KEY_LAST_ALBUM_ID = "last_album_id"
        const val KEY_LAST_TRACK_ID = "last_track_id"
        const val KEY_LAST_POSITION_MS = "last_position_ms"
    }
}
