package dev.ceca.player.ui.screens

import androidx.activity.BackEventCompat
import androidx.activity.compose.PredictiveBackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SharedTransitionLayout
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.ceca.player.ui.LibraryLoadState
import dev.ceca.player.ui.MainViewModel
import dev.ceca.player.ui.components.AudioOutputSheet
import kotlinx.coroutines.CancellationException

private sealed interface MainSurface {
    data object AlbumList : MainSurface
    data object Search : MainSurface
    data class AlbumDetail(val albumId: Long) : MainSurface
}

/**
 * Root Compose coordinator tying together:
 * - Shared-element morphing across Albums <-> Search, Albums <-> Album Detail, MiniPlayer <-> NowPlaying
 * - Native Android 14–16 [PredictiveBackHandler] gestures across every layered surface
 * - Live Bluetooth Audio Output monitoring + fallback output sheet
 */
@Composable
fun CecaApp(
    viewModel: MainViewModel,
    onRequestAllFilesAccess: () -> Unit,
    onPickLibraryFolder: () -> Unit,
) {
    val libraryState by viewModel.libraryState.collectAsStateWithLifecycle()
    val albums by viewModel.sortedAlbums.collectAsStateWithLifecycle()
    val sortOrder by viewModel.sortOrder.collectAsStateWithLifecycle()
    val isRefreshing by viewModel.isRefreshing.collectAsStateWithLifecycle()
    val searchQuery by viewModel.searchQuery.collectAsStateWithLifecycle()
    val searchResults by viewModel.searchResults.collectAsStateWithLifecycle()
    val navigation by viewModel.navigation.collectAsStateWithLifecycle()
    val selectedAlbum by viewModel.selectedAlbum.collectAsStateWithLifecycle()
    val selectedAlbumAccent by viewModel.selectedAlbumAccent.collectAsStateWithLifecycle()
    val playback by viewModel.playbackState.collectAsStateWithLifecycle()
    val playingAlbumAccent by viewModel.playingAlbumAccent.collectAsStateWithLifecycle()
    val currentLyrics by viewModel.currentLyrics.collectAsStateWithLifecycle()
    val audioOutput by viewModel.audioOutputState.collectAsStateWithLifecycle()
    val showAudioOutputSheet by viewModel.showAudioOutputSheet.collectAsStateWithLifecycle()

    // Preserved outside AnimatedContent so returning to Albums keeps exact scroll offset
    val albumListState = rememberLazyListState()

    // Live predictive-back gesture states
    var playerBackProgress by remember { mutableFloatStateOf(0f) }
    var detailBackProgress by remember { mutableFloatStateOf(0f) }
    var detailBackEdge by remember { mutableIntStateOf(BackEventCompat.EDGE_LEFT) }
    var searchBackProgress by remember { mutableFloatStateOf(0f) }

    // 1. Predictive Back on Album Detail -> Album List
    PredictiveBackHandler(
        enabled = navigation.selectedAlbumId != null && !navigation.isPlayerExpanded && !navigation.isSearchOpen,
    ) { progressFlow ->
        try {
            progressFlow.collect { event ->
                detailBackProgress = event.progress
                detailBackEdge = event.swipeEdge
            }
            detailBackProgress = 0f
            viewModel.closeAlbum()
        } catch (_: CancellationException) {
            detailBackProgress = 0f
        }
    }

    // 2. Predictive Back on Search Overlay -> Album List
    PredictiveBackHandler(
        enabled = navigation.isSearchOpen && !navigation.isPlayerExpanded,
    ) { progressFlow ->
        try {
            progressFlow.collect { event ->
                searchBackProgress = event.progress
            }
            searchBackProgress = 0f
            viewModel.closeSearch()
        } catch (_: CancellationException) {
            searchBackProgress = 0f
        }
    }

    // 3. Predictive Back on Now Playing (Cover OR Lyrics -> returns directly to main screen)
    PredictiveBackHandler(enabled = navigation.isPlayerExpanded) { progressFlow ->
        try {
            progressFlow.collect { event ->
                playerBackProgress = event.progress
            }
            playerBackProgress = 0f
            viewModel.collapsePlayer()
        } catch (_: CancellationException) {
            playerBackProgress = 0f
        }
    }

    when (val lib = libraryState) {
        is LibraryLoadState.Loading -> {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(MaterialTheme.colorScheme.background),
                contentAlignment = Alignment.Center,
            ) {
                LoadingIndicator()
            }
        }

        is LibraryLoadState.NeedsSetup -> {
            SetupScreen(
                hasAllFilesAccess = lib.hasAllFilesAccess,
                message = lib.message,
                onRequestAllFilesAccess = onRequestAllFilesAccess,
                onPickFolder = onPickLibraryFolder,
                onRetryAutoDetect = { viewModel.refreshLibrary(force = true) },
            )
        }

        is LibraryLoadState.Ready -> {
            val activeSurface: MainSurface = when {
                navigation.isSearchOpen -> MainSurface.Search
                navigation.selectedAlbumId != null && selectedAlbum != null ->
                    MainSurface.AlbumDetail(navigation.selectedAlbumId!!)
                else -> MainSurface.AlbumList
            }

            val surfaceFadeIn = MaterialTheme.motionScheme.defaultEffectsSpec<Float>()
            val surfaceScaleIn = MaterialTheme.motionScheme.defaultSpatialSpec<Float>()
            val surfaceFadeOut = MaterialTheme.motionScheme.fastEffectsSpec<Float>()

            SharedTransitionLayout(
                modifier = Modifier
                    .fillMaxSize()
                    .background(MaterialTheme.colorScheme.background),
            ) {
                Box(modifier = Modifier.fillMaxSize()) {
                    // Main Browse / Search / Album Detail Layer
                    AnimatedContent(
                        targetState = activeSurface,
                        transitionSpec = {
                            (fadeIn(surfaceFadeIn) +
                                scaleIn(
                                    initialScale = 0.96f,
                                    animationSpec = surfaceScaleIn,
                                )) togetherWith
                                (fadeOut(surfaceFadeOut) +
                                    scaleOut(targetScale = 0.96f))
                        },
                        label = "mainSurfaceTransition",
                    ) { surface ->
                        when (surface) {
                            MainSurface.AlbumList -> {
                                AlbumListScreen(
                                    albums = albums,
                                    sortOrder = sortOrder,
                                    isRefreshing = isRefreshing,
                                    playingAlbumId = playback.currentAlbumId,
                                    isPlaying = playback.isPlaying,
                                    hasMiniPlayer = playback.hasActiveTrack,
                                    listState = albumListState,
                                    animatedVisibilityScope = this,
                                    onAlbumClick = viewModel::openAlbum,
                                    onPlayAlbumClick = { entry -> viewModel.playAlbum(entry) },
                                    onSearchClick = viewModel::openSearch,
                                    onSortSelected = viewModel::setSortOrder,
                                    onRefresh = { viewModel.refreshLibrary(force = true, userInitiated = true) },
                                    onChangeFolder = onPickLibraryFolder,
                                )
                            }

                            MainSurface.Search -> {
                                SearchOverlay(
                                    query = searchQuery,
                                    results = searchResults,
                                    playingTrackId = playback.currentTrack?.id,
                                    isPlaying = playback.isPlaying,
                                    hasMiniPlayer = playback.hasActiveTrack,
                                    animatedVisibilityScope = this,
                                    onQueryChange = viewModel::onSearchQueryChanged,
                                    onClose = viewModel::closeSearch,
                                    onAlbumClick = viewModel::openAlbum,
                                    onTrackClick = { track ->
                                        viewModel.playTrack(track)
                                        viewModel.closeSearch()
                                    },
                                    modifier = Modifier.graphicsLayer {
                                        val p = searchBackProgress
                                        scaleX = 1f - 0.08f * p
                                        scaleY = 1f - 0.08f * p
                                        alpha = 1f - 0.25f * p
                                        shape = RoundedCornerShape((p * 28f).dp)
                                        clip = p > 0.005f
                                    },
                                )
                            }

                            is MainSurface.AlbumDetail -> {
                                val detailEntry = selectedAlbum
                                    ?: albums.firstOrNull { it.album.id == surface.albumId }
                                if (detailEntry != null) {
                                    AlbumDetailScreen(
                                        albumWithTracks = detailEntry,
                                        albumAccent = selectedAlbumAccent,
                                        playingTrackId = playback.currentTrack?.id,
                                        isPlaying = playback.isPlaying,
                                        hasMiniPlayer = playback.hasActiveTrack,
                                        animatedVisibilityScope = this,
                                        onBack = viewModel::closeAlbum,
                                        onPlayAll = { viewModel.playAlbum(detailEntry, startIndex = 0, shuffle = false) },
                                        onShuffleAll = { viewModel.playAlbum(detailEntry, shuffle = true) },
                                        onTrackClick = { idx ->
                                            viewModel.playAlbum(detailEntry, startIndex = idx, shuffle = false)
                                        },
                                        modifier = Modifier.graphicsLayer {
                                            val p = detailBackProgress
                                            scaleX = 1f - 0.11f * p
                                            scaleY = 1f - 0.11f * p
                                            val dir = if (detailBackEdge == BackEventCompat.EDGE_LEFT) 1f else -1f
                                            translationX = dir * p * 36.dp.toPx()
                                            shape = RoundedCornerShape((p * 30f).dp)
                                            clip = p > 0.005f
                                        },
                                    )
                                }
                            }
                        }
                    }

                    // Morphing Player Layer: Floating Mini Player <-> Full-Screen Now Playing
                    if (playback.hasActiveTrack) {
                        AnimatedContent(
                            targetState = navigation.isPlayerExpanded,
                            transitionSpec = {
                                fadeIn(surfaceFadeOut) togetherWith
                                    fadeOut(surfaceFadeOut)
                            },
                            label = "playerMorphTransition",
                            modifier = Modifier.fillMaxSize(),
                        ) { expanded ->
                            if (expanded) {
                                NowPlayingScreen(
                                    playback = playback,
                                    positionFlow = viewModel.playbackPositionMs,
                                    lyrics = currentLyrics,
                                    albumAccent = playingAlbumAccent,
                                    activeOutput = audioOutput.activeDevice,
                                    isLyricsOpen = navigation.isLyricsOpen,
                                    predictiveBackProgress = playerBackProgress,
                                    animatedVisibilityScope = this,
                                    onCollapse = viewModel::collapsePlayer,
                                    onAlbumHeaderClick = { albumId -> viewModel.openAlbum(albumId) },
                                    onToggleLyrics = viewModel::toggleLyrics,
                                    onTogglePlayPause = viewModel::togglePlayPause,
                                    onSeekTo = viewModel::seekTo,
                                    onSkipNext = viewModel::skipToNext,
                                    onSkipPrevious = viewModel::skipToPrevious,
                                    onToggleShuffle = viewModel::toggleShuffle,
                                    onCycleRepeat = viewModel::cycleRepeatMode,
                                    onAudioOutputClick = viewModel::onAudioOutputPillClick,
                                )
                            } else {
                                Box(
                                    modifier = Modifier.fillMaxSize(),
                                    contentAlignment = Alignment.BottomCenter,
                                ) {
                                    MiniPlayerBar(
                                        playback = playback,
                                        positionFlow = viewModel.playbackPositionMs,
                                        albumAccent = playingAlbumAccent,
                                        activeOutput = audioOutput.activeDevice,
                                        animatedVisibilityScope = this@AnimatedContent,
                                        onExpand = { viewModel.expandPlayer(showLyrics = false) },
                                        onTogglePlayPause = viewModel::togglePlayPause,
                                        onSkipNext = viewModel::skipToNext,
                                        onSkipPrevious = viewModel::skipToPrevious,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (showAudioOutputSheet) {
        AudioOutputSheet(
            outputState = audioOutput,
            onDismiss = viewModel::dismissAudioOutputSheet,
            onOpenBluetoothSettings = viewModel::openBluetoothSettings,
        )
    }
}
