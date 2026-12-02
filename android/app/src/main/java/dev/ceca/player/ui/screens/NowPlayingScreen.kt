package dev.ceca.player.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.SharedTransitionScope
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Lyrics
import androidx.compose.material.icons.rounded.Repeat
import androidx.compose.material.icons.rounded.RepeatOne
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material.icons.rounded.SkipPrevious
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.ceca.player.audio.AudioOutputDevice
import dev.ceca.player.audio.PlaybackUiState
import dev.ceca.player.audio.RepeatMode
import dev.ceca.player.data.model.SyncedLyrics
import dev.ceca.player.ui.components.AlbumArtwork
import dev.ceca.player.ui.components.AudioOutputPill
import dev.ceca.player.ui.components.MorphingPlayButton
import dev.ceca.player.ui.components.SyncedLyricsView
import dev.ceca.player.ui.components.WavySeekBar
import dev.ceca.player.ui.theme.AlbumAccent
import dev.ceca.player.ui.util.TimeFormatters
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlin.math.roundToLong

/**
 * Full-screen Google Android 16 Material 3 Expressive Now Playing experience.
 *
 * - Connected asymmetric transport cluster (Prev squircle + Hero Morphing Play/Pause + Next squircle)
 * - Zero root recompositions during playback: seekbar, timestamps, and live lyric teaser
 *   collect [positionFlow] inside their own tiny leaf composables.
 */
