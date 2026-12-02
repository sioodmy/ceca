package dev.ceca.player.ui.components

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.dp
import kotlin.math.PI
import kotlin.math.sin

/**
 * Interactive Material 3 Expressive wavy audio seekbar.
 * Only ticks its wave phase animation while actively playing (zero CPU cost when paused).
 */
@Composable
fun WavySeekBar(
    progress: Float,
    isPlaying: Boolean,
    onSeekPreview: (Float) -> Unit,
    onSeekCommit: (Float) -> Unit,
    modifier: Modifier = Modifier,
    activeColor: Color = MaterialTheme.colorScheme.primary,
    inactiveColor: Color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.16f),
) {
    val haptics = LocalHapticFeedback.current
    var isDragging by remember { mutableStateOf(false) }
    var dragProgress by remember { mutableFloatStateOf(progress) }

    val displayedProgress = if (isDragging) dragProgress else progress.coerceIn(0f, 1f)
    val shouldAnimateWave = isPlaying && !isDragging

    val waveAmplitudeFactor by animateFloatAsState(
        targetValue = if (shouldAnimateWave) 1f else 0f,
        animationSpec = MaterialTheme.motionScheme.defaultEffectsSpec(),
        label = "waveAmplitude",
    )

    val thumbScale by animateFloatAsState(
        targetValue = if (isDragging) 1.25f else 1f,
        animationSpec = MaterialTheme.motionScheme.fastSpatialSpec(),
        label = "thumbScale",
    )

    val phase = if (waveAmplitudeFactor > 0.01f) {
        val infiniteTransition = rememberInfiniteTransition(label = "wavyPhase")
        val p by infiniteTransition.animateFloat(
            initialValue = 0f,
            targetValue = (2.0 * PI).toFloat(),
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 1500, easing = LinearEasing),
                repeatMode = RepeatMode.Restart,
            ),
            label = "wavePhase",
        )
        p
    } else {
        0f
    }

    val wavePath = remember { Path() }

    Canvas(
        modifier = modifier
            .fillMaxWidth()
            .height(36.dp)
            .pointerInput(Unit) {
                detectTapGestures { offset ->
                    val fraction = (offset.x / size.width.coerceAtLeast(1)).coerceIn(0f, 1f)
                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    onSeekCommit(fraction)
                }
            }
            .pointerInput(Unit) {
                detectHorizontalDragGestures(
                    onDragStart = { offset ->
                        isDragging = true
                        dragProgress = (offset.x / size.width.coerceAtLeast(1)).coerceIn(0f, 1f)
                        onSeekPreview(dragProgress)
                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    },
                    onHorizontalDrag = { change, _ ->
                        change.consume()
                        dragProgress = (change.position.x / size.width.coerceAtLeast(1)).coerceIn(0f, 1f)
                        onSeekPreview(dragProgress)
                    },
                    onDragEnd = {
                        isDragging = false
                        onSeekCommit(dragProgress)
                    },
                    onDragCancel = {
                        isDragging = false
                    },
                )
            },
    ) {
        val centerY = size.height / 2f
        val strokePx = 3.5.dp.toPx()
        val thumbWidth = 4.dp.toPx() * thumbScale
        val thumbHeight = 18.dp.toPx() * thumbScale
        val horizontalInset = thumbWidth / 2f + 2.dp.toPx()
        val trackStart = horizontalInset
        val trackEnd = (size.width - horizontalInset).coerceAtLeast(trackStart)
        val trackWidth = (trackEnd - trackStart).coerceAtLeast(1f)
        val thumbX = trackStart + trackWidth * displayedProgress
        val gap = 6.dp.toPx()

        val inactiveStart = (thumbX + gap).coerceAtMost(trackEnd)
        if (inactiveStart < trackEnd) {
            drawLine(
                color = inactiveColor,
                start = Offset(inactiveStart, centerY),
                end = Offset(trackEnd, centerY),
                strokeWidth = strokePx,
                cap = StrokeCap.Round,
            )
        }

        val activeEnd = (thumbX - gap).coerceAtLeast(trackStart)
        if (activeEnd > trackStart) {
            val maxAmplitude = 3.dp.toPx() * waveAmplitudeFactor
            val wavelength = 24.dp.toPx()
            val k = (2.0 * PI / wavelength).toFloat()

            if (maxAmplitude < 0.15f) {
                drawLine(
                    color = activeColor,
                    start = Offset(trackStart, centerY),
                    end = Offset(activeEnd, centerY),
                    strokeWidth = strokePx,
                    cap = StrokeCap.Round,
                )
            } else {
                wavePath.reset()
                val step = 4f
                var x = trackStart
                var first = true
                val activeSpan = (activeEnd - trackStart).coerceAtLeast(1f)
                val endTaperSpan = 12.dp.toPx()
                val startTaperSpan = 8.dp.toPx()
                val spanScale = (activeSpan / 16.dp.toPx()).coerceIn(0f, 1f)
                while (x <= activeEnd) {
                    val endTaper = ((activeEnd - x) / endTaperSpan).coerceIn(0f, 1f)
                    val startTaper = ((x - trackStart) / startTaperSpan).coerceIn(0f, 1f)
                    val env = minOf(endTaper, startTaper, spanScale)
                    val y = centerY + sin(k * (x - trackStart) - phase) * maxAmplitude * env
                    if (first) {
                        wavePath.moveTo(x, y)
                        first = false
                    } else {
                        wavePath.lineTo(x, y)
                    }
                    x += step
                }
                wavePath.lineTo(activeEnd, centerY)
                drawPath(
                    path = wavePath,
                    color = activeColor,
                    style = Stroke(width = strokePx, cap = StrokeCap.Round),
                )
            }
        }

        drawRoundRect(
            color = activeColor,
            topLeft = Offset(thumbX - thumbWidth / 2f, centerY - thumbHeight / 2f),
            size = Size(thumbWidth, thumbHeight),
            cornerRadius = CornerRadius(thumbWidth / 2f, thumbWidth / 2f),
        )
    }
}
