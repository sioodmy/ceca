package dev.ceca.player.ui.screens

import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.SharedTransitionScope
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.ceca.player.audio.AudioOutputDevice
import dev.ceca.player.audio.PlaybackUiState
import dev.ceca.player.ui.components.AlbumArtwork
import dev.ceca.player.ui.components.MiniBluetoothBadge
import dev.ceca.player.ui.components.MorphingPlayButton
import dev.ceca.player.ui.theme.AlbumAccent
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/**
 * Floating docked Google Android 16 Material 3 Expressive Mini Player pill.
 *
 * - Soft bottom fade scrim dissolves scrolling cards cleanly beneath the dock.
 * - Progress bar is isolated in its own tiny draw-only leaf composable so the rest of
 *   the app has ZERO recompositions during playback.
 */
@Composable
fun SharedTransitionScope.MiniPlayerBar(
    playback: PlaybackUiState,
    positionFlow: StateFlow<Long>,
    albumAccent: AlbumAccent?,
    activeOutput: AudioOutputDevice,
    animatedVisibilityScope: AnimatedVisibilityScope,
    onExpand: () -> Unit,
    onTogglePlayPause: () -> Unit,
    onSkipNext: () -> Unit,
    onSkipPrevious: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val track = playback.currentTrack ?: return
    val isDark = isSystemInDarkTheme()
    val haptics = LocalHapticFeedback.current
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    val swipeOffsetX = remember { Animatable(0f) }
    val skipThresholdPx = with(density) { 64.dp.toPx() }
    val expandThresholdPx = with(density) { 42.dp.toPx() }

    val baseContainer = MaterialTheme.colorScheme.surfaceContainerHighest
    val containerColor by animateColorAsState(
        targetValue = albumAccent?.containerTint(baseContainer, isDark) ?: baseContainer,
        animationSpec = MaterialTheme.motionScheme.defaultEffectsSpec(),
        label = "miniPlayerBg",
    )
    val accentColor by animateColorAsState(
        targetValue = albumAccent?.accentForText(MaterialTheme.colorScheme.primary, isDark)
            ?: MaterialTheme.colorScheme.primary,
        animationSpec = MaterialTheme.motionScheme.defaultEffectsSpec(),
        label = "miniPlayerAccent",
    )

    val pillShape = RoundedCornerShape(28.dp)
    val boundsSpring = MaterialTheme.motionScheme.defaultSpatialSpec<Rect>()
    val surfaceColor = MaterialTheme.colorScheme.surface

    Box(
        modifier = modifier
            .fillMaxWidth()
            .background(
                Brush.verticalGradient(
                    0.0f to Color.Transparent,
                    0.35f to surfaceColor.copy(alpha = 0.78f),
                    1.0f to surfaceColor.copy(alpha = 0.96f),
                ),
            )
            .navigationBarsPadding()
            .padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 12.dp),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .sharedBounds(
                    sharedContentState = rememberSharedContentState(key = "player_container"),
                    animatedVisibilityScope = animatedVisibilityScope,
                    boundsTransform = { _, _ -> boundsSpring },
                    clipInOverlayDuringTransition = OverlayClip(pillShape),
                )
                .pointerInput(Unit) {
                    var totalUpDrag = 0f
                    detectVerticalDragGestures(
                        onDragStart = { totalUpDrag = 0f },
                        onVerticalDrag = { _, dragAmount ->
                            totalUpDrag += dragAmount
                            if (totalUpDrag < -expandThresholdPx) {
                                totalUpDrag = 0f
                                onExpand()
                            }
                        },
                    )
                }
                .pointerInput(Unit) {
                    detectHorizontalDragGestures(
                        onHorizontalDrag = { _, dragAmount ->
                            scope.launch {
                                val next = (swipeOffsetX.value + dragAmount * 0.55f)
                                    .coerceIn(-skipThresholdPx * 1.4f, skipThresholdPx * 1.4f)
                                swipeOffsetX.snapTo(next)
                            }
                        },
                        onDragEnd = {
                            val current = swipeOffsetX.value
                            if (current <= -skipThresholdPx) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onSkipNext()
                            } else if (current >= skipThresholdPx) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onSkipPrevious()
                            }
                            scope.launch { swipeOffsetX.animateTo(0f) }
                        },
                        onDragCancel = {
                            scope.launch { swipeOffsetX.animateTo(0f) }
                        },
                    )
                }
                .clip(pillShape)
                .clickable(onClick = onExpand),
            shape = pillShape,
            color = containerColor,
            border = BorderStroke(
                width = 1.dp,
                color = MaterialTheme.colorScheme.onSurface.copy(alpha = if (isDark) 0.08f else 0.05f),
            ),
            tonalElevation = 6.dp,
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 10.dp, end = 10.dp, top = 10.dp, bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    AlbumArtwork(
                        coverModel = track.coverModel,
                        contentDescription = track.albumTitle,
                        shape = RoundedCornerShape(18.dp),
                        placeholderIconSize = 22.dp,
                        decodeSizePx = 180,
                        modifier = Modifier
                            .size(48.dp)
                            .sharedElement(
                                sharedContentState = rememberSharedContentState(key = "player_artwork"),
                                animatedVisibilityScope = animatedVisibilityScope,
                                boundsTransform = { _, _ -> boundsSpring },
                            ),
                    )

                    Spacer(Modifier.width(12.dp))

                    Column(
                        modifier = Modifier
                            .weight(1f)
                            .offset { IntOffset(swipeOffsetX.value.roundToInt(), 0) },
                        verticalArrangement = Arrangement.spacedBy(1.dp),
                    ) {
                        Text(
                            text = track.title,
                            style = MaterialTheme.typography.titleSmall.copy(fontWeight = FontWeight.SemiBold),
                            color = MaterialTheme.colorScheme.onSurface,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )

                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = track.artistName,
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )

                            if (activeOutput.isExternal) {
                                Text(
                                    text = "·",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                                )
                                MiniBluetoothBadge(
                                    device = activeOutput,
                                    tint = accentColor,
                                )
                            }
                        }
                    }

                    Spacer(Modifier.width(10.dp))

                    MorphingPlayButton(
                        isPlaying = playback.isPlaying,
                        onClick = onTogglePlayPause,
                        size = 46.dp,
                        iconSize = 24.dp,
                        modifier = Modifier.sharedElement(
                            sharedContentState = rememberSharedContentState(key = "player_play_pause"),
                            animatedVisibilityScope = animatedVisibilityScope,
                            boundsTransform = { _, _ -> boundsSpring },
                        ),
                    )
                }

                MiniPlayerProgressBar(
                    positionFlow = positionFlow,
                    durationMs = playback.durationMs,
                    activeColor = accentColor,
                    trackColor = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.10f),
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 20.dp, end = 20.dp, bottom = 6.dp)
                        .height(3.dp),
                )
            }
        }
    }
}

/**
 * Isolated leaf composable for the mini-player progress line so ticking playback position
 * never recomposes the surrounding MiniPlayer or AlbumList.
 */
@Composable
private fun MiniPlayerProgressBar(
    positionFlow: StateFlow<Long>,
    durationMs: Long,
    activeColor: Color,
    trackColor: Color,
    modifier: Modifier = Modifier,
) {
    val positionMs by positionFlow.collectAsStateWithLifecycle()
    val fraction = if (durationMs > 0L) {
        (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
    } else {
        0f
    }

    Canvas(modifier = modifier) {
        val r = CornerRadius(size.height / 2f, size.height / 2f)
        drawRoundRect(color = trackColor, size = size, cornerRadius = r)
        val fillW = size.width * fraction
        if (fillW > 0f) {
            drawRoundRect(
                color = activeColor,
                size = Size(fillW, size.height),
                cornerRadius = r,
            )
        }
    }
}
