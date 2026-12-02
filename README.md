# Ceca

Minimalist music player and library manager built around a shared `ceca.db` SQLite library, with a native Android client and a Linux desktop client + background daemon.

## Android

Offline-first Material 3 player written in Kotlin and Jetpack Compose (`android/`). Reads `ceca.db`, Opus audio, album covers, and `.yaml` synced lyrics directly from storage or SAF without MediaStore or network permissions.

<a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium%3A%2F%2Fadd%2Fhttps%3A%2F%2Fgithub.com%2Fsioodmy%2Fceca">
  <img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Get it on Obtainium" height="54">
</a>

Or download the signed APK directly from [Releases](https://github.com/sioodmy/ceca/releases/latest).

### Build Android locally

```bash
cd android
./gradlew assembleDebug
```

On NixOS (when Maven's `aapt2` isn't patched for NixOS):

```bash
./gradlew assembleDebug \
  -Pandroid.aapt2FromMavenOverride="$ANDROID_HOME/build-tools/36.0.0/aapt2"
```

## Linux Desktop & Daemon

- `cecad` (`daemon/`): Go daemon handling gapless `mpv` Opus playback, MPRIS2 on D-Bus (`org.mpris.MediaPlayer2.ceca`), PipeWire audio output switching (`wpctl`), Opus transcoding (`ffmpeg`), Vorbis tagging, `.zip` / `.torrent` / `magnet:` / `yt-dlp` imports, and synced lyrics lookup/transliteration.
- `ceca` (`desktop/` + `web/`): GTK4 + WebKitGTK 6.0 window around the React UI. Closing the window exits the GUI process while `cecad` keeps playing.

### Build & Run (Nix)

```bash
nix build
./result/bin/ceca
```

Run the daemon in the foreground or control playback from the CLI:

```bash
ceca daemon --library ~/Music
ceca toggle | play | pause | next | prev | stop | status | quit
```

### Local Development

```bash
nix develop
make all
./build/ceca
```

### Keyboard Shortcuts

- `Space` — Play / Pause
- `←` / `→` — Seek `-5s` / `+5s` (`Shift + ←/→` for previous / next track)
- `↑` / `↓` — Volume `+5%` / `-5%` (`M` to mute)
- `L` — Toggle synced lyrics
- `E` — Open synced lyrics editor
- `Ctrl+K` or `/` — Search
- `Esc` — Close overlay / go back

## Library Layout

```text
~/Music
├── ceca.db                     # SQLite index (artists, albums, tracks)
├── new/                        # Staging area before Opus transcoding
└── [Artist Name]/
    ├── [Artist Name] Singles/  # Virtual album for singles (is_singles = 1)
    │   ├── 01 - [Title].opus
    │   ├── 01 - [Title].yaml
    │   └── cover.jpg
    └── [Album Title]/
        ├── 01 - [Title].opus
        ├── 01 - [Title].yaml
        └── cover.jpg
```
