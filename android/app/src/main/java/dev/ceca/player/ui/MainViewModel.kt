package dev.ceca.player.ui

import android.app.Application
import android.content.Intent
import android.net.Uri
import androidx.compose.runtime.Immutable
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.ceca.player.CecaApplication
import dev.ceca.player.audio.AudioOutputState
import dev.ceca.player.audio.PlaybackController
import dev.ceca.player.audio.PlaybackUiState
import dev.ceca.player.data.SearchMatcher
import dev.ceca.player.data.model.AlbumSortOrder
import dev.ceca.player.data.model.AlbumWithTracks
import dev.ceca.player.data.model.LibrarySource
import dev.ceca.player.data.model.SearchResults
import dev.ceca.player.data.model.SyncedLyrics
import dev.ceca.player.data.model.Track
import dev.ceca.player.ui.theme.AlbumAccent
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.util.Locale

sealed interface LibraryLoadState {
    data object Loading : LibraryLoadState
    data class NeedsSetup(
        val hasAllFilesAccess: Boolean,
        val message: String? = null,
    ) : LibraryLoadState
    data class Ready(
        val albums: List<AlbumWithTracks>,
        val totalTracks: Int,
        val source: LibrarySource,
    ) : LibraryLoadState
}

@Immutable
data class NavigationUiState(
    val selectedAlbumId: Long? = null,
    val isSearchOpen: Boolean = false,
    val isPlayerExpanded: Boolean = false,
    val isLyricsOpen: Boolean = false,
)

class MainViewModel(application: Application) : AndroidViewModel(application) {

    private val app = application as CecaApplication
    private val repository = app.repository
    private val audioOutputMonitor = app.audioOutputMonitor
    private val paletteExtractor = app.paletteExtractor

    private val playbackController = PlaybackController(
        context = application.applicationContext,
        onPersistState = { albumId, trackId, positionMs ->
            repository.savePlaybackState(albumId, trackId, positionMs)
        },
    )

    private val _rawAlbums = MutableStateFlow<List<AlbumWithTracks>>(emptyList())
    private val _currentSource = MutableStateFlow<LibrarySource?>(null)
    private var lastFingerprint: String? = null
    private var hasRestoredPlayback = false

    private val _libraryState = MutableStateFlow<LibraryLoadState>(LibraryLoadState.Loading)
    val libraryState: StateFlow<LibraryLoadState> = _libraryState.asStateFlow()

    private val _sortOrder = MutableStateFlow(repository.preferences.getSortOrder())
    val sortOrder: StateFlow<AlbumSortOrder> = _sortOrder.asStateFlow()

    private val _isRefreshing = MutableStateFlow(false)
    val isRefreshing: StateFlow<Boolean> = _isRefreshing.asStateFlow()

    private val _searchQuery = MutableStateFlow("")
    val searchQuery: StateFlow<String> = _searchQuery.asStateFlow()

    private val _navigation = MutableStateFlow(NavigationUiState())
    val navigation: StateFlow<NavigationUiState> = _navigation.asStateFlow()

    private val _currentLyrics = MutableStateFlow(SyncedLyrics(emptyList()))
    val currentLyrics: StateFlow<SyncedLyrics> = _currentLyrics.asStateFlow()

    private val _playingAlbumAccent = MutableStateFlow<AlbumAccent?>(null)
    val playingAlbumAccent: StateFlow<AlbumAccent?> = _playingAlbumAccent.asStateFlow()

    private val _selectedAlbumAccent = MutableStateFlow<AlbumAccent?>(null)
    val selectedAlbumAccent: StateFlow<AlbumAccent?> = _selectedAlbumAccent.asStateFlow()

    private val _showAudioOutputSheet = MutableStateFlow(false)
    val showAudioOutputSheet: StateFlow<Boolean> = _showAudioOutputSheet.asStateFlow()

    val playbackState: StateFlow<PlaybackUiState> = playbackController.state
    val playbackPositionMs: StateFlow<Long> = playbackController.positionMs
    val audioOutputState: StateFlow<AudioOutputState> = audioOutputMonitor.state

