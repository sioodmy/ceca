# Ceca

Minimalist desktop music player & library manager built around **`ceca.db`** — designed as the native Linux desktop companion to [Ceca Player (Android)](android/README.md).

## Architecture

- **`cecad` (`daemon/`)** — Lightweight native Go background daemon:
  - Gapless Opus playback via headless `mpv` JSON IPC (`--gapless-audio=yes`)
  - Native Linux **MPRIS2** on D-Bus (`org.mpris.MediaPlayer2.ceca`) — media keys, `playerctl`, Waybar & Hyprlock keep working after closing the window
  - Live **PipeWire / Bluetooth** audio output monitoring & switching (`wpctl`)
  - 100% compatible **`ceca.db`** SQLite format (`artists`, `albums`, `tracks`) with Syncthing-friendly rollback journal (`DELETE`)
  - Full library management: Opus transcoding (`ffmpeg`), lossless Vorbis tag editing, single releases (`<Artist> Singles`, `is_singles = 1`), album cover normalization + dynamic palette extraction, two-phase collision-free track reordering
  - Background import pipeline: local files & folders, `.zip` archives (zip-slip safe), `.torrent` & `magnet:` downloads (`transmission-cli` with automatic stop on 100%), YouTube / SoundCloud / Bandcamp / any **`yt-dlp`** URL, staging review in `new/`
  - Synced lyrics engine: Ceca `.yaml` (including legacy `11.52s` suffix & LRC), **lrcdb (LRCLIB)** multi-candidate search, and Cyrillic → Latin transliteration
- **`ceca` (`desktop/` + `web/`)** — Thin native **GTK4 + WebKitGTK 6.0** Wayland client wrapping a handcrafted Material 3 Expressive React UI:
  - Closing the window exits the GUI process completely (`0 MB` GUI RAM) while `cecad` continues playing in the background
  - Native `GtkFileDialog` & `GtkDropTarget` for zero-copy local file/folder drag-and-drop
  - Studio-grade **Synced Lyrics Editor** with decoded Web Audio waveform timeline, playback speed (`0.5×–1.25×`), live **Tap-to-Sync** mode with reaction offset compensation, fine `±100 ms` nudge, global offset shift, raw LRC/text paste, undo/redo, and multi-result LRCLIB preview picker

## Library Format

```text
~/Music
├── ceca.db                     # SQLite index (artists, albums, tracks)
├── new/                        # Staging area for metadata review before Opus transcoding
└── [Artist Name]/
    ├── [Artist Name] Singles/  # Virtual album for single releases (is_singles = 1)
    │   ├── 01 - [Title].opus
    │   ├── 01 - [Title].yaml
    │   └── cover.jpg
    └── [Album Title]/
        ├── 01 - [Title].opus
        ├── 01 - [Title].yaml
        └── cover.jpg
```

## Build & Run (Nix)

```bash
# Build both `ceca` (desktop app) and `cecad` (background daemon)
nix build

# Launch desktop app (automatically starts `cecad` detached in background)
./result/bin/ceca

# CLI remote control (great for Hyprland keybinds)
ceca toggle | play | pause | next | prev | status | quit

# Run daemon in foreground (or install share/systemd/user/cecad.service)
ceca daemon --library ~/Music
```

## Local Development

```bash
nix develop
make all
./build/ceca
```

## Keyboard Shortcuts

- `Space` — Play / Pause
- `←` / `→` — Seek `-5s` / `+5s` (`Shift + ←/→` Previous / Next track)
- `↑` / `↓` — Volume `+5%` / `-5%` (`M` Mute)
- `L` — Toggle Synced Lyrics in Now Playing
- `E` — Open Synced Lyrics Studio for current track
- `Ctrl+K` or `/` — Instant Search
- `Esc` — Close overlay / Back
