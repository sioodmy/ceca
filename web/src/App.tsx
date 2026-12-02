import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, connectDaemonWS } from "./api/client";
import type {
  AlbumSortOrder,
  AlbumWithTracks,
  AppSettings,
  AudioOutputState,
  ImportJob,
  LibraryStats,
  PlaybackState,
  StagedFile,
  SyncedLyrics,
  Track,
} from "./types";
import { MiniPlayerBar } from "./components/MiniPlayerBar";
import { IconUpload } from "./components/Icons";
import { AlbumListView } from "./views/AlbumListView";
import { AlbumDetailView } from "./views/AlbumDetailView";
import { NowPlayingView } from "./views/NowPlayingView";
import { SearchOverlay } from "./views/SearchOverlay";
import { LyricsEditorView } from "./views/LyricsEditorView";
import { ImportView } from "./views/ImportView";
import { TagEditorModal } from "./views/TagEditorModal";
import { SettingsModal } from "./views/SettingsModal";

type ActiveView =
  | { kind: "albums" }
  | { kind: "album"; albumId: number }
  | { kind: "search" }
  | { kind: "import" };

const EMPTY_PLAYBACK: PlaybackState = {
  current_track: null,
  queue: [],
  current_index: -1,
  is_playing: false,
  position_ms: 0,
  duration_ms: 0,
  volume: 85,
  muted: false,
  shuffle: false,
  repeat: "off",
  has_next: false,
  has_previous: false,
  playback_version: 0,
};

const EMPTY_OUTPUTS: AudioOutputState = {
  active_device: {
    id: "default",
    name: "Głośniki",
    type: "speakers",
    is_active: true,
    is_bluetooth: false,
    is_external: false,
  },
  available_devices: [],
};

