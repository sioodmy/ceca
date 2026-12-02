package dev.ceca.player.ui.screens

import androidx.compose.animation.AnimatedVisibilityScope
import androidx.compose.animation.SharedTransitionScope
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Lyrics
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.ceca.player.data.model.AlbumWithTracks
import dev.ceca.player.data.model.Track
import dev.ceca.player.ui.components.AlbumArtwork
import dev.ceca.player.ui.components.MiniEqualizer
import dev.ceca.player.ui.theme.AlbumAccent
import dev.ceca.player.ui.theme.rememberExpressiveListItemShape
import dev.ceca.player.ui.util.TimeFormatters

/**
 * Google Android 16 Material 3 Expressive Album Detail Screen:
 * - Shared-element morphing hero cover + dynamic palette atmosphere
 * - Signature M3E asymmetric Connected Button Group (Play + Shuffle)
 * - Sculpted segmented track cards with shape-morphing active track
 */
@Composable
fun SharedTransitionScope.AlbumDetailScreen(
    albumWithTracks: AlbumWithTracks,
    albumAccent: AlbumAccent?,
    playingTrackId: Long?,
    isPlaying: Boolean,
    hasMiniPlayer: Boolean,
    animatedVisibilityScope: AnimatedVisibilityScope,
    onBack: () -> Unit,
    onPlayAll: () -> Unit,
    onShuffleAll: () -> Unit,
    onTrackClick: (index: Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val album = albumWithTracks.album
    val tracks = albumWithTracks.tracks
    val isDark = isSystemInDarkTheme()
    val haptics = LocalHapticFeedback.current
    val baseBg = MaterialTheme.colorScheme.surface
    val boundsSpring = MaterialTheme.motionScheme.defaultSpatialSpec<Rect>()

    val headerTint by animateColorAsState(
        targetValue = albumAccent?.surfaceTint(baseBg, isDark) ?: baseBg,
        animationSpec = MaterialTheme.motionScheme.slowEffectsSpec(),
        label = "albumDetailTint",
    )

    val accentHighlight by animateColorAsState(
        targetValue = albumAccent?.accentForText(MaterialTheme.colorScheme.primary, isDark)
            ?: MaterialTheme.colorScheme.primary,
        animationSpec = MaterialTheme.motionScheme.defaultEffectsSpec(),
        label = "albumDetailAccent",
    )

    val metadataSummary = remember(album.year, album.trackCount, album.totalDurationSecs, album.isSingles) {
        buildList {
            if (album.isSingles) {
                add("Single")
            } else if (album.year != null && album.year > 0) {
                add(album.year.toString())
            }
            add(TimeFormatters.formatTrackCountPl(album.trackCount))
            if (album.totalDurationSecs > 0.0) {
                add(TimeFormatters.formatAlbumDuration(album.totalDurationSecs))
            }
        }.joinToString(" · ")
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(
                Brush.verticalGradient(
                    0.0f to headerTint,
                    0.46f to baseBg,
                    1.0f to baseBg,
                ),
            ),
    ) {
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .navigationBarsPadding(),
            contentPadding = PaddingValues(
                start = 16.dp,
                end = 16.dp,
                top = 8.dp,
                bottom = if (hasMiniPlayer) 114.dp else 32.dp,
            ),
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            item(key = "album_hero") {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Surface(
                            onClick = onBack,
                            shape = CircleShape,
                            color = MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.75f),
                            contentColor = MaterialTheme.colorScheme.onSurface,
                            modifier = Modifier.size(44.dp),
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Icon(
                                    imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                                    contentDescription = "Wstecz",
                                    modifier = Modifier.size(22.dp),
                                )
                            }
                        }
                    }

                    Spacer(Modifier.height(10.dp))

                    AlbumArtwork(
                        coverModel = album.coverModel,
                        contentDescription = album.title,
                        shape = RoundedCornerShape(28.dp),
                        placeholderIconSize = 64.dp,
                        decodeSizePx = 768,
                        modifier = Modifier
                            .size(236.dp)
                            .sharedElement(
                                sharedContentState = rememberSharedContentState(key = "album_art_${album.id}"),
                                animatedVisibilityScope = animatedVisibilityScope,
                                boundsTransform = { _, _ -> boundsSpring },
                            ),
                    )

                    Spacer(Modifier.height(22.dp))

                    Text(
                        text = album.title,
                        style = MaterialTheme.typography.headlineMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                        textAlign = TextAlign.Center,
                        modifier = Modifier
                            .padding(horizontal = 8.dp)
                            .sharedBounds(
                                sharedContentState = rememberSharedContentState(key = "album_title_${album.id}"),
                                animatedVisibilityScope = animatedVisibilityScope,
                                boundsTransform = { _, _ -> boundsSpring },
                            ),
                    )

                    Spacer(Modifier.height(4.dp))

                    Text(
                        text = album.artistName,
                        style = MaterialTheme.typography.titleMedium,
                        color = accentHighlight,
                        textAlign = TextAlign.Center,
                    )

                    Spacer(Modifier.height(4.dp))

                    Text(
                        text = metadataSummary,
                        style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )

                    Spacer(Modifier.height(22.dp))

                    // M3 Expressive Asymmetric Connected Button Group
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Button(
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onPlayAll()
                            },
                            modifier = Modifier
                                .weight(1.35f)
                                .height(54.dp),
                            shape = RoundedCornerShape(
                                topStart = 28.dp,
                                bottomStart = 28.dp,
                                topEnd = 10.dp,
                                bottomEnd = 10.dp,
                            ),
                            contentPadding = ButtonDefaults.ContentPadding,
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.PlayArrow,
                                contentDescription = null,
                                modifier = Modifier.size(22.dp),
                            )
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = "Odtwórz",
                                style = MaterialTheme.typography.labelLarge,
                            )
                        }

                        FilledTonalButton(
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onShuffleAll()
                            },
                            modifier = Modifier
                                .weight(1f)
                                .height(54.dp),
                            shape = RoundedCornerShape(
                                topStart = 10.dp,
                                bottomStart = 10.dp,
                                topEnd = 28.dp,
                                bottomEnd = 28.dp,
                            ),
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.Shuffle,
                                contentDescription = null,
                                modifier = Modifier.size(20.dp),
                            )
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = "Losowo",
                                style = MaterialTheme.typography.labelLarge,
                            )
                        }
                    }

                    Spacer(Modifier.height(18.dp))
                }
            }

            // Sculpted M3 Expressive Segmented Track Cards
            val trackCount = tracks.size
            itemsIndexed(
                items = tracks,
                key = { _, track -> track.id },
                contentType = { _, _ -> "track_row" },
            ) { index, track ->
                val showDiscHeader = albumWithTracks.hasMultipleDiscs &&
                    (index == 0 || tracks[index - 1].discNumber != track.discNumber)

                if (showDiscHeader) {
                    Text(
                        text = "Płyta ${track.discNumber}",
                        style = MaterialTheme.typography.labelLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(
                            start = 14.dp,
                            top = if (index == 0) 4.dp else 14.dp,
                            bottom = 6.dp,
                        ),
                    )
                }

                val isCurrentTrack = track.id == playingTrackId
                TrackExpressiveRow(
                    track = track,
                    index = index,
                    totalCount = trackCount,
                    displayIndex = track.trackNumber?.takeIf { it > 0 } ?: (index + 1),
                    isCurrentTrack = isCurrentTrack,
                    isPlaying = isCurrentTrack && isPlaying,
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        onTrackClick(index)
                    },
                )
            }
        }
    }
}

