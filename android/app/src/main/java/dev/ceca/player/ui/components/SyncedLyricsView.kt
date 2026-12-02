package dev.ceca.player.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Lyrics
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.ceca.player.data.model.LyricsLine
import dev.ceca.player.data.model.SyncedLyrics
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map

/**
 * Immersive, minimalist synced lyrics canvas powered by Ceca's `.yaml` files.
 * Derives ONLY `activeIndex` via `distinctUntilChanged`, so it recomposes strictly when
 * the active lyric line changes (zero per-tick recomposition churn).
 */
@Composable
fun SyncedLyricsView(
    lyrics: SyncedLyrics,
    positionFlow: StateFlow<Long>,
    isPlaying: Boolean,
    onSeekTo: (Long) -> Unit,
    modifier: Modifier = Modifier,
    activeAccent: Color = MaterialTheme.colorScheme.onSurface,
) {
    if (lyrics.isEmpty) {
        Box(
            modifier = modifier.fillMaxSize(),
            contentAlignment = Alignment.Center,
        ) {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier.padding(32.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.Lyrics,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f),
                    modifier = Modifier.size(40.dp),
                )
                Spacer(Modifier.height(12.dp))
                Text(
                    text = "Brak zsynchronizowanego tekstu",
                    style = MaterialTheme.typography.titleMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    text = "Ten utwór nie ma pliku .yaml w bibliotece Ceca",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.7f),
                    textAlign = TextAlign.Center,
                )
            }
        }
        return
    }

    val activeIndexFlow = remember(lyrics, positionFlow) {
        positionFlow.map { lyrics.activeIndexAt(it) }.distinctUntilChanged()
    }
    val activeIndex by activeIndexFlow.collectAsStateWithLifecycle(
        initialValue = lyrics.activeIndexAt(positionFlow.value),
    )

    val listState = rememberLazyListState()
    val density = LocalDensity.current
    val haptics = LocalHapticFeedback.current

    var lastUserScrollAt by remember { mutableLongStateOf(0L) }
    val isUserScrolling = listState.isScrollInProgress

    LaunchedEffect(isUserScrolling) {
        if (isUserScrolling) {
            lastUserScrollAt = System.currentTimeMillis()
        }
    }

    LaunchedEffect(activeIndex, lyrics) {
        if (activeIndex < 0) return@LaunchedEffect
        val elapsedSinceManual = System.currentTimeMillis() - lastUserScrollAt
        if (elapsedSinceManual < 3_500L) {
            delay(3_500L - elapsedSinceManual)
        }
        val offsetPx = with(density) { (-96).dp.roundToPx() }
        runCatching {
            listState.animateScrollToItem(index = activeIndex, scrollOffset = offsetPx)
        }
    }

    LazyColumn(
        state = listState,
        modifier = modifier
            .fillMaxSize()
            .graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }
            .drawWithContent {
                drawContent()
                drawRect(
                    brush = Brush.verticalGradient(
                        0.0f to Color.Transparent,
                        0.10f to Color.Black,
                        0.88f to Color.Black,
                        1.0f to Color.Transparent,
                    ),
                    blendMode = BlendMode.DstIn,
                )
            },
        contentPadding = PaddingValues(top = 64.dp, bottom = 140.dp, start = 24.dp, end = 24.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        itemsIndexed(
            items = lyrics.lines,
            key = { index, line -> "${index}_${line.timeMs}" },
        ) { index, line ->
            val isActive = index == activeIndex
            val isPast = activeIndex >= 0 && index < activeIndex

            LyricLineItem(
                line = line,
                isActive = isActive,
                isPast = isPast,
                isPlaying = isPlaying,
                activeColor = activeAccent,
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    lastUserScrollAt = 0L
                    onSeekTo(line.timeMs)
                },
            )
        }
    }
}

@Composable
private fun LyricLineItem(
    line: LyricsLine,
    isActive: Boolean,
    isPast: Boolean,
    isPlaying: Boolean,
    activeColor: Color,
    onClick: () -> Unit,
) {
    val scale by animateFloatAsState(
        targetValue = if (isActive) 1.03f else 0.96f,
        animationSpec = MaterialTheme.motionScheme.defaultSpatialSpec(),
        label = "lyricScale",
    )

    val textColor by animateColorAsState(
        targetValue = when {
            isActive -> activeColor
            isPast -> MaterialTheme.colorScheme.onSurface.copy(alpha = 0.30f)
            else -> MaterialTheme.colorScheme.onSurface.copy(alpha = 0.44f)
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "lyricColor",
    )

    if (line.isInstrumental) {
        InstrumentalInterludeRow(
            isActive = isActive,
            isPlaying = isPlaying,
            color = textColor,
            onClick = onClick,
        )
    } else {
        val subColor by animateColorAsState(
            targetValue = when {
                isActive -> activeColor.copy(alpha = 0.72f)
                isPast -> MaterialTheme.colorScheme.onSurface.copy(alpha = 0.22f)
                else -> MaterialTheme.colorScheme.onSurface.copy(alpha = 0.34f)
            },
            animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
            label = "lyricSubColor",
        )

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(14.dp))
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = onClick,
                )
                .padding(vertical = 4.dp)
                .graphicsLayer {
                    scaleX = scale
                    scaleY = scale
                    transformOrigin = TransformOrigin(0f, 0.5f)
                },
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Text(
                text = line.text,
                style = MaterialTheme.typography.headlineSmall.copy(
                    fontSize = 24.sp,
                    lineHeight = 31.sp,
                    fontWeight = if (isActive) FontWeight.Bold else FontWeight.SemiBold,
                    letterSpacing = (-0.4).sp,
                ),
                color = textColor,
                modifier = Modifier.fillMaxWidth(),
            )
            if (!line.transliteration.isNullOrBlank()) {
                Text(
                    text = line.transliteration,
                    style = MaterialTheme.typography.bodyMedium.copy(
                        fontSize = 14.sp,
                        lineHeight = 19.sp,
                        fontWeight = if (isActive) FontWeight.Medium else FontWeight.Normal,
                    ),
                    color = subColor,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun InstrumentalInterludeRow(
    isActive: Boolean,
    isPlaying: Boolean,
    color: Color,
    onClick: () -> Unit,
) {
    val pulse = if (isActive && isPlaying) {
        val transition = rememberInfiniteTransition(label = "interlude")
        val p by transition.animateFloat(
            initialValue = 0f,
            targetValue = 3f,
            animationSpec = infiniteRepeatable(
                animation = tween(1500, easing = FastOutSlowInEasing),
                repeatMode = RepeatMode.Restart,
            ),
            label = "interludeDots",
        )
        p
    } else {
        -1f
    }

    Row(
        modifier = Modifier
            .clip(CircleShape)
            .clickable(onClick = onClick)
            .padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        repeat(3) { idx ->
            val dotScale = if (pulse >= 0f) {
                val dist = kotlin.math.abs(pulse - idx)
                (1.35f - (dist * 0.35f)).coerceIn(0.85f, 1.35f)
            } else if (isActive) {
                1.05f
            } else {
                0.75f
            }
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .graphicsLayer {
                        scaleX = dotScale
                        scaleY = dotScale
                    }
                    .clip(CircleShape)
                    .background(color.copy(alpha = if (isActive) 0.9f else 0.35f)),
            )
        }
    }
}