    val sortedAlbums: StateFlow<List<AlbumWithTracks>> = combine(_rawAlbums, _sortOrder) { albums, order ->
        sortAlbums(albums, order)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), emptyList())

    val searchResults: StateFlow<SearchResults> = combine(_searchQuery, _rawAlbums) { query, albums ->
        SearchMatcher.search(query, albums)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), SearchResults())

    val selectedAlbum: StateFlow<AlbumWithTracks?> = combine(_rawAlbums, _navigation) { albums, nav ->
        nav.selectedAlbumId?.let { id -> albums.firstOrNull { it.album.id == id } }
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        audioOutputMonitor.start()
        playbackController.connect()
        observeActiveTrackSideEffects()
        observeSelectedAlbumPalette()
        refreshLibrary(force = true)
    }

    private fun observeActiveTrackSideEffects() {
        // Reload synced lyrics whenever active track changes
        viewModelScope.launch {
            playbackState
                .map { it.currentTrack }
                .distinctUntilChanged { old, new -> old?.id == new?.id }
                .collect { track ->
                    val source = _currentSource.value
                    if (track == null || source == null) {
                        _currentLyrics.value = SyncedLyrics(emptyList())
                    } else {
                        _currentLyrics.value = repository.loadLyrics(source, track)
                    }
                }
        }

        // Extract subtle accent palette for the currently playing album cover
        viewModelScope.launch {
            playbackState
                .map { it.currentTrack?.let { t -> t.albumId to t.coverModel } }
                .distinctUntilChanged { old, new -> old?.first == new?.first }
                .collect { pair ->
                    _playingAlbumAccent.value = if (pair != null) {
                        paletteExtractor.extract(pair.first, pair.second)
                    } else {
                        null
                    }
                }
        }
    }

    private fun observeSelectedAlbumPalette() {
        viewModelScope.launch {
            selectedAlbum
                .map { it?.let { a -> a.album.id to a.album.coverModel } }
                .distinctUntilChanged { old, new -> old?.first == new?.first }
                .collect { pair ->
                    _selectedAlbumAccent.value = if (pair != null) {
                        paletteExtractor.extract(pair.first, pair.second)
                    } else {
                        null
                    }
                }
        }
    }

    fun refreshLibrary(force: Boolean = false, userInitiated: Boolean = false) {
        viewModelScope.launch {
            if (userInitiated) _isRefreshing.value = true
            try {
                val source = repository.resolveConfiguredOrDefaultSource()
                val hasAllFiles = repository.storage.hasAllFilesAccess()

                if (source == null || !repository.storage.hasCecaDatabase(source)) {
                    _libraryState.value = LibraryLoadState.NeedsSetup(
                        hasAllFilesAccess = hasAllFiles,
                        message = if (source != null) {
                            "Nie znaleziono pliku ceca.db w folderze „${source.displayName}”"
                        } else {
                            null
                        },
                    )
                    return@launch
                }

                val snapshot = repository.loadLibrary(
                    source = source,
                    previousFingerprint = if (force) null else lastFingerprint,
                )

                if (snapshot != null) {
                    lastFingerprint = snapshot.fingerprint
                    _currentSource.value = snapshot.source
                    _rawAlbums.value = snapshot.albums
                    playbackController.updateLibraryIndex(snapshot.albums)
                    _libraryState.value = LibraryLoadState.Ready(
                        albums = snapshot.albums,
                        totalTracks = snapshot.totalTracks,
                        source = snapshot.source,
                    )

                    // Reload lyrics for current track in case Syncthing updated its .yaml file
                    playbackState.value.currentTrack?.let { current ->
                        _currentLyrics.value = repository.loadLyrics(snapshot.source, current)
                    }

                    // Restore last played album quietly on cold launch
                    if (!hasRestoredPlayback) {
                        hasRestoredPlayback = true
                        restoreLastSession(snapshot.albums)
                    }
                } else if (_libraryState.value is LibraryLoadState.Loading) {
                    _libraryState.value = LibraryLoadState.NeedsSetup(hasAllFilesAccess = hasAllFiles)
                }
            } finally {
                _isRefreshing.value = false
            }
        }
    }

    private suspend fun restoreLastSession(albums: List<AlbumWithTracks>) {
        val saved = repository.getSavedPlaybackState() ?: return
        val album = albums.firstOrNull { it.album.id == saved.albumId } ?: return
        val coverBytes = repository.loadCoverBytes(album.album.id, album.album.coverModel)
        playbackController.restorePausedAlbum(
            albumWithTracks = album,
            trackId = saved.trackId,
            positionMs = saved.positionMs,
            artworkBytes = coverBytes,
        )
    }

    fun onFolderSelected(treeUri: Uri) {
        runCatching {
            app.contentResolver.takePersistableUriPermission(
                treeUri,
                Intent.FLAG_GRANT_READ_URI_PERMISSION,
            )
        }
        val source = repository.selectFolderUri(treeUri)
        _currentSource.value = source
        lastFingerprint = null
        refreshLibrary(force = true)
    }

    fun onResumeFromSystem() {
        audioOutputMonitor.refresh()
        refreshLibrary(force = false)
    }

    fun setSortOrder(order: AlbumSortOrder) {
        _sortOrder.value = order
        repository.preferences.setSortOrder(order)
    }

    fun onSearchQueryChanged(query: String) {
        _searchQuery.value = query
    }

    fun openSearch() {
        _navigation.update { it.copy(isSearchOpen = true) }
    }

    fun closeSearch() {
        _searchQuery.value = ""
        _navigation.update { it.copy(isSearchOpen = false) }
    }

    fun openAlbum(albumId: Long) {
        _navigation.update {
            it.copy(
                selectedAlbumId = albumId,
                isSearchOpen = false,
                isPlayerExpanded = false,
                isLyricsOpen = false,
            )
        }
        _searchQuery.value = ""
    }

    fun closeAlbum() {
        _navigation.update { it.copy(selectedAlbumId = null) }
    }

    fun expandPlayer(showLyrics: Boolean = false) {
        if (playbackState.value.currentTrack == null) return
        _navigation.update {
            it.copy(
                isPlayerExpanded = true,
                isLyricsOpen = showLyrics,
            )
        }
    }

    fun collapsePlayer() {
        _navigation.update {
            it.copy(
                isPlayerExpanded = false,
                isLyricsOpen = false,
            )
        }
    }

    fun setLyricsOpen(open: Boolean) {
        _navigation.update { it.copy(isLyricsOpen = open) }
    }

    fun toggleLyrics() {
        _navigation.update { it.copy(isLyricsOpen = !it.isLyricsOpen) }
    }

    fun playAlbum(
        albumWithTracks: AlbumWithTracks,
        startIndex: Int = 0,
        shuffle: Boolean = false,
    ) {
        viewModelScope.launch {
            val artworkBytes = repository.loadCoverBytes(
                albumId = albumWithTracks.album.id,
                coverModel = albumWithTracks.album.coverModel,
            )
            playbackController.playAlbum(
                albumWithTracks = albumWithTracks,
                startIndex = startIndex,
                shuffle = shuffle,
                artworkBytes = artworkBytes,
            )
        }
    }

    fun playTrack(track: Track) {
        val album = _rawAlbums.value.firstOrNull { it.album.id == track.albumId } ?: return
        val index = album.tracks.indexOfFirst { it.id == track.id }.coerceAtLeast(0)
        playAlbum(albumWithTracks = album, startIndex = index, shuffle = false)
    }

    fun togglePlayPause() = playbackController.togglePlayPause()
    fun seekTo(positionMs: Long) = playbackController.seekTo(positionMs)
    fun skipToNext() = playbackController.skipToNext()
    fun skipToPrevious() = playbackController.skipToPrevious()
    fun toggleShuffle() = playbackController.toggleShuffle()
    fun cycleRepeatMode() = playbackController.cycleRepeatMode()

    fun onAudioOutputPillClick() {
        val openedNative = audioOutputMonitor.openSystemOutputSwitcher()
        if (!openedNative) {
            audioOutputMonitor.refresh()
            _showAudioOutputSheet.value = true
        }
    }

    fun dismissAudioOutputSheet() {
        _showAudioOutputSheet.value = false
    }

    fun openBluetoothSettings() {
        audioOutputMonitor.openBluetoothSettings()
    }

    private fun sortAlbums(
        albums: List<AlbumWithTracks>,
        order: AlbumSortOrder,
    ): List<AlbumWithTracks> = when (order) {
        AlbumSortOrder.RECENTLY_ADDED -> albums.sortedByDescending { it.album.id }
        AlbumSortOrder.TITLE -> albums.sortedBy { it.album.title.lowercase(Locale.ROOT) }
        AlbumSortOrder.ARTIST -> albums.sortedWith(
            compareBy<AlbumWithTracks> { it.album.artistName.lowercase(Locale.ROOT) }
                .thenByDescending { it.album.year ?: Int.MIN_VALUE }
                .thenBy { it.album.title.lowercase(Locale.ROOT) },
        )
        AlbumSortOrder.YEAR_DESC -> albums.sortedWith(
            compareByDescending<AlbumWithTracks> { it.album.year ?: Int.MIN_VALUE }
                .thenBy { it.album.title.lowercase(Locale.ROOT) },
        )
    }

    override fun onCleared() {
        super.onCleared()
        audioOutputMonitor.stop()
        playbackController.release()
    }
}
