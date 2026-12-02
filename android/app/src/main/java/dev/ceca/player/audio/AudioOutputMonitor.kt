package dev.ceca.player.audio

import android.Manifest
import android.bluetooth.BluetoothAdapter
import android.bluetooth.BluetoothManager
import android.bluetooth.BluetoothProfile
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.media.AudioDeviceCallback
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.media.MediaRoute2Info
import android.media.MediaRouter2
import android.media.RouteDiscoveryPreference
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import androidx.compose.runtime.Immutable
import androidx.core.content.ContextCompat
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

enum class AudioOutputType {
    BLUETOOTH_HEADPHONES,
    BLUETOOTH_SPEAKER,
    WIRED_HEADPHONES,
    USB_AUDIO,
    PHONE_SPEAKER,
    OTHER,
}

@Immutable
data class AudioOutputDevice(
    val id: String,
    val name: String,
    val type: AudioOutputType,
    val isActive: Boolean = true,
) {
    val isBluetooth: Boolean
        get() = type == AudioOutputType.BLUETOOTH_HEADPHONES || type == AudioOutputType.BLUETOOTH_SPEAKER

    val isExternal: Boolean
        get() = type != AudioOutputType.PHONE_SPEAKER
}

@Immutable
data class AudioOutputState(
    val activeDevice: AudioOutputDevice = AudioOutputDevice(
        id = "speaker",
        name = "Głośnik telefonu",
        type = AudioOutputType.PHONE_SPEAKER,
        isActive = true,
    ),
    val availableDevices: List<AudioOutputDevice> = emptyList(),
)

/**
 * Monitors active audio output in real time (Bluetooth A2DP / LE Audio headphones,
 * wired headphones, USB-C DACs, and phone speaker) — similar to Spotify's live output pill.
 *
 * Uses Android's MediaRouter2 (API 30+) + AudioManager.AudioDeviceCallback so it accurately
 * reflects both connected Bluetooth device names AND manual output switching without requiring
 * intrusive Bluetooth runtime permissions.
 */
class AudioOutputMonitor(private val context: Context) {

    private val audioManager = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
    private val mainHandler = Handler(Looper.getMainLooper())

    private val _state = MutableStateFlow(AudioOutputState())
    val state: StateFlow<AudioOutputState> = _state.asStateFlow()

    private var started = false
    private var mediaRouter2: MediaRouter2? = null
    private var routeCallback: Any? = null
    private var controllerCallback: Any? = null

    private val audioDeviceCallback = object : AudioDeviceCallback() {
        override fun onAudioDevicesAdded(addedDevices: Array<out AudioDeviceInfo>) {
            refresh()
        }

        override fun onAudioDevicesRemoved(removedDevices: Array<out AudioDeviceInfo>) {
            refresh()
        }
    }

