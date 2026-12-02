package dev.ceca.player.audio

import android.content.ComponentName
import android.content.Context
import android.net.Uri
import android.os.Bundle
import androidx.compose.runtime.Immutable
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.Player
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import dev.ceca.player.data.model.AlbumWithTracks
import dev.ceca.player.data.model.Track
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.guava.await
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

enum class RepeatMode {
    OFF,
    ALL,
    ONE,
}

/**
 * Coarse playback metadata/state — intentionally excludes fast-changing [positionMs] so
 * root Compose trees never recompose during normal audio playback.
 */
@Immutable
data class PlaybackUiState(
    val currentTrack: Track? = null,
    val currentAlbumId: Long? = null,
    val queue: List<Track> = emptyList(),
    val currentIndex: Int = -1,
    val isPlaying: Boolean = false,
    val isBuffering: Boolean = false,
    val durationMs: Long = 0L,
    val shuffleEnabled: Boolean = false,
    val repeatMode: RepeatMode = RepeatMode.OFF,
) {
    val hasActiveTrack: Boolean get() = currentTrack != null
}

/**
 * Reactive controller wrapping Media3 [MediaController].
 * Splits [positionMs] into its own [StateFlow] so only tiny progress/lyric leaf composables
 * update while playing, keeping the rest of the UI at a locked 120fps.
 */
