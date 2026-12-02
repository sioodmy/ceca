import type {
  AlbumWithTracks,
  AppSettings,
  AudioMeta,
  AudioOutputState,
  ImportJob,
  LibraryResponse,
  LrclibCandidate,
  PlaybackState,
  StagedFile,
  SyncedLyrics,
  Track,
} from "../types";

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      ...(init?.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
      ...(init?.headers ?? {}),
    },
  });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const data = (await res.json()) as { error?: string };
      if (data.error) msg = data.error;
    } catch {
      // ignore non-json error body
    }
    throw new Error(msg);
  }
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

export function coverUrl(coverPath: string | null | undefined, cacheBust?: number): string | null {
  if (!coverPath) return null;
  const encoded = coverPath
    .split("/")
    .map((s) => encodeURIComponent(s))
    .join("/");
  return cacheBust ? `/api/cover/${encoded}?v=${cacheBust}` : `/api/cover/${encoded}`;
}

export function trackStreamUrl(trackId: number): string {
  return `/api/tracks/${trackId}/stream`;
}

export function stagedCoverUrl(filename: string, cacheBust?: number): string {
  const q = new URLSearchParams({ filename });
  if (cacheBust) q.set("v", String(cacheBust));
  return `/api/staged/cover?${q.toString()}`;
}