@Composable
private fun TrackExpressiveRow(
    track: Track,
    index: Int,
    totalCount: Int,
    displayIndex: Int,
    isCurrentTrack: Boolean,
    isPlaying: Boolean,
    onClick: () -> Unit,
) {
    val cardShape = rememberExpressiveListItemShape(
        index = index,
        count = totalCount,
        isActive = isCurrentTrack,
        outerRadius = 24.dp,
        innerRadius = 6.dp,
    )

    val bgColor by animateColorAsState(
        targetValue = if (isCurrentTrack) {
            MaterialTheme.colorScheme.primaryContainer
        } else {
            MaterialTheme.colorScheme.surfaceContainerLow
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "trackCardBg",
    )

    val extraPad by animateDpAsState(
        targetValue = if (isCurrentTrack) 3.dp else 0.dp,
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "trackActivePad",
    )

    val primaryFg = if (isCurrentTrack) {
        MaterialTheme.colorScheme.onPrimaryContainer
    } else {
        MaterialTheme.colorScheme.onSurface
    }
    val mutedFg = if (isCurrentTrack) {
        MaterialTheme.colorScheme.onPrimaryContainer.copy(alpha = 0.78f)
    } else {
        MaterialTheme.colorScheme.onSurfaceVariant
    }

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = extraPad.coerceAtLeast(0.dp)),
        shape = cardShape,
        color = bgColor,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier.width(28.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (isCurrentTrack) {
                    MiniEqualizer(
                        isPlaying = isPlaying,
                        color = primaryFg,
                        size = 16.dp,
                    )
                } else {
                    Text(
                        text = displayIndex.toString(),
                        style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
                        color = mutedFg.copy(alpha = 0.75f),
                    )
                }
            }

            Spacer(Modifier.width(10.dp))

            Text(
                text = track.title,
                style = MaterialTheme.typography.bodyLarge.copy(
                    fontWeight = if (isCurrentTrack) FontWeight.SemiBold else FontWeight.Normal,
                ),
                color = primaryFg,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )

            Spacer(Modifier.width(10.dp))

            if (track.hasLyrics) {
                Icon(
                    imageVector = Icons.Rounded.Lyrics,
                    contentDescription = "Zsynchronizowany tekst",
                    tint = mutedFg.copy(alpha = 0.65f),
                    modifier = Modifier.size(15.dp),
                )
                Spacer(Modifier.width(10.dp))
            }

            Text(
                text = TimeFormatters.formatTrackTimeSecs(track.durationSecs),
                style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"),
                color = mutedFg,
            )
        }
    }
}
