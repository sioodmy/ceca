package dev.ceca.player.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.BluetoothAudio
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Headphones
import androidx.compose.material.icons.rounded.SettingsBluetooth
import androidx.compose.material.icons.rounded.Speaker
import androidx.compose.material.icons.rounded.SpeakerPhone
import androidx.compose.material.icons.rounded.Usb
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.ceca.player.audio.AudioOutputDevice
import dev.ceca.player.audio.AudioOutputState
import dev.ceca.player.audio.AudioOutputType

fun AudioOutputType.iconVector(): ImageVector = when (this) {
    AudioOutputType.BLUETOOTH_HEADPHONES -> Icons.Rounded.Headphones
    AudioOutputType.BLUETOOTH_SPEAKER -> Icons.Rounded.BluetoothAudio
    AudioOutputType.WIRED_HEADPHONES -> Icons.Rounded.Headphones
    AudioOutputType.USB_AUDIO -> Icons.Rounded.Usb
    AudioOutputType.PHONE_SPEAKER -> Icons.Rounded.SpeakerPhone
    AudioOutputType.OTHER -> Icons.Rounded.Speaker
}

/**
 * Spotify-inspired, Material 3 Expressive live Audio Output pill.
 * Highlights connected Bluetooth headphones with their real device name and a subtle pulsing
 * connection dot while playing; tapping opens Android's native Media Output Switcher.
 */
@Composable
fun AudioOutputPill(
    device: AudioOutputDevice,
    isPlaying: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    highlightContainer: Color = MaterialTheme.colorScheme.primaryContainer,
    highlightContent: Color = MaterialTheme.colorScheme.onPrimaryContainer,
) {
    val isHighlighted = device.isExternal

    val containerColor by animateColorAsState(
        targetValue = if (isHighlighted) {
            highlightContainer
        } else {
            MaterialTheme.colorScheme.surfaceContainerHigh.copy(alpha = 0.72f)
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "outputPillBg",
    )

    val contentColor by animateColorAsState(
        targetValue = if (isHighlighted) {
            highlightContent
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant
        },
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "outputPillFg",
    )

    val pulseAlpha = if (isPlaying && device.isBluetooth) {
        val pulseTransition = rememberInfiniteTransition(label = "btPulse")
        val a by pulseTransition.animateFloat(
            initialValue = 0.45f,
            targetValue = 1f,
            animationSpec = infiniteRepeatable(
                animation = tween(900, easing = FastOutSlowInEasing),
                repeatMode = RepeatMode.Reverse,
            ),
            label = "btPulseAlpha",
        )
        a
    } else {
        0.75f
    }

    Surface(
        onClick = onClick,
        modifier = modifier,
        shape = CircleShape,
        color = containerColor,
        contentColor = contentColor,
    ) {
        AnimatedContent(
            targetState = device,
            transitionSpec = {
                (fadeIn() + slideInVertically { it / 3 }) togetherWith
                    (fadeOut() + slideOutVertically { -it / 3 })
            },
            label = "outputDeviceSwap",
        ) { active ->
            Row(
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(
                        imageVector = if (active.isBluetooth) {
                            Icons.Rounded.BluetoothAudio
                        } else {
                            active.type.iconVector()
                        },
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                }

                Text(
                    text = active.name,
                    style = MaterialTheme.typography.labelLarge,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )

                if (active.isBluetooth) {
                    Box(
                        modifier = Modifier
                            .size(7.dp)
                            .alpha(if (isPlaying) pulseAlpha else 0.75f)
                            .clip(CircleShape)
                            .background(contentColor),
                    )
                }
            }
        }
    }
}

/**
 * Compact inline Bluetooth badge for the Mini Player bar when headphones are connected.
 */
@Composable
fun MiniBluetoothBadge(
    device: AudioOutputDevice,
    modifier: Modifier = Modifier,
    tint: Color = MaterialTheme.colorScheme.primary,
) {
    if (!device.isExternal) return
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Icon(
            imageVector = if (device.isBluetooth) Icons.Rounded.BluetoothAudio else device.type.iconVector(),
            contentDescription = device.name,
            tint = tint,
            modifier = Modifier.size(12.dp),
        )
        Text(
            text = device.name,
            style = MaterialTheme.typography.labelSmall,
            color = tint,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * Clean fallback bottom sheet shown if the platform Media Output Switcher is unavailable.
 */
@Composable
fun AudioOutputSheet(
    outputState: AudioOutputState,
    onDismiss: () -> Unit,
    onOpenBluetoothSettings: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 24.dp)
                .padding(bottom = 24.dp),
        ) {
            Text(
                text = "Wyjście audio",
                style = MaterialTheme.typography.headlineSmall,
                color = MaterialTheme.colorScheme.onSurface,
            )
            Spacer(Modifier.height(4.dp))
            Text(
                text = "Aktywne urządzenie odtwarzania",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            Spacer(Modifier.height(16.dp))

            val devices = outputState.availableDevices.ifEmpty { listOf(outputState.activeDevice) }
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                devices.forEach { dev ->
                    val active = dev.isActive ||
                        (dev.name == outputState.activeDevice.name && dev.type == outputState.activeDevice.type)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(18.dp))
                            .background(
                                if (active) {
                                    MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.7f)
                                } else {
                                    MaterialTheme.colorScheme.surfaceContainer
                                },
                            )
                            .clickable(onClick = onOpenBluetoothSettings)
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            imageVector = if (dev.isBluetooth) Icons.Rounded.BluetoothAudio else dev.type.iconVector(),
                            contentDescription = null,
                            tint = if (active) {
                                MaterialTheme.colorScheme.onPrimaryContainer
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            modifier = Modifier.size(22.dp),
                        )
                        Spacer(Modifier.width(14.dp))
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = dev.name,
                                style = MaterialTheme.typography.titleSmall,
                                color = if (active) {
                                    MaterialTheme.colorScheme.onPrimaryContainer
                                } else {
                                    MaterialTheme.colorScheme.onSurface
                                },
                            )
                            Text(
                                text = when (dev.type) {
                                    AudioOutputType.BLUETOOTH_HEADPHONES -> "Bluetooth · Słuchawki"
                                    AudioOutputType.BLUETOOTH_SPEAKER -> "Bluetooth · Głośnik"
                                    AudioOutputType.WIRED_HEADPHONES -> "Przewodowe"
                                    AudioOutputType.USB_AUDIO -> "USB Audio"
                                    AudioOutputType.PHONE_SPEAKER -> "To urządzenie"
                                    AudioOutputType.OTHER -> "Audio"
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = if (active) {
                                    MaterialTheme.colorScheme.onPrimaryContainer.copy(alpha = 0.75f)
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                            )
                        }
                        if (active) {
                            Icon(
                                imageVector = Icons.Rounded.CheckCircle,
                                contentDescription = "Aktywne",
                                tint = MaterialTheme.colorScheme.onPrimaryContainer,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                }
            }

            Spacer(Modifier.height(16.dp))

            FilledTonalButton(
                onClick = {
                    onDismiss()
                    onOpenBluetoothSettings()
                },
                modifier = Modifier.fillMaxWidth(),
                shape = CircleShape,
            ) {
                Icon(
                    imageVector = Icons.Rounded.SettingsBluetooth,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
                Spacer(Modifier.width(8.dp))
                Text("Ustawienia Bluetooth")
            }
        }
    }
}