export const App: React.FC = () => {
  const [albums, setAlbums] = useState<AlbumWithTracks[]>([]);
  const [stats, setStats] = useState<LibraryStats | null>(null);
  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [sortOrder, setSortOrder] = useState<AlbumSortOrder>("recent");
  const [coverCacheBust, setCoverCacheBust] = useState<number>(1);

  const [view, setView] = useState<ActiveView>({ kind: "albums" });
  const [searchQuery, setSearchQuery] = useState("");
  const [isPlayerExpanded, setIsPlayerExpanded] = useState(false);
  const [isLyricsOpen, setIsLyricsOpen] = useState(false);

  const [playback, setPlayback] = useState<PlaybackState>(EMPTY_PLAYBACK);
  const [positionMs, setPositionMs] = useState(0);
  const [currentLyrics, setCurrentLyrics] = useState<SyncedLyrics>({ lines: [] });
  const [outputs, setOutputs] = useState<AudioOutputState>(EMPTY_OUTPUTS);
  const [jobs, setJobs] = useState<ImportJob[]>([]);
  const [stagedFiles, setStagedFiles] = useState<StagedFile[]>([]);
  const [connected, setConnected] = useState(true);

  // Modals / Overlays
  const [lyricsEditorTrack, setLyricsEditorTrack] = useState<Track | null>(null);
  const [tagEditor, setTagEditor] = useState<
    { mode: "track"; track: Track } | { mode: "album"; entry: AlbumWithTracks } | null
  >(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [toastMsg, setToastMsg] = useState<string | null>(null);
  const [globalDragOver, setGlobalDragOver] = useState(false);

  const toastTimerRef = useRef<number | null>(null);
  const currentTrackIdRef = useRef<number | null>(null);
  const playbackAnchorRef = useRef<{ posMs: number; atPerf: number; playing: boolean }>({
    posMs: 0,
    atPerf: performance.now(),
    playing: false,
  });

  // System dark-mode media query
  const [systemDark, setSystemDark] = useState(
    () => window.matchMedia?.("(prefers-color-scheme: dark)").matches ?? true,
  );
  useEffect(() => {
    const mq = window.matchMedia?.("(prefers-color-scheme: dark)");
    if (!mq) return;
    const handler = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    mq.addEventListener("change", handler);
    return () => mq.removeEventListener("change", handler);
  }, []);

  const isDark = useMemo(() => {
    const pref = settings?.theme ?? "dark";
    if (pref === "system") return systemDark;
    return pref === "dark";
  }, [settings?.theme, systemDark]);

  useEffect(() => {
    document.documentElement.dataset.theme = isDark ? "dark" : "light";
    window.cecaDesktop?.setWindowTheme(isDark);
  }, [isDark]);

  const notify = useCallback((msg: string) => {
    setToastMsg(msg);
    if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => setToastMsg(null), 3200);
  }, []);

  const loadLibrary = useCallback(async () => {
    try {
      const data = await api.getLibrary();
      setAlbums(data.albums ?? []);
      setStats(data.stats);
      setCoverCacheBust((n) => n + 1);
    } catch (err) {
      notify(`Błąd ładowania biblioteki: ${(err as Error).message}`);
    }
  }, [notify]);

  const loadStaged = useCallback(async () => {
    try {
      const files = await api.listStaged();
      setStagedFiles(files ?? []);
    } catch {
      // ignore
    }
  }, []);

  const loadTrackLyrics = useCallback(async (trackId: number) => {
    try {
      const data = await api.getLyrics(trackId);
      if (currentTrackIdRef.current === trackId) {
        setCurrentLyrics(data ?? { lines: [] });
      }
    } catch {
      if (currentTrackIdRef.current === trackId) {
        setCurrentLyrics({ lines: [] });
      }
    }
  }, []);

  // Initial load + WebSocket subscription
  useEffect(() => {
    void loadLibrary();
    void loadStaged();
    api.getSettings().then(setSettings).catch(() => {});
    api.getPlayback().then((st) => {
      setPlayback(st);
      setPositionMs(st.position_ms);
      playbackAnchorRef.current = {
        posMs: st.position_ms,
        atPerf: performance.now(),
        playing: st.is_playing,
      };
    }).catch(() => {});
    api.getOutputs().then(setOutputs).catch(() => {});
    api.getJobs().then(setJobs).catch(() => {});

    const disconnect = connectDaemonWS({
      onPlayback: (st) => {
        setPlayback(st);
        setPositionMs(st.position_ms);
        playbackAnchorRef.current = {
          posMs: st.position_ms,
          atPerf: performance.now(),
          playing: st.is_playing,
        };
      },
      onPosition: (pos) => {
        setPositionMs(pos.position_ms);
        playbackAnchorRef.current = {
          posMs: pos.position_ms,
          atPerf: performance.now(),
          playing: pos.is_playing,
        };
      },
      onOutputs: setOutputs,
      onJobs: setJobs,
      onLibraryChanged: () => {
        void loadLibrary();
      },
      onStagedChanged: () => {
        void loadStaged();
      },
      onLyricsChanged: (trackId) => {
        if (currentTrackIdRef.current === trackId) {
          void loadTrackLyrics(trackId);
        }
      },
      onConnectionChange: setConnected,
    });

    return disconnect;
  }, [loadLibrary, loadStaged, loadTrackLyrics]);

  // Smooth local position interpolation while playing (drives WavySeekBar & SyncedLyrics at 30fps without IPC spam)
  useEffect(() => {
    if (!playback.is_playing) return;
    const interval = window.setInterval(() => {
      const a = playbackAnchorRef.current;
      if (!a.playing) return;
      const elapsed = performance.now() - a.atPerf;
      const next = Math.min(playback.duration_ms || 1e12, a.posMs + elapsed);
      setPositionMs(next);
    }, 66);
    return () => window.clearInterval(interval);
  }, [playback.is_playing, playback.duration_ms]);

  // Load lyrics whenever current track changes
  const currentTrackId = playback.current_track?.id ?? null;
  useEffect(() => {
    currentTrackIdRef.current = currentTrackId;
    if (currentTrackId === null) {
      setCurrentLyrics({ lines: [] });
      return;
    }
    void loadTrackLyrics(currentTrackId);
  }, [currentTrackId, loadTrackLyrics]);

  // Native GTK4 drag-and-drop bridge
  useEffect(() => {
    window.__cecaOnNativeDrop = async (paths: string[]) => {
      if (!paths || paths.length === 0) return;
      setView({ kind: "import" });
      setIsPlayerExpanded(false);
      try {
        await api.importPaths(paths);
        notify(`Zaimportowano ${paths.length} elementów do poczekalni`);
      } catch (err) {
        notify(`Błąd importu: ${(err as Error).message}`);
      }
    };
    return () => {
      delete window.__cecaOnNativeDrop;
    };
  }, [notify]);

  // Global browser drag-and-drop fallback (non-native mode)
  useEffect(() => {
    if (window.cecaDesktop?.isNative) return;
    let dragDepth = 0;
    const onDragEnter = (e: DragEvent) => {
      if (!e.dataTransfer?.types?.includes("Files")) return;
      e.preventDefault();
      dragDepth++;
      setGlobalDragOver(true);
    };
    const onDragLeave = (e: DragEvent) => {
      e.preventDefault();
      dragDepth = Math.max(0, dragDepth - 1);
      if (dragDepth === 0) setGlobalDragOver(false);
    };
    const onDragOver = (e: DragEvent) => {
      if (e.dataTransfer?.types?.includes("Files")) e.preventDefault();
    };
    const onDrop = async (e: DragEvent) => {
      e.preventDefault();
      dragDepth = 0;
      setGlobalDragOver(false);
      const files = Array.from(e.dataTransfer?.files ?? []);
      if (files.length === 0) return;
      setView({ kind: "import" });
      setIsPlayerExpanded(false);
      try {
        await api.importUpload(files);
        await loadStaged();
        notify(`Przesłano ${files.length} plików do poczekalni`);
      } catch (err) {
        notify(`Błąd importu: ${(err as Error).message}`);
      }
    };
    window.addEventListener("dragenter", onDragEnter);
    window.addEventListener("dragleave", onDragLeave);
    window.addEventListener("dragover", onDragOver);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragenter", onDragEnter);
      window.removeEventListener("dragleave", onDragLeave);
      window.removeEventListener("dragover", onDragOver);
      window.removeEventListener("drop", onDrop);
    };
  }, [loadStaged, notify]);

  // Global desktop keyboard shortcuts
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      // Lyrics editor handles its own shortcuts exclusively
      if (lyricsEditorTrack) return;

      const target = e.target as HTMLElement | null;
      const inInput =
        target?.tagName === "INPUT" ||
        target?.tagName === "TEXTAREA" ||
        target?.tagName === "SELECT" ||
        target?.isContentEditable;

      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setIsPlayerExpanded(false);
        setView({ kind: "search" });
        return;
      }

      if (e.key === "Escape") {
        if (tagEditor) {
          setTagEditor(null);
        } else if (settingsOpen) {
          setSettingsOpen(false);
        } else if (isPlayerExpanded) {
          setIsPlayerExpanded(false);
        } else if (view.kind !== "albums") {
          setView({ kind: "albums" });
        }
        return;
      }

      if (inInput || tagEditor || settingsOpen) return;

      if (e.key === "/") {
        e.preventDefault();
        setIsPlayerExpanded(false);
        setView({ kind: "search" });
      } else if (e.code === "Space" && playback.current_track) {
        e.preventDefault();
        void api.togglePlay();
      } else if (e.code === "ArrowRight" && playback.current_track) {
        e.preventDefault();
        if (e.shiftKey) void api.next();
        else void api.seek(positionMs + 5000);
      } else if (e.code === "ArrowLeft" && playback.current_track) {
        e.preventDefault();
        if (e.shiftKey) void api.prev();
        else void api.seek(Math.max(0, positionMs - 5000));
      } else if (e.code === "ArrowUp") {
        e.preventDefault();
        void api.setVolume(Math.min(100, playback.volume + 5));
      } else if (e.code === "ArrowDown") {
        e.preventDefault();
        void api.setVolume(Math.max(0, playback.volume - 5));
      } else if (e.key.toLowerCase() === "m") {
        e.preventDefault();
        void api.toggleMute();
      } else if (e.key.toLowerCase() === "l" && playback.current_track) {
        e.preventDefault();
        if (!isPlayerExpanded) {
          setIsPlayerExpanded(true);
          setIsLyricsOpen(true);
        } else {
          setIsLyricsOpen((v) => !v);
        }
      } else if (e.key.toLowerCase() === "e" && playback.current_track) {
        e.preventDefault();
        setLyricsEditorTrack(playback.current_track);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    lyricsEditorTrack,
    tagEditor,
    settingsOpen,
    isPlayerExpanded,
    view.kind,
    playback.current_track,
    playback.volume,
    positionMs,
  ]);

  const sortedAlbums = useMemo(() => {
    const copy = [...albums];
    switch (sortOrder) {
      case "recent":
        copy.sort((a, b) => b.album.id - a.album.id);
        break;
      case "title":
        copy.sort((a, b) => a.album.title.localeCompare(b.album.title, "pl"));
        break;
      case "artist":
        copy.sort(
          (a, b) =>
            a.album.artist_name.localeCompare(b.album.artist_name, "pl") ||
            (b.album.year ?? 0) - (a.album.year ?? 0) ||
            a.album.title.localeCompare(b.album.title, "pl"),
        );
        break;
      case "year":
        copy.sort(
          (a, b) =>
            (b.album.year ?? -1) - (a.album.year ?? -1) ||
            a.album.title.localeCompare(b.album.title, "pl"),
        );
        break;
    }
    return copy;
  }, [albums, sortOrder]);

  const selectedAlbum = useMemo(() => {
    if (view.kind !== "album") return null;
    return albums.find((a) => a.album.id === view.albumId) ?? null;
  }, [albums, view]);

  const playingAlbumAccent = useMemo(() => {
    const albumId = playback.current_track?.album_id;
    if (!albumId) return null;
    return albums.find((a) => a.album.id === albumId)?.album.accent ?? null;
  }, [albums, playback.current_track?.album_id]);

  const activeJobsCount = useMemo(
    () => jobs.filter((j) => j.status === "running").length,
    [jobs],
  );

  const hasMiniPlayer = Boolean(playback.current_track) && !isPlayerExpanded && !lyricsEditorTrack;

  const handleDeleteAlbum = async (entry: AlbumWithTracks) => {
    if (
      !window.confirm(
        `Na pewno trwale usunąć album „${entry.album.title}” i wszystkie jego utwory z dysku?`,
      )
    ) {
      return;
    }
    try {
      await api.deleteAlbum(entry.album.id);
      setView({ kind: "albums" });
      await loadLibrary();
      notify("Usunięto album");
    } catch (err) {
      notify(`Błąd usuwania: ${(err as Error).message}`);
    }
  };

  const handleDeleteTrack = async (track: Track) => {
    if (!window.confirm(`Na pewno trwale usunąć utwór „${track.title}” z dysku?`)) return;
    try {
      await api.deleteTrack(track.id);
      await loadLibrary();
      notify("Usunięto utwór");
    } catch (err) {
      notify(`Błąd usuwania: ${(err as Error).message}`);
    }
  };

  const handleSaveTrackOrder = async (albumId: number, orderedIds: number[]) => {
    await api.reorderAlbum(
      albumId,
      orderedIds.map((id, idx) => ({ id, track_number: idx + 1 })),
    );
    await loadLibrary();
    notify("Zapisano nową kolejność utworów");
  };

  return (
    <div className="ceca-root">
      {!connected && (
        <div className="reconnect-banner">Łączenie z daemonem cecad w tle…</div>
      )}

      {/* Main Surface */}
      {view.kind === "albums" && (
        <AlbumListView
          albums={sortedAlbums}
          sortOrder={sortOrder}
          playingAlbumId={playback.current_track?.album_id ?? null}
          isPlaying={playback.is_playing}
          hasMiniPlayer={hasMiniPlayer}
          activeJobsCount={activeJobsCount}
          stagedCount={stagedFiles.length}
          coverCacheBust={coverCacheBust}
          onAlbumClick={(id) => setView({ kind: "album", albumId: id })}
          onPlayAlbum={(entry) => void api.playAlbum(entry.album.id, 0, false)}
          onOpenSearch={() => setView({ kind: "search" })}
          onOpenImport={() => {
            void loadStaged();
            setView({ kind: "import" });
          }}
          onOpenSettings={() => setSettingsOpen(true)}
          onSortChange={setSortOrder}
          onRefresh={async () => {
            await api.refreshLibrary();
            await loadLibrary();
            notify("Odświeżono ceca.db");
          }}
        />
      )}

      {view.kind === "album" && selectedAlbum && (
        <AlbumDetailView
          entry={selectedAlbum}
          playingTrackId={playback.current_track?.id ?? null}
          isPlaying={playback.is_playing}
          hasMiniPlayer={hasMiniPlayer}
          isDark={isDark}
          coverCacheBust={coverCacheBust}
          onBack={() => setView({ kind: "albums" })}
          onPlayAll={() => void api.playAlbum(selectedAlbum.album.id, 0, false)}
          onShuffleAll={() => void api.playAlbum(selectedAlbum.album.id, 0, true)}
          onPlayTrackAt={(idx) => void api.playAlbum(selectedAlbum.album.id, idx, false)}
          onQueueNext={(t) => {
            void api.queueNext(t.id);
            notify(`Dodano „${t.title}” jako następny`);
          }}
          onOpenLyricsEditor={(t) => setLyricsEditorTrack(t)}
          onEditTrack={(t) => setTagEditor({ mode: "track", track: t })}
          onDeleteTrack={handleDeleteTrack}
          onEditAlbum={(e) => setTagEditor({ mode: "album", entry: e })}
          onDeleteAlbum={handleDeleteAlbum}
          onSaveTrackOrder={handleSaveTrackOrder}
        />
      )}

      {view.kind === "search" && (
        <SearchOverlay
          query={searchQuery}
          albums={albums}
          playingTrackId={playback.current_track?.id ?? null}
          isPlaying={playback.is_playing}
          hasMiniPlayer={hasMiniPlayer}
          coverCacheBust={coverCacheBust}
          onQueryChange={setSearchQuery}
          onClose={() => {
            setSearchQuery("");
            setView({ kind: "albums" });
          }}
          onOpenAlbum={(id) => {
            setSearchQuery("");
            setView({ kind: "album", albumId: id });
          }}
          onPlayTrack={(t) => {
            void api.playTrack(t.id);
            setSearchQuery("");
            setView({ kind: "albums" });
          }}
        />
      )}

      {view.kind === "import" && (
        <ImportView
          jobs={jobs}
          stagedFiles={stagedFiles}
          hasMiniPlayer={hasMiniPlayer}
          onBack={() => setView({ kind: "albums" })}
          onRefreshStaged={() => void loadStaged()}
          onNotify={notify}
        />
      )}

      {/* Floating Docked Mini Player */}
      {hasMiniPlayer && (
        <MiniPlayerBar
          playback={playback}
          positionMs={positionMs}
          albumAccent={playingAlbumAccent}
          activeOutput={outputs.active_device}
          isDark={isDark}
          coverCacheBust={coverCacheBust}
          onExpand={(openLyr = false) => {
            setIsLyricsOpen(openLyr);
            setIsPlayerExpanded(true);
          }}
          onTogglePlay={() => void api.togglePlay()}
          onNext={() => void api.next()}
          onPrev={() => void api.prev()}
        />
      )}

      {/* Full-Window Now Playing Overlay */}
      {isPlayerExpanded && playback.current_track && !lyricsEditorTrack && (
        <NowPlayingView
          playback={playback}
          positionMs={positionMs}
          lyrics={currentLyrics}
          albumAccent={playingAlbumAccent}
          outputs={outputs}
          isLyricsOpen={isLyricsOpen}
          isDark={isDark}
          coverCacheBust={coverCacheBust}
          onCollapse={() => setIsPlayerExpanded(false)}
          onOpenAlbum={(albumId) => {
            setIsPlayerExpanded(false);
            setView({ kind: "album", albumId });
          }}
          onToggleLyrics={() => setIsLyricsOpen((v) => !v)}
          onOpenLyricsEditor={(t) => setLyricsEditorTrack(t)}
          onTogglePlay={() => void api.togglePlay()}
          onSeekMs={(ms) => void api.seek(ms)}
          onNext={() => void api.next()}
          onPrev={() => void api.prev()}
          onToggleShuffle={() => void api.toggleShuffle()}
          onCycleRepeat={() => void api.cycleRepeat()}
          onVolumeChange={(v) => void api.setVolume(v)}
          onToggleMute={() => void api.toggleMute()}
          onSelectOutput={(id) => void api.selectOutput(id)}
          onJumpQueue={(idx) => void api.queueJump(idx)}
          onRemoveQueue={(idx) => void api.queueRemove(idx)}
        />
      )}

      {/* Synced Lyrics Studio Overlay */}
      {lyricsEditorTrack && (
        <LyricsEditorView
          track={lyricsEditorTrack}
          coverCacheBust={coverCacheBust}
          onPauseDaemonPlayback={() => {
            if (playback.is_playing) void api.pause();
          }}
          onClose={() => setLyricsEditorTrack(null)}
          onSaved={(trackId) => {
            void loadLibrary();
            if (currentTrackIdRef.current === trackId) {
              void loadTrackLyrics(trackId);
            }
          }}
          onNotify={notify}
        />
      )}

      {/* Tag Editor Modal */}
      {tagEditor &&
        (tagEditor.mode === "track" ? (
          <TagEditorModal
            mode="track"
            track={tagEditor.track}
            coverCacheBust={coverCacheBust}
            onClose={() => setTagEditor(null)}
            onSaved={() => void loadLibrary()}
            onNotify={notify}
          />
        ) : (
          <TagEditorModal
            mode="album"
            entry={tagEditor.entry}
            coverCacheBust={coverCacheBust}
            onClose={() => setTagEditor(null)}
            onSaved={() => void loadLibrary()}
            onNotify={notify}
          />
        ))}

      {/* Settings Modal */}
      {settingsOpen && settings && (
        <SettingsModal
          settings={settings}
          stats={stats}
          onClose={() => setSettingsOpen(false)}
          onSettingsUpdated={setSettings}
          onLibraryChanged={() => {
            void loadLibrary();
            void loadStaged();
          }}
          onNotify={notify}
        />
      )}

      {/* Global Drag Overlay */}
      {globalDragOver && (
        <div className="global-drop-overlay">
          <div className="global-drop-box">
            <IconUpload size={48} />
            <div>Upuść pliki, folder, .zip albo .torrent, aby zaimportować</div>
          </div>
        </div>
      )}

      {/* Snackbar Toast */}
      {toastMsg && <div className="m3-snackbar">{toastMsg}</div>}
    </div>
  );
};
