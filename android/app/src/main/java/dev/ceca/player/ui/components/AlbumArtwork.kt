package dev.ceca.player.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Album
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import coil3.size.Precision
import coil3.size.Size

/**
 * Lightweight, scroll-optimized album cover renderer using Coil3 [AsyncImage] (never
 * SubcomposeAsyncImage!) with explicit pixel downsampling so LazyColumn scrolling stays 120fps.
 */
@Composable
fun AlbumArtwork(
    coverModel: Any?,
    contentDescription: String?,
    shape: Shape,
    modifier: Modifier = Modifier,
    placeholderIconSize: Dp = 28.dp,
    decodeSizePx: Int = 256,
) {
    val context = LocalContext.current
    val containerColor = MaterialTheme.colorScheme.surfaceContainerHigh
    val iconColor = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.45f)

    val request = remember(coverModel, decodeSizePx) {
        coverModel?.let { data ->
            ImageRequest.Builder(context)
                .data(data)
                .size(Size(decodeSizePx, decodeSizePx))
                .precision(Precision.INEXACT)
                .build()
        }
    }

    Box(
        modifier = modifier
            .clip(shape)
            .background(containerColor),
        contentAlignment = Alignment.Center,
    ) {
        if (request != null) {
            AsyncImage(
                model = request,
                contentDescription = contentDescription,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        } else {
            Icon(
                imageVector = Icons.Rounded.Album,
                contentDescription = null,
                tint = iconColor,
                modifier = Modifier.size(placeholderIconSize),
            )
        }
    }
}