class PlaybackController(
    private val context: Context,
    private val onPersistState: (albumId: Long, trackId: Long, positionMs: Long) -> Unit,
) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private val _state = MutableStateFlow(PlaybackUiState())
    val state: StateFlow<PlaybackUiState> = _state.asStateFlow()

    private val _positionMs = MutableStateFlow(0L)
    val positionMs: StateFlow<Long> = _positionMs.asStateFlow()

    private var controller: MediaController? = null
    private var connectJob: Job? = null
    private var positionTickerJob: Job? = null

    private var knownTracksById: Map<Long, Track> = emptyMap()
    private var pendingAction: ((MediaController) -> Unit)? = null
    private var lastPersistedAtMs: Long = 0L

    private val playerListener = object : Player.Listener {
        override fun onIsPlayingChanged(isPlaying: Boolean) {
            syncFromPlayer()
            updatePositionTicker()
            if (!isPlaying) persistCurrentPosition(force = true)
        }

        override fun onPlaybackStateChanged(playbackState: Int) {
            syncFromPlayer()
            updatePositionTicker()
        }

        override fun onMediaItemTransition(mediaItem: MediaItem?, reason: Int) {
            syncFromPlayer()
            persistCurrentPosition(force = true)
        }

        override fun onShuffleModeEnabledChanged(shuffleModeEnabled: Boolean) {
            syncFromPlayer()
        }

        override fun onRepeatModeChanged(repeatMode: Int) {
            syncFromPlayer()
        }

        override fun onPositionDiscontinuity(
            oldPosition: Player.PositionInfo,
            newPosition: Player.PositionInfo,
            reason: Int,
        ) {
            syncFromPlayer()
        }
    }

    fun connect() {
        if (controller != null || connectJob?.isActive == true) return
        connectJob = scope.launch {
            val token = SessionToken(context, ComponentName(context, CecaPlaybackService::class.java))
            val mediaController = runCatching {
                MediaController.Builder(context, token).buildAsync().await()
            }.getOrNull() ?: return@launch

            controller = mediaController
            mediaController.addListener(playerListener)

            val pending = pendingAction
            pendingAction = null
            if (pending != null) {
                pending(mediaController)
            }

            syncFromPlayer()
            updatePositionTicker()
        }
    }

    fun updateLibraryIndex(albums: List<AlbumWithTracks>) {
        knownTracksById = albums
            .asSequence()
            .flatMap { it.tracks.asSequence() }
            .associateBy { it.id }
        syncFromPlayer()
    }

    fun playAlbum(
        albumWithTracks: AlbumWithTracks,
        startIndex: Int = 0,
        shuffle: Boolean = false,
        artworkBytes: ByteArray? = null,
    ) {
        val tracks = albumWithTracks.tracks
        if (tracks.isEmpty()) return

        val safeStart = if (shuffle) {
            tracks.indices.random()
        } else {
            startIndex.coerceIn(0, tracks.lastIndex)
        }

        val mediaItems = tracks.map { track -> buildMediaItem(track, artworkBytes) }
        val targetTrack = tracks[safeStart]

        _positionMs.value = 0L
        _state.update {
            it.copy(
                currentTrack = targetTrack,
                currentAlbumId = albumWithTracks.album.id,
                queue = tracks,
                currentIndex = safeStart,
                isPlaying = true,
                durationMs = targetTrack.durationMs,
                shuffleEnabled = shuffle,
            )
        }

        withController { player ->
            player.shuffleModeEnabled = shuffle
            player.setMediaItems(mediaItems, safeStart, 0L)
            player.prepare()
            player.play()
        }
    }

    fun restorePausedAlbum(
        albumWithTracks: AlbumWithTracks,
        trackId: Long,
        positionMs: Long,
        artworkBytes: ByteArray? = null,
    ) {
        val activePlayer = controller
        if (activePlayer != null && activePlayer.mediaItemCount > 0) return

        val tracks = albumWithTracks.tracks
        val index = tracks.indexOfFirst { it.id == trackId }.takeIf { it >= 0 } ?: return
        val mediaItems = tracks.map { track -> buildMediaItem(track, artworkBytes) }
        val track = tracks[index]

        val clampedPos = positionMs.coerceIn(0L, track.durationMs.coerceAtLeast(positionMs))
        _positionMs.value = clampedPos
        _state.update {
            it.copy(
                currentTrack = track,
                currentAlbumId = albumWithTracks.album.id,
                queue = tracks,
                currentIndex = index,
                isPlaying = false,
                durationMs = track.durationMs,
            )
        }

        withController { player ->
            if (player.mediaItemCount == 0) {
                player.setMediaItems(mediaItems, index, clampedPos)
                player.prepare()
                player.pause()
            }
        }
    }

    fun togglePlayPause() {
        withController { player ->
            if (player.isPlaying) {
                player.pause()
            } else {
                if (player.playbackState == Player.STATE_ENDED) {
                    player.seekTo(0, 0L)
                }
                player.play()
            }
        }
    }

    fun seekTo(positionMs: Long) {
        val clamped = positionMs.coerceAtLeast(0L)
        _positionMs.value = clamped
        withController { player ->
            player.seekTo(clamped)
        }
    }

    fun skipToNext() {
        withController { player ->
            if (player.hasNextMediaItem()) {
                player.seekToNextMediaItem()
                if (!player.isPlaying) player.play()
            } else if (player.mediaItemCount > 0) {
                player.seekTo(0, 0L)
                player.play()
            }
        }
    }

    fun skipToPrevious() {
        withController { player ->
            if (player.currentPosition > 3_000L) {
                player.seekTo(0L)
            } else if (player.hasPreviousMediaItem()) {
                player.seekToPreviousMediaItem()
                if (!player.isPlaying) player.play()
            } else {
                player.seekTo(0L)
            }
        }
    }

    fun toggleShuffle() {
        withController { player ->
            player.shuffleModeEnabled = !player.shuffleModeEnabled
        }
    }

    fun cycleRepeatMode() {
        withController { player ->
            player.repeatMode = when (player.repeatMode) {
                Player.REPEAT_MODE_OFF -> Player.REPEAT_MODE_ALL
                Player.REPEAT_MODE_ALL -> Player.REPEAT_MODE_ONE
                else -> Player.REPEAT_MODE_OFF
            }
        }
    }

    fun release() {
        persistCurrentPosition(force = true)
        positionTickerJob?.cancel()
        connectJob?.cancel()
        controller?.removeListener(playerListener)
        controller?.release()
        controller = null
        scope.cancel()
    }

    private fun withController(action: (MediaController) -> Unit) {
        val current = controller
        if (current != null) {
            action(current)
        } else {
            pendingAction = action
            connect()
        }
    }

    private fun buildMediaItem(track: Track, artworkBytes: ByteArray?): MediaItem {
        val extras = Bundle().apply {
            putLong(EXTRA_ALBUM_ID, track.albumId)
            putLong(EXTRA_TRACK_ID, track.id)
        }
        val metadataBuilder = MediaMetadata.Builder()
            .setTitle(track.title)
            .setArtist(track.artistName)
            .setAlbumArtist(track.artistName)
            .setAlbumTitle(track.albumTitle)
            .setDiscNumber(track.discNumber)
            .setExtras(extras)

        track.trackNumber?.let { metadataBuilder.setTrackNumber(it) }
        if (artworkBytes != null) {
            metadataBuilder.setArtworkData(artworkBytes, MediaMetadata.PICTURE_TYPE_FRONT_COVER)
        }

        return MediaItem.Builder()
            .setMediaId(track.id.toString())
            .setUri(Uri.parse(track.mediaUriString))
            .setMediaMetadata(metadataBuilder.build())
            .build()
    }

    private fun syncFromPlayer() {
        val player = controller ?: return
        if (player.mediaItemCount == 0) return

        val queue = (0 until player.mediaItemCount).mapNotNull { idx ->
            val id = player.getMediaItemAt(idx).mediaId.toLongOrNull()
            id?.let { knownTracksById[it] }
        }

        val currentId = player.currentMediaItem?.mediaId?.toLongOrNull()
        val currentTrack = currentId?.let { knownTracksById[it] }
            ?: queue.getOrNull(player.currentMediaItemIndex)
            ?: _state.value.currentTrack

        val playerDuration = player.duration.takeIf { it > 0L } ?: currentTrack?.durationMs ?: 0L
        _positionMs.value = player.currentPosition.coerceAtLeast(0L)

        val mappedRepeat = when (player.repeatMode) {
            Player.REPEAT_MODE_ALL -> RepeatMode.ALL
            Player.REPEAT_MODE_ONE -> RepeatMode.ONE
            else -> RepeatMode.OFF
        }

        _state.update {
            it.copy(
                currentTrack = currentTrack,
                currentAlbumId = currentTrack?.albumId ?: it.currentAlbumId,
                queue = if (queue.isNotEmpty()) queue else it.queue,
                currentIndex = player.currentMediaItemIndex,
                isPlaying = player.isPlaying,
                isBuffering = player.playbackState == Player.STATE_BUFFERING,
                durationMs = playerDuration,
                shuffleEnabled = player.shuffleModeEnabled,
                repeatMode = mappedRepeat,
            )
        }
    }

    private fun updatePositionTicker() {
        positionTickerJob?.cancel()
        val player = controller ?: return
        if (!player.isPlaying) return

        positionTickerJob = scope.launch {
            while (isActive) {
                val p = controller ?: break
                val pos = p.currentPosition.coerceAtLeast(0L)
                _positionMs.value = pos

                val dur = p.duration.takeIf { it > 0L }
                if (dur != null && dur != _state.value.durationMs) {
                    _state.update { it.copy(durationMs = dur) }
                }

                persistCurrentPosition(force = false)
                delay(100L)
            }
        }
    }

    private fun persistCurrentPosition(force: Boolean = true) {
        val now = System.currentTimeMillis()
        if (!force && now - lastPersistedAtMs < 5_000L) return
        val track = _state.value.currentTrack ?: return
        lastPersistedAtMs = now
        onPersistState(track.albumId, track.id, _positionMs.value)
    }

    private companion object {
        const val EXTRA_ALBUM_ID = "ceca_album_id"
        const val EXTRA_TRACK_ID = "ceca_track_id"
    }
}