    private val btReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            refresh()
        }
    }

    fun start() {
        if (started) return
        started = true

        audioManager.registerAudioDeviceCallback(audioDeviceCallback, mainHandler)

        val filter = IntentFilter().apply {
            addAction(BluetoothAdapter.ACTION_CONNECTION_STATE_CHANGED)
            addAction(AudioManager.ACTION_HEADSET_PLUG)
            addAction(AudioManager.ACTION_AUDIO_BECOMING_NOISY)
        }
        ContextCompat.registerReceiver(
            context,
            btReceiver,
            filter,
            ContextCompat.RECEIVER_EXPORTED,
        )

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            runCatching {
                val router = MediaRouter2.getInstance(context)
                mediaRouter2 = router
                val rCb = object : MediaRouter2.RouteCallback() {
                    override fun onRoutesUpdated(routes: MutableList<MediaRoute2Info>) {
                        refresh()
                    }
                }
                val cCb = object : MediaRouter2.ControllerCallback() {
                    override fun onControllerUpdated(controller: MediaRouter2.RoutingController) {
                        refresh()
                    }
                }
                routeCallback = rCb
                controllerCallback = cCb
                val pref = RouteDiscoveryPreference.Builder(
                    listOf(MediaRoute2Info.FEATURE_LIVE_AUDIO),
                    false,
                ).build()
                router.registerRouteCallback(context.mainExecutor, rCb, pref)
                router.registerControllerCallback(context.mainExecutor, cCb)
            }
        }

        refresh()
    }

    fun stop() {
        if (!started) return
        started = false
        runCatching { audioManager.unregisterAudioDeviceCallback(audioDeviceCallback) }
        runCatching { context.unregisterReceiver(btReceiver) }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            runCatching {
                val router = mediaRouter2
                (routeCallback as? MediaRouter2.RouteCallback)?.let { router?.unregisterRouteCallback(it) }
                (controllerCallback as? MediaRouter2.ControllerCallback)?.let {
                    router?.unregisterControllerCallback(it)
                }
            }
        }
    }

    fun refresh() {
        val available = queryAudioManagerOutputs()
        val routerActive = queryMediaRouter2ActiveDevice()

        val active = when {
            routerActive != null -> {
                // If MediaRouter2 gave a generic name like "Bluetooth", enrich from AudioDeviceInfo
                if (routerActive.isBluetooth && isGenericName(routerActive.name)) {
                    val matchedBt = available.firstOrNull { it.isBluetooth }
                    if (matchedBt != null) {
                        routerActive.copy(name = matchedBt.name)
                    } else {
                        routerActive
                    }
                } else {
                    routerActive
                }
            }
            else -> pickBestFromAudioManager(available)
        }

        val normalizedList = available.map { dev ->
            dev.copy(isActive = dev.type == active.type && (dev.name == active.name || dev.id == active.id))
        }

        _state.value = AudioOutputState(
            activeDevice = active,
            availableDevices = normalizedList,
        )
    }

    /**
     * Opens Android's native System Media Output Switcher (Android 14+ public API, with SystemUI
     * fallback on Android 11–13). Returns false if the platform switcher could not be opened so
     * the caller can present the in-app expressive sheet instead.
     */
    fun openSystemOutputSwitcher(): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            val shown = runCatching {
                MediaRouter2.getInstance(context).showSystemOutputSwitcher()
            }.getOrDefault(false)
            if (shown) return true
        }

        val sysUiIntent = Intent("com.android.systemui.action.LAUNCH_MEDIA_OUTPUT_DIALOG").apply {
            putExtra("package_name", context.packageName)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        val launched = runCatching {
            context.startActivity(sysUiIntent)
            true
        }.getOrDefault(false)

        return launched
    }

    fun openBluetoothSettings() {
        val intent = Intent(Settings.ACTION_BLUETOOTH_SETTINGS).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        runCatching { context.startActivity(intent) }
    }

    private fun queryMediaRouter2ActiveDevice(): AudioOutputDevice? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return null
        return runCatching {
            val router = mediaRouter2 ?: MediaRouter2.getInstance(context)
            val route = router.systemController.selectedRoutes.firstOrNull() ?: return null
            val routeName = route.name?.toString()?.trim().orEmpty()
            val mappedType = mapMediaRouteType(route)
            val friendlyName = when {
                mappedType == AudioOutputType.PHONE_SPEAKER -> "Głośnik telefonu"
                routeName.isNotEmpty() && !routeName.equals("Phone", ignoreCase = true) -> routeName
                mappedType == AudioOutputType.BLUETOOTH_HEADPHONES -> "Słuchawki Bluetooth"
                mappedType == AudioOutputType.WIRED_HEADPHONES -> "Słuchawki przewodowe"
                mappedType == AudioOutputType.USB_AUDIO -> "USB Audio"
                else -> "Głośnik telefonu"
            }
            AudioOutputDevice(
                id = route.id,
                name = friendlyName,
                type = mappedType,
                isActive = true,
            )
        }.getOrNull()
    }

    private fun mapMediaRouteType(route: MediaRoute2Info): AudioOutputType {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            return when (route.type) {
                MediaRoute2Info.TYPE_BLUETOOTH_A2DP,
                MediaRoute2Info.TYPE_BLE_HEADSET,
                MediaRoute2Info.TYPE_HEARING_AID -> AudioOutputType.BLUETOOTH_HEADPHONES
                MediaRoute2Info.TYPE_WIRED_HEADPHONES,
                MediaRoute2Info.TYPE_WIRED_HEADSET -> AudioOutputType.WIRED_HEADPHONES
                MediaRoute2Info.TYPE_USB_HEADSET,
                MediaRoute2Info.TYPE_USB_DEVICE,
                MediaRoute2Info.TYPE_USB_ACCESSORY -> AudioOutputType.USB_AUDIO
                MediaRoute2Info.TYPE_BUILTIN_SPEAKER -> AudioOutputType.PHONE_SPEAKER
                else -> inferTypeFromAudioDevices(route.name?.toString().orEmpty())
            }
        }
        return inferTypeFromAudioDevices(route.name?.toString().orEmpty())
    }

    private fun inferTypeFromAudioDevices(routeName: String): AudioOutputType {
        val devices = queryAudioManagerOutputs()
        if (routeName.isNotBlank()) {
            val exact = devices.firstOrNull { it.name.equals(routeName, ignoreCase = true) }
            if (exact != null) return exact.type
        }
        if (routeName.contains("speaker", ignoreCase = true) ||
            routeName.contains("phone", ignoreCase = true) ||
            routeName.contains("głośnik", ignoreCase = true) ||
            routeName.contains("telefon", ignoreCase = true)
        ) {
            return AudioOutputType.PHONE_SPEAKER
        }
        return devices.firstOrNull { it.isExternal }?.type ?: AudioOutputType.PHONE_SPEAKER
    }

    private fun queryAudioManagerOutputs(): List<AudioOutputDevice> {
        val rawDevices = audioManager.getDevices(AudioManager.GET_DEVICES_OUTPUTS)
        val result = mutableListOf<AudioOutputDevice>()
        val seenKeys = hashSetOf<String>()

        for (info in rawDevices) {
            val outputType = mapAudioDeviceType(info.type) ?: continue
            val rawName = info.productName?.toString()?.trim().orEmpty()
            val name = when (outputType) {
                AudioOutputType.PHONE_SPEAKER -> "Głośnik telefonu"
                AudioOutputType.BLUETOOTH_HEADPHONES, AudioOutputType.BLUETOOTH_SPEAKER -> {
                    resolveBluetoothName(info, rawName)
                }
                AudioOutputType.WIRED_HEADPHONES -> {
                    if (rawName.isNotBlank() && !isPhoneModelName(rawName)) rawName else "Słuchawki przewodowe"
                }
                AudioOutputType.USB_AUDIO -> {
                    if (rawName.isNotBlank() && !isPhoneModelName(rawName)) rawName else "USB-C Audio"
                }
                AudioOutputType.OTHER -> rawName.ifBlank { "Urządzenie audio" }
            }

            val dedupeKey = "${outputType.name}|${name.lowercase()}"
            if (seenKeys.add(dedupeKey)) {
                result += AudioOutputDevice(
                    id = "audio_${info.id}",
                    name = name,
                    type = outputType,
                    isActive = false,
                )
            }
        }

        // Sort priority: Bluetooth first, then USB/Wired, then Phone Speaker
        return result.sortedBy {
            when (it.type) {
                AudioOutputType.BLUETOOTH_HEADPHONES -> 0
                AudioOutputType.BLUETOOTH_SPEAKER -> 1
                AudioOutputType.USB_AUDIO -> 2
                AudioOutputType.WIRED_HEADPHONES -> 3
                AudioOutputType.OTHER -> 4
                AudioOutputType.PHONE_SPEAKER -> 5
            }
        }
    }

    private fun pickBestFromAudioManager(devices: List<AudioOutputDevice>): AudioOutputDevice {
        return devices.firstOrNull()?.copy(isActive = true) ?: AudioOutputDevice(
            id = "speaker",
            name = "Głośnik telefonu",
            type = AudioOutputType.PHONE_SPEAKER,
            isActive = true,
        )
    }

    private fun mapAudioDeviceType(type: Int): AudioOutputType? {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            when (type) {
                AudioDeviceInfo.TYPE_BLE_HEADSET -> return AudioOutputType.BLUETOOTH_HEADPHONES
                AudioDeviceInfo.TYPE_BLE_SPEAKER -> return AudioOutputType.BLUETOOTH_SPEAKER
            }
        }
        return when (type) {
            AudioDeviceInfo.TYPE_BLUETOOTH_A2DP,
            AudioDeviceInfo.TYPE_HEARING_AID -> AudioOutputType.BLUETOOTH_HEADPHONES
            AudioDeviceInfo.TYPE_WIRED_HEADPHONES,
            AudioDeviceInfo.TYPE_WIRED_HEADSET -> AudioOutputType.WIRED_HEADPHONES
            AudioDeviceInfo.TYPE_USB_HEADSET,
            AudioDeviceInfo.TYPE_USB_DEVICE -> AudioOutputType.USB_AUDIO
            AudioDeviceInfo.TYPE_BUILTIN_SPEAKER -> AudioOutputType.PHONE_SPEAKER
            else -> null
        }
    }

    private fun resolveBluetoothName(info: AudioDeviceInfo, productName: String): String {
        if (productName.isNotBlank() && !isGenericName(productName) && !isPhoneModelName(productName)) {
            return productName
        }

        // Optional enrichment if BLUETOOTH_CONNECT is granted
        val hasBtPermission = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.BLUETOOTH_CONNECT,
            ) == PackageManager.PERMISSION_GRANTED
        } else {
            true
        }

        if (hasBtPermission) {
            val alias = runCatching {
                val btManager = context.getSystemService(Context.BLUETOOTH_SERVICE) as? BluetoothManager
                val adapter = btManager?.adapter
                val addr = info.address
                val device = adapter?.bondedDevices?.firstOrNull {
                    !addr.isNullOrBlank() && it.address.equals(addr, ignoreCase = true)
                }
                if (device != null) {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                        device.alias?.takeIf { it.isNotBlank() } ?: device.name
                    } else {
                        device.name
                    }
                } else {
                    val a2dpState = adapter?.getProfileConnectionState(BluetoothProfile.A2DP)
                    if (a2dpState == BluetoothProfile.STATE_CONNECTED) {
                        adapter.bondedDevices?.firstOrNull()?.name
                    } else {
                        null
                    }
                }
            }.getOrNull()
            if (!alias.isNullOrBlank()) return alias
        }

        return productName.ifBlank { "Słuchawki Bluetooth" }
    }

    private fun isGenericName(name: String): Boolean {
        val lower = name.lowercase()
        return lower.isBlank() || lower == "bluetooth" || lower == "headset" || lower == "audio"
    }

    private fun isPhoneModelName(name: String): Boolean {
        return name.equals(Build.MODEL, ignoreCase = true) ||
            name.equals(Build.DEVICE, ignoreCase = true) ||
            name.equals("${Build.MANUFACTURER} ${Build.MODEL}", ignoreCase = true)
    }
}