@Composable
fun SharedTransitionScope.NowPlayingScreen(
    playback: PlaybackUiState,
    positionFlow: StateFlow<Long>,
    lyrics: SyncedLyrics,
    albumAccent: AlbumAccent?,
    activeOutput: AudioOutputDevice,
    isLyricsOpen: Boolean,
    predictiveBackProgress: Float,
    animatedVisibilityScope: AnimatedVisibilityScope,
    onCollapse: () -> Unit,
    onAlbumHeaderClick: (Long) -> Unit,
    onToggleLyrics: () -> Unit,
    onTogglePlayPause: () -> Unit,
    onSeekTo: (Long) -> Unit,
    onSkipNext: () -> Unit,
    onSkipPrevious: () -> Unit,
    onToggleShuffle: () -> Unit,
    onCycleRepeat: () -> Unit,
    onAudioOutputClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val track = playback.currentTrack ?: return
    val isDark = isSystemInDarkTheme()
    val haptics = LocalHapticFeedback.current
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current

    val dragOffsetY = remember { Animatable(0f) }
    val dismissThresholdPx = with(density) { 140.dp.toPx() }
    val dragProgress = (dragOffsetY.value / (dismissThresholdPx * 2.2f)).coerceIn(0f, 1f)
    val combinedDismissProgress = maxOf(predictiveBackProgress, dragProgress)

    val baseBg = MaterialTheme.colorScheme.surface
    val topAmbient by animateColorAsState(
        targetValue = albumAccent?.surfaceTint(baseBg, isDark) ?: MaterialTheme.colorScheme.surfaceContainerLow,
        animationSpec = MaterialTheme.motionScheme.slowEffectsSpec(),
        label = "nowPlayingTopTint",
    )
    val bottomAmbient by animateColorAsState(
        targetValue = albumAccent?.containerTint(baseBg, isDark)?.copy(alpha = 0.55f) ?: baseBg,
        animationSpec = MaterialTheme.motionScheme.slowEffectsSpec(),
        label = "nowPlayingBottomTint",
    )
    val accentColor by animateColorAsState(
        targetValue = albumAccent?.accentForText(MaterialTheme.colorScheme.primary, isDark)
            ?: MaterialTheme.colorScheme.primary,
        animationSpec = MaterialTheme.motionScheme.defaultEffectsSpec(),
        label = "nowPlayingAccent",
    )

    val cornerRadius = (combinedDismissProgress * 32f).dp
    val surfaceScale = 1f - (combinedDismissProgress * 0.10f)

    val artworkScale by animateFloatAsState(
        targetValue = if (playback.isPlaying) 1f else 0.93f,
        animationSpec = MaterialTheme.motionScheme.defaultSpatialSpec(),
        label = "artworkPlayingScale",
    )

    val boundsSpring = MaterialTheme.motionScheme.defaultSpatialSpec<Rect>()
    val contentFadeInSpec = MaterialTheme.motionScheme.defaultEffectsSpec<Float>()
    val contentScaleInSpec = MaterialTheme.motionScheme.defaultSpatialSpec<Float>()
    val contentFadeOutSpec = MaterialTheme.motionScheme.fastEffectsSpec<Float>()

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(Color.Black.copy(alpha = 0.36f * (1f - combinedDismissProgress))),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = surfaceScale
                    scaleY = surfaceScale
                    translationY = dragOffsetY.value * 0.65f
                    shape = RoundedCornerShape(cornerRadius)
                    clip = combinedDismissProgress > 0.005f
                }
                .sharedBounds(
                    sharedContentState = rememberSharedContentState(key = "player_container"),
                    animatedVisibilityScope = animatedVisibilityScope,
                    boundsTransform = { _, _ -> boundsSpring },
                    clipInOverlayDuringTransition = OverlayClip(RoundedCornerShape(cornerRadius)),
                ),
            color = baseBg,
        ) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(
                        Brush.verticalGradient(
                            0.0f to topAmbient,
                            0.55f to baseBg,
                            1.0f to bottomAmbient,
                        ),
                    ),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .statusBarsPadding()
                        .navigationBarsPadding()
                        .padding(horizontal = 24.dp),
                ) {
                    // Top Handle + Floating Pill Header
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .pointerInput(Unit) {
                                detectVerticalDragGestures(
                                    onVerticalDrag = { _, dragAmount ->
                                        scope.launch {
                                            val updated = (dragOffsetY.value + dragAmount).coerceAtLeast(0f)
                                            dragOffsetY.snapTo(updated)
                                        }
                                    },
                                    onDragEnd = {
                                        if (dragOffsetY.value >= dismissThresholdPx) {
                                            onCollapse()
                                        } else {
                                            scope.launch { dragOffsetY.animateTo(0f) }
                                        }
                                    },
                                    onDragCancel = {
                                        scope.launch { dragOffsetY.animateTo(0f) }
                                    },
                                )
                            },
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Spacer(Modifier.height(6.dp))
                        Box(
                            modifier = Modifier
                                .width(36.dp)
                                .height(4.dp)
                                .clip(CircleShape)
                                .background(MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.28f)),
                        )
                        Spacer(Modifier.height(10.dp))

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Surface(
                                onClick = onCollapse,
                                shape = CircleShape,
                                color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.65f),
                                contentColor = MaterialTheme.colorScheme.onSurface,
                                modifier = Modifier.size(42.dp),
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    Icon(
                                        imageVector = Icons.Rounded.KeyboardArrowDown,
                                        contentDescription = "Zwiń odtwarzacz",
                                        modifier = Modifier.size(26.dp),
                                    )
                                }
                            }

                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .padding(horizontal = 10.dp)
                                    .clip(CircleShape)
                                    .clickable { onAlbumHeaderClick(track.albumId) }
                                    .padding(horizontal = 10.dp, vertical = 4.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Text(
                                    text = "Z ALBUMU",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.72f),
                                )
                                Text(
                                    text = track.albumTitle,
                                    style = MaterialTheme.typography.labelLarge,
                                    color = MaterialTheme.colorScheme.onSurface,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }

                            if (isLyricsOpen) {
                                AlbumArtwork(
                                    coverModel = track.coverModel,
                                    contentDescription = track.albumTitle,
                                    shape = RoundedCornerShape(12.dp),
                                    placeholderIconSize = 18.dp,
                                    decodeSizePx = 140,
                                    modifier = Modifier
                                        .size(42.dp)
                                        .clickable(onClick = onToggleLyrics),
                                )
                            } else {
                                Spacer(Modifier.size(42.dp))
                            }
                        }
                    }

                    // Center Stage: Hero Cover <-> Synced Lyrics
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth(),
                        contentAlignment = Alignment.Center,
                    ) {
                        AnimatedContent(
                            targetState = isLyricsOpen,
                            transitionSpec = {
                                (fadeIn(contentFadeInSpec) +
                                    scaleIn(initialScale = 0.94f, animationSpec = contentScaleInSpec)) togetherWith
                                    (fadeOut(contentFadeOutSpec) +
                                        scaleOut(targetScale = 0.94f))
                            },
                            label = "coverVsLyrics",
                            modifier = Modifier.fillMaxSize(),
                        ) { showLyrics ->
                            if (showLyrics) {
                                SyncedLyricsView(
                                    lyrics = lyrics,
                                    positionFlow = positionFlow,
                                    isPlaying = playback.isPlaying,
                                    onSeekTo = onSeekTo,
                                    activeAccent = MaterialTheme.colorScheme.onSurface,
                                    modifier = Modifier.fillMaxSize(),
                                )
                            } else {
                                Column(
                                    modifier = Modifier
                                        .fillMaxSize()
                                        .pointerInput(Unit) {
                                            detectVerticalDragGestures(
                                                onVerticalDrag = { _, dragAmount ->
                                                    scope.launch {
                                                        val updated = (dragOffsetY.value + dragAmount).coerceAtLeast(0f)
                                                        dragOffsetY.snapTo(updated)
                                                    }
                                                },
                                                onDragEnd = {
                                                    if (dragOffsetY.value >= dismissThresholdPx) {
                                                        onCollapse()
                                                    } else {
                                                        scope.launch { dragOffsetY.animateTo(0f) }
                                                    }
                                                },
                                                onDragCancel = {
                                                    scope.launch { dragOffsetY.animateTo(0f) }
                                                },
                                            )
                                        },
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.Center,
                                ) {
                                    AlbumArtwork(
                                        coverModel = track.coverModel,
                                        contentDescription = track.albumTitle,
                                        shape = RoundedCornerShape(30.dp),
                                        placeholderIconSize = 84.dp,
                                        decodeSizePx = 900,
                                        modifier = Modifier
                                            .widthIn(max = 336.dp)
                                            .fillMaxWidth(0.92f)
                                            .aspectRatio(1f)
                                            .graphicsLayer {
                                                scaleX = artworkScale
                                                scaleY = artworkScale
                                            }
                                            .sharedElement(
                                                sharedContentState = rememberSharedContentState(key = "player_artwork"),
                                                animatedVisibilityScope = animatedVisibilityScope,
                                                boundsTransform = { _, _ -> boundsSpring },
                                            ),
                                    )

                                    if (!lyrics.isEmpty) {
                                        Spacer(Modifier.height(18.dp))
                                        LiveLyricTeaser(
                                            lyrics = lyrics,
                                            positionFlow = positionFlow,
                                            accentColor = accentColor,
                                            onClick = onToggleLyrics,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    // Track Title & Artist
                    Column(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = track.title,
                            style = MaterialTheme.typography.headlineSmall,
                            color = MaterialTheme.colorScheme.onSurface,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        Spacer(Modifier.height(2.dp))
                        Text(
                            text = track.artistName,
                            style = MaterialTheme.typography.bodyLarge,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }

                    Spacer(Modifier.height(12.dp))

                    // Isolated Seek Section (ONLY this small section ticks during playback!)
                    NowPlayingSeekSection(
                        trackId = track.id,
                        positionFlow = positionFlow,
                        durationMs = playback.durationMs,
                        isPlaying = playback.isPlaying,
                        accentColor = accentColor,
                        onSeekTo = onSeekTo,
                    )

                    Spacer(Modifier.height(16.dp))

                    // Google Android 16 M3 Expressive Connected Transport Row
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        ToggleControlButton(
                            selected = playback.shuffleEnabled,
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onToggleShuffle()
                            },
                            contentDescription = "Odtwarzanie losowe",
                            icon = Icons.Rounded.Shuffle,
                        )

                        Row(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            // Previous expressive pill-squircle
                            Surface(
                                onClick = {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    onSkipPrevious()
                                },
                                shape = RoundedCornerShape(
                                    topStart = 28.dp,
                                    bottomStart = 28.dp,
                                    topEnd = 14.dp,
                                    bottomEnd = 14.dp,
                                ),
                                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                                contentColor = MaterialTheme.colorScheme.onSurface,
                                modifier = Modifier.size(width = 58.dp, height = 56.dp),
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    Icon(
                                        imageVector = Icons.Rounded.SkipPrevious,
                                        contentDescription = "Poprzedni",
                                        modifier = Modifier.size(30.dp),
                                    )
                                }
                            }

                            MorphingPlayButton(
                                isPlaying = playback.isPlaying,
                                onClick = onTogglePlayPause,
                                size = 76.dp,
                                iconSize = 36.dp,
                                modifier = Modifier.sharedElement(
                                    sharedContentState = rememberSharedContentState(key = "player_play_pause"),
                                    animatedVisibilityScope = animatedVisibilityScope,
                                    boundsTransform = { _, _ -> boundsSpring },
                                ),
                            )

                            // Next expressive pill-squircle
                            Surface(
                                onClick = {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    onSkipNext()
                                },
                                shape = RoundedCornerShape(
                                    topStart = 14.dp,
                                    bottomStart = 14.dp,
                                    topEnd = 28.dp,
                                    bottomEnd = 28.dp,
                                ),
                                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                                contentColor = MaterialTheme.colorScheme.onSurface,
                                modifier = Modifier.size(width = 58.dp, height = 56.dp),
                            ) {
                                Box(contentAlignment = Alignment.Center) {
                                    Icon(
                                        imageVector = Icons.Rounded.SkipNext,
                                        contentDescription = "Następny",
                                        modifier = Modifier.size(30.dp),
                                    )
                                }
                            }
                        }

                        ToggleControlButton(
                            selected = playback.repeatMode != RepeatMode.OFF,
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onCycleRepeat()
                            },
                            contentDescription = "Powtarzanie",
                            icon = if (playback.repeatMode == RepeatMode.ONE) {
                                Icons.Rounded.RepeatOne
                            } else {
                                Icons.Rounded.Repeat
                            },
                        )
                    }

                    Spacer(Modifier.height(20.dp))

                    // Bottom Bar: Live Spotify-style Bluetooth Output Pill + Synced Lyrics Toggle
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 16.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        AudioOutputPill(
                            device = activeOutput,
                            isPlaying = playback.isPlaying,
                            onClick = onAudioOutputClick,
                            modifier = Modifier.weight(1f, fill = false),
                        )

                        Spacer(Modifier.width(12.dp))

                        LyricsTogglePill(
                            hasLyrics = !lyrics.isEmpty,
                            isSelected = isLyricsOpen,
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onToggleLyrics()
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun NowPlayingSeekSection(
    trackId: Long,
    positionFlow: StateFlow<Long>,
    durationMs: Long,
    isPlaying: Boolean,
    accentColor: Color,
    onSeekTo: (Long) -> Unit,
) {
    val positionMs by positionFlow.collectAsStateWithLifecycle()
    var previewFraction by remember(trackId) { mutableFloatStateOf(0f) }
    var isScrubbing by remember(trackId) { mutableStateOf(false) }

    val progress = if (durationMs > 0L) {
        (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
    } else {
        0f
    }

    WavySeekBar(
        progress = if (isScrubbing) previewFraction else progress,
        isPlaying = isPlaying,
        activeColor = accentColor,
        onSeekPreview = { fraction ->
            isScrubbing = true
            previewFraction = fraction
        },
        onSeekCommit = { fraction ->
            isScrubbing = false
            val targetMs = (fraction * durationMs).roundToLong()
            onSeekTo(targetMs)
        },
    )

    val shownPosMs = if (isScrubbing) {
        (previewFraction * durationMs).roundToLong()
    } else {
        positionMs
    }

    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = TimeFormatters.formatTrackTimeMs(shownPosMs),
            style = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum"),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(
            text = TimeFormatters.formatTrackTimeMs(durationMs),
            style = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum"),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun LiveLyricTeaser(
    lyrics: SyncedLyrics,
    positionFlow: StateFlow<Long>,
    accentColor: Color,
    onClick: () -> Unit,
) {
    val activeLineFlow = remember(lyrics, positionFlow) {
        positionFlow
            .map { pos ->
                val idx = lyrics.activeIndexAt(pos)
                lyrics.lines.getOrNull(idx)?.takeIf { !it.isInstrumental }
            }
            .distinctUntilChanged()
    }
    val activeLine by activeLineFlow.collectAsStateWithLifecycle(initialValue = null)

    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(20.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.55f),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
            contentAlignment = Alignment.Center,
        ) {
            AnimatedContent(
                targetState = activeLine,
                transitionSpec = {
                    (fadeIn() + slideInVertically { it / 2 }) togetherWith
                        (fadeOut() + slideOutVertically { -it / 2 })
                },
                label = "liveLyricTeaser",
            ) { line ->
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Text(
                        text = line?.text ?: "Dotknij, aby otworzyć tekst",
                        style = MaterialTheme.typography.bodyMedium.copy(
                            fontWeight = if (line != null) FontWeight.Medium else FontWeight.Normal,
                        ),
                        color = if (line != null) {
                            accentColor
                        } else {
                            MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.68f)
                        },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        textAlign = TextAlign.Center,
                    )
                    val translit = line?.transliteration
                    if (!translit.isNullOrBlank()) {
                        Text(
                            text = translit,
                            style = MaterialTheme.typography.bodySmall,
                            color = accentColor.copy(alpha = 0.72f),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ToggleControlButton(
    selected: Boolean,
    onClick: () -> Unit,
    contentDescription: String,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
) {
    val bg by animateColorAsState(
        targetValue = if (selected) {
            MaterialTheme.colorScheme.secondaryContainer
        } else {
            Color.Transparent
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "toggleBg",
    )
    val fg by animateColorAsState(
        targetValue = if (selected) {
            MaterialTheme.colorScheme.onSecondaryContainer
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.72f)
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "toggleFg",
    )

    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = bg,
        contentColor = fg,
        modifier = Modifier.size(44.dp),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                imageVector = icon,
                contentDescription = contentDescription,
                modifier = Modifier.size(22.dp),
            )
        }
    }
}

@Composable
private fun LyricsTogglePill(
    hasLyrics: Boolean,
    isSelected: Boolean,
    onClick: () -> Unit,
) {
    val containerColor by animateColorAsState(
        targetValue = when {
            isSelected -> MaterialTheme.colorScheme.primary
            hasLyrics -> MaterialTheme.colorScheme.surfaceContainerHigh
            else -> MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.48f)
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "lyricsToggleBg",
    )

    val contentColor by animateColorAsState(
        targetValue = when {
            isSelected -> MaterialTheme.colorScheme.onPrimary
            hasLyrics -> MaterialTheme.colorScheme.onSurface
            else -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f)
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "lyricsToggleFg",
    )

    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = containerColor,
        contentColor = contentColor,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.Lyrics,
                contentDescription = "Tekst utworu",
                modifier = Modifier.size(18.dp),
            )
            Text(
                text = "Tekst",
                style = MaterialTheme.typography.labelLarge,
            )
        }
    }
}
