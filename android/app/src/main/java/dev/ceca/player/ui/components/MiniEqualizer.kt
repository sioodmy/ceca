package dev.ceca.player.ui.components

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * Minimal animated 3-bar equalizer indicator. Zero animation frames when paused.
 */
@Composable
fun MiniEqualizer(
    isPlaying: Boolean,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.primary,
    size: Dp = 18.dp,
) {
    if (!isPlaying) {
        Canvas(modifier = modifier.size(size)) {
            drawEqBars(floatArrayOf(0.32f, 0.56f, 0.28f), color)
        }
        return
    }

    val transition = rememberInfiniteTransition(label = "miniEq")
    val bar1 by transition.animateFloat(
        initialValue = 0.28f,
        targetValue = 0.95f,
        animationSpec = infiniteRepeatable(
            animation = tween(420, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse,
        ),
        label = "eq1",
    )
    val bar2 by transition.animateFloat(
        initialValue = 0.88f,
        targetValue = 0.25f,
        animationSpec = infiniteRepeatable(
            animation = tween(520, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse,
        ),
        label = "eq2",
    )
    val bar3 by transition.animateFloat(
        initialValue = 0.40f,
        targetValue = 0.85f,
        animationSpec = infiniteRepeatable(
            animation = tween(360, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse,
        ),
        label = "eq3",
    )

    Canvas(modifier = modifier.size(size)) {
        drawEqBars(floatArrayOf(bar1, bar2, bar3), color)
    }
}

private fun androidx.compose.ui.graphics.drawscope.DrawScope.drawEqBars(
    heights: FloatArray,
    color: Color,
) {
    val barCount = 3
    val gap = size.width * 0.16f
    val barWidth = (size.width - gap * (barCount - 1)) / barCount
    val radius = CornerRadius(barWidth / 2f, barWidth / 2f)

    for (i in 0 until barCount) {
        val h = (size.height * heights[i]).coerceAtLeast(barWidth)
        val x = i * (barWidth + gap)
        val y = size.height - h
        drawRoundRect(
            color = color,
            topLeft = Offset(x, y),
            size = Size(barWidth, h),
            cornerRadius = radius,
        )
    }
}
