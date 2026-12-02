package dev.ceca.player.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.ceca.player.ui.theme.ExpressiveShapes
import dev.ceca.player.ui.theme.MorphPolygonShape

/**
 * Material 3 Expressive Play/Pause button that physically morphs between a crisp Circle (paused)
 * and a soft rounded Squircle (playing) using `androidx.graphics.shapes.Morph` + spring physics.
 */
@Composable
fun MorphingPlayButton(
    isPlaying: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    size: Dp = 74.dp,
    iconSize: Dp = 36.dp,
    containerColorPaused: Color = MaterialTheme.colorScheme.primary,
    contentColorPaused: Color = MaterialTheme.colorScheme.onPrimary,
    containerColorPlaying: Color = MaterialTheme.colorScheme.primaryContainer,
    contentColorPlaying: Color = MaterialTheme.colorScheme.onPrimaryContainer,
) {
    val haptics = LocalHapticFeedback.current
    val interactionSource = remember { MutableInteractionSource() }
    val isPressed by interactionSource.collectIsPressedAsState()

    val morphProgress by animateFloatAsState(
        targetValue = if (isPlaying) 1f else 0f,
        animationSpec = MaterialTheme.motionScheme.defaultSpatialSpec(),
        label = "playPauseMorph",
    )

    val pressScale by animateFloatAsState(
        targetValue = if (isPressed) 0.91f else 1f,
        animationSpec = MaterialTheme.motionScheme.fastSpatialSpec(),
        label = "playPausePress",
    )

    val bgColor by animateColorAsState(
        targetValue = if (isPlaying) containerColorPlaying else containerColorPaused,
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "playPauseBg",
    )

    val fgColor by animateColorAsState(
        targetValue = if (isPlaying) contentColorPlaying else contentColorPaused,
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "playPauseFg",
    )

    val shape = remember(morphProgress) {
        MorphPolygonShape(
            morph = ExpressiveShapes.playPauseMorph,
            progress = morphProgress,
        )
    }

    Box(
        modifier = modifier
            .size(size)
            .graphicsLayer {
                scaleX = pressScale
                scaleY = pressScale
            }
            .clip(shape)
            .background(bgColor)
            .clickable(
                interactionSource = interactionSource,
                indication = ripple(bounded = true, color = fgColor),
                role = Role.Button,
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    onClick()
                },
            ),
        contentAlignment = Alignment.Center,
    ) {
        AnimatedContent(
            targetState = isPlaying,
            transitionSpec = {
                (fadeIn() + scaleIn(initialScale = 0.72f)) togetherWith
                    (fadeOut() + scaleOut(targetScale = 0.72f))
            },
            label = "playPauseIcon",
        ) { playing ->
            Icon(
                imageVector = if (playing) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                contentDescription = if (playing) "Pauza" else "Odtwórz",
                tint = fgColor,
                modifier = Modifier.size(iconSize),
            )
        }
    }
}