export const api = {
  // Library
  getLibrary: () => req<LibraryResponse>("/api/library"),
  refreshLibrary: () => req<{ removed: number }>("/api/library/refresh", { method: "POST" }),
  rebuildLibrary: () => req<{ status: string }>("/api/library/rebuild", { method: "POST" }),

  // Albums
  getAlbum: (id: number) => req<AlbumWithTracks>(`/api/albums/${id}`),
  updateAlbum: (
    id: number,
    payload: { title?: string; artist?: string; year?: number | null; is_singles?: boolean },
  ) => req<AlbumWithTracks>(`/api/albums/${id}`, { method: "PUT", body: JSON.stringify(payload) }),
  deleteAlbum: (id: number) => req<void>(`/api/albums/${id}`, { method: "DELETE" }),
  uploadAlbumCoverFile: (id: number, file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    return req<AlbumWithTracks>(`/api/albums/${id}/cover`, { method: "PUT", body: fd });
  },
  uploadAlbumCoverPath: (id: number, path: string) =>
    req<AlbumWithTracks>(`/api/albums/${id}/cover`, {
      method: "PUT",
      body: JSON.stringify({ path }),
    }),
  reorderAlbum: (id: number, tracks: { id: number; track_number: number }[]) =>
    req<AlbumWithTracks>(`/api/albums/${id}/reorder`, {
      method: "POST",
      body: JSON.stringify({ tracks }),
    }),

  // Tracks
  getTrack: (id: number) => req<Track>(`/api/tracks/${id}`),
  updateTrack: (
    id: number,
    payload: {
      title?: string;
      artist?: string;
      album?: string;
      is_single?: boolean;
      track_number?: number | null;
      disc_number?: number | null;
      year?: number | null;
    },
  ) => req<Track>(`/api/tracks/${id}`, { method: "PUT", body: JSON.stringify(payload) }),
  deleteTrack: (id: number) => req<void>(`/api/tracks/${id}`, { method: "DELETE" }),

  // Lyrics
  getLyrics: (trackId: number) => req<SyncedLyrics>(`/api/tracks/${trackId}/lyrics`),
  saveLyrics: (trackId: number, lyrics: SyncedLyrics) =>
    req<SyncedLyrics>(`/api/tracks/${trackId}/lyrics`, {
      method: "PUT",
      body: JSON.stringify(lyrics),
    }),
  deleteLyrics: (trackId: number) =>
    req<void>(`/api/tracks/${trackId}/lyrics`, { method: "DELETE" }),
  searchLrclib: (
    trackId: number,
    query: { title: string; artist: string; album: string; duration?: number | null },
  ) =>
    req<{ candidates: LrclibCandidate[] }>(`/api/tracks/${trackId}/lyrics/search`, {
      method: "POST",
      body: JSON.stringify(query),
    }),
  refetchLyrics: (
    trackId: number,
    query: { title: string; artist: string; album: string; duration?: number | null },
  ) =>
    req<SyncedLyrics>(`/api/tracks/${trackId}/lyrics/refetch`, {
      method: "POST",
      body: JSON.stringify(query),
    }),

  // Playback
  getPlayback: () => req<PlaybackState>("/api/playback"),
  playAlbum: (albumId: number, startIndex = 0, shuffle = false) =>
    req<PlaybackState>("/api/playback/play-album", {
      method: "POST",
      body: JSON.stringify({ album_id: albumId, start_index: startIndex, shuffle }),
    }),
  playTrack: (trackId: number) =>
    req<PlaybackState>("/api/playback/play-track", {
      method: "POST",
      body: JSON.stringify({ track_id: trackId }),
    }),
  togglePlay: () => req<PlaybackState>("/api/playback/toggle", { method: "POST" }),
  play: () => req<PlaybackState>("/api/playback/play", { method: "POST" }),
  pause: () => req<PlaybackState>("/api/playback/pause", { method: "POST" }),
  next: () => req<PlaybackState>("/api/playback/next", { method: "POST" }),
  prev: () => req<PlaybackState>("/api/playback/prev", { method: "POST" }),
  seek: (positionMs: number) =>
    req<PlaybackState>("/api/playback/seek", {
      method: "POST",
      body: JSON.stringify({ position_ms: Math.round(positionMs) }),
    }),
  setVolume: (volume: number) =>
    req<PlaybackState>("/api/playback/volume", {
      method: "POST",
      body: JSON.stringify({ volume }),
    }),
  toggleMute: () => req<PlaybackState>("/api/playback/mute", { method: "POST" }),
  toggleShuffle: () => req<PlaybackState>("/api/playback/shuffle", { method: "POST" }),
  cycleRepeat: () => req<PlaybackState>("/api/playback/repeat", { method: "POST" }),
  queueJump: (index: number) =>
    req<PlaybackState>("/api/playback/queue/jump", {
      method: "POST",
      body: JSON.stringify({ index }),
    }),
  queueAdd: (trackId: number) =>
    req<PlaybackState>("/api/playback/queue/add", {
      method: "POST",
      body: JSON.stringify({ track_id: trackId }),
    }),
  queueNext: (trackId: number) =>
    req<PlaybackState>("/api/playback/queue/next", {
      method: "POST",
      body: JSON.stringify({ track_id: trackId }),
    }),
  queueRemove: (index: number) =>
    req<PlaybackState>(`/api/playback/queue/${index}`, { method: "DELETE" }),

  // Audio outputs
  getOutputs: () => req<AudioOutputState>("/api/outputs"),
  selectOutput: (id: string) =>
    req<AudioOutputState>("/api/outputs/select", {
      method: "POST",
      body: JSON.stringify({ id }),
    }),

  // Import & Staging
  getJobs: () => req<ImportJob[]>("/api/jobs"),
  cancelJob: (id: string) => req<void>(`/api/jobs/${id}`, { method: "DELETE" }),
  clearFinishedJobs: () => req<ImportJob[]>("/api/jobs/clear", { method: "POST" }),
  importPaths: (paths: string[]) =>
    req<{ jobs: ImportJob[] }>("/api/import/paths", {
      method: "POST",
      body: JSON.stringify({ paths }),
    }),
  importUpload: (files: File[]) => {
    const fd = new FormData();
    for (const f of files) {
      const rel = (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name;
      fd.append("files", f, rel);
    }
    return req<{ uploaded: number; jobs: ImportJob[] }>("/api/import/upload", {
      method: "POST",
      body: fd,
    });
  },
  importURL: (url: string) =>
    req<ImportJob>("/api/import/url", {
      method: "POST",
      body: JSON.stringify({ url }),
    }),
  importTorrent: (source: string) =>
    req<ImportJob>("/api/import/torrent", {
      method: "POST",
      body: JSON.stringify({ source }),
    }),
  listStaged: () => req<StagedFile[]>("/api/staged"),
  updateStagedFile: (filename: string, meta: AudioMeta, isSingle: boolean) =>
    req<void>("/api/staged/file", {
      method: "PUT",
      body: JSON.stringify({ filename, meta, is_single: isSingle }),
    }),
  batchUpdateStaged: (payload: {
    filenames: string[];
    artist?: string;
    album?: string;
    year?: number | null;
    is_single?: boolean;
    auto_number?: boolean;
  }) =>
    req<void>("/api/staged/batch", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteStagedFile: (filename: string) =>
    req<void>(`/api/staged/file?filename=${encodeURIComponent(filename)}`, { method: "DELETE" }),
  processStaged: () => req<ImportJob>("/api/staged/process", { method: "POST" }),

  // Settings & Daemon
  getSettings: () => req<AppSettings>("/api/settings"),
  updateSettings: (settings: AppSettings) =>
    req<AppSettings>("/api/settings", {
      method: "PUT",
      body: JSON.stringify(settings),
    }),
  quitDaemon: () => req<void>("/api/daemon/quit", { method: "POST" }),
};

export interface DaemonWSHandlers {
  onPlayback: (st: PlaybackState) => void;
  onPosition: (pos: { position_ms: number; duration_ms: number; is_playing: boolean }) => void;
  onOutputs: (st: AudioOutputState) => void;
  onJobs: (jobs: ImportJob[]) => void;
  onLibraryChanged: () => void;
  onStagedChanged: () => void;
  onLyricsChanged: (trackId: number) => void;
  onConnectionChange?: (connected: boolean) => void;
}

export function connectDaemonWS(handlers: DaemonWSHandlers): () => void {
  let ws: WebSocket | null = null;
  let closed = false;
  let retryTimer: number | null = null;

  const connect = () => {
    if (closed) return;
    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const url = `${proto}//${window.location.host}/api/ws`;
    ws = new WebSocket(url);

    ws.onopen = () => {
      handlers.onConnectionChange?.(true);
    };

    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data) as { type: string; payload: unknown };
        switch (msg.type) {
          case "playback":
            handlers.onPlayback(msg.payload as PlaybackState);
            break;
          case "position":
            handlers.onPosition(
              msg.payload as { position_ms: number; duration_ms: number; is_playing: boolean },
            );
            break;
          case "outputs":
            handlers.onOutputs(msg.payload as AudioOutputState);
            break;
          case "jobs":
            handlers.onJobs(msg.payload as ImportJob[]);
            break;
          case "library_changed":
            handlers.onLibraryChanged();
            break;
          case "staged_changed":
            handlers.onStagedChanged();
            break;
          case "lyrics_changed": {
            const p = msg.payload as { track_id?: number };
            if (p?.track_id) handlers.onLyricsChanged(p.track_id);
            break;
          }
        }
      } catch {
        // ignore malformed frames
      }
    };

    ws.onclose = () => {
      handlers.onConnectionChange?.(false);
      if (!closed) {
        retryTimer = window.setTimeout(connect, 1200);
      }
    };

    ws.onerror = () => {
      ws?.close();
    };
  };

  connect();

  return () => {
    closed = true;
    if (retryTimer !== null) window.clearTimeout(retryTimer);
    ws?.close();
  };
}
