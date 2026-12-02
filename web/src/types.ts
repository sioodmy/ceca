export interface AlbumAccent {
  seed: string;
  secondary: string;
}

export interface Album {
  id: number;
  artist_id: number;
  artist_name: string;
  title: string;
  is_singles: boolean;
  cover_path: string | null;
  year: number | null;
  track_count: number;
  total_duration_secs: number;
  accent?: AlbumAccent | null;
}

export interface Track {
  id: number;
  album_id: number;
  artist_id?: number;
  artist_name: string;
  album_title: string;
  is_singles: boolean;
  cover_path: string | null;
  year: number | null;
  title: string;
  track_number: number | null;
  disc_number: number;
  duration_secs: number | null;
  file_path: string;
  lyrics_path: string | null;
  has_lyrics: boolean;
}

export interface AlbumWithTracks {
  album: Album;
  tracks: Track[];
}

export interface LibraryStats {
  total_artists: number;
  total_albums: number;
  total_tracks: number;
  total_duration_secs: number;
}

export interface LibraryResponse {
  albums: AlbumWithTracks[];
  stats: LibraryStats;
  library_dir: string;
}

export type RepeatMode = "off" | "all" | "one";
export type AlbumSortOrder = "recent" | "title" | "artist" | "year";

export interface PlaybackState {
  current_track: Track | null;
  queue: Track[];
  current_index: number;
  is_playing: boolean;
  position_ms: number;
  duration_ms: number;
  volume: number;
  muted: boolean;
  shuffle: boolean;
  repeat: RepeatMode;
  has_next: boolean;
  has_previous: boolean;
  playback_version: number;
}

export type AudioOutputType =
  | "bluetooth_headphones"
  | "bluetooth_speaker"
  | "wired_headphones"
  | "usb_audio"
  | "speakers"
  | "other";

export interface AudioOutputDevice {
  id: string;
  name: string;
  type: AudioOutputType;
  codec?: string;
  is_active: boolean;
  is_bluetooth: boolean;
  is_external: boolean;
}

export interface AudioOutputState {
  active_device: AudioOutputDevice;
  available_devices: AudioOutputDevice[];
}

export interface LyricsLine {
  time: number;
  text: string;
  transliteration?: string;
}

export interface SyncedLyrics {
  lines: LyricsLine[];
}

export interface LrclibCandidate {
  id: number;
  track_name: string;
  artist_name: string;
  album_name: string;
  duration: number;
  instrumental: boolean;
  has_synced: boolean;
  has_plain: boolean;
  synced_lines?: LyricsLine[];
  plain_lines?: string[];
  duration_delta?: number | null;
}

export interface AudioMeta {
  title: string;
  artist: string;
  album: string;
  album_artist: string;
  track_number: number | null;
  disc_number: number | null;
  year: number | null;
  duration_secs: number | null;
  has_cover: boolean;
}

export interface StagedFile {
  filename: string;
  size: number;
  is_single: boolean;
  meta: AudioMeta;
}

export type JobKind = "yt-dlp" | "torrent" | "local" | "process";
export type JobStatus = "running" | "completed" | "failed" | "cancelled";

export interface ImportJob {
  id: string;
  kind: JobKind;
  title: string;
  status: JobStatus;
  progress: number;
  detail: string;
  speed?: string;
  error?: string;
  errors?: string[];
  processed?: number;
  failed?: number;
  total?: number;
  created_at: number;
  completed_at?: number;
}

export interface AppSettings {
  library_dir: string;
  bitrate: number;
  auto_fetch_lyrics: boolean;
  theme: "system" | "dark" | "light";
  port: number;
}

export interface SearchResults {
  query: string;
  albums: AlbumWithTracks[];
  tracks: Track[];
}

// Native GTK4 + WebKitGTK 6.0 bridge injected by desktop/src/main.c
export interface CecaDesktopBridge {
  isNative: boolean;
  pickFolder: () => Promise<string | null>;
  pickFiles: (mode: "audio" | "image" | "torrent") => Promise<string[]>;
  setWindowTheme: (dark: boolean) => void;
  closeWindow: () => void;
}

declare global {
  interface Window {
    cecaDesktop?: CecaDesktopBridge;
    __cecaOnNativeDrop?: (paths: string[]) => void;
  }
}
