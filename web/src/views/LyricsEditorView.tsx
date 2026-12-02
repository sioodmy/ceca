import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, trackStreamUrl } from "../api/client";
import type { LrclibCandidate, LyricsLine, Track } from "../types";
import {
  activeLyricIndexAt,
  formatAsLRC,
  formatLyricTimestamp,
  formatTrackTimeMs,
  parseLyricTimestamp,
  parseRawLyricsImport,
  sanitizeLyricText,
  transliterateIfCyrillic,
} from "../utils/format";
import { AlbumArtwork } from "../components/AlbumArtwork";
import {
  IconClose,
  IconCloudSync,
  IconDelete,
  IconPause,
  IconPlay,
  IconPlus,
  IconRedo,
  IconSave,
  IconSearch,
  IconTap,
  IconTimer,
  IconUndo,
} from "../components/Icons";

interface Props {
  track: Track;
  coverCacheBust: number;
  onPauseDaemonPlayback: () => void;
  onClose: () => void;
  onSaved: (trackId: number) => void;
  onNotify: (msg: string) => void;
}

type EditorMode = "edit" | "sync";

function normalizeEditableLines(lines: LyricsLine[]): LyricsLine[] {
  return lines
    .map((l) => {
      const cleanText = sanitizeLyricText(l.text);
      return {
        time: Math.max(0, Math.round(l.time * 100) / 100),
        text: cleanText,
        transliteration: transliterateIfCyrillic(cleanText),
      };
    })
    .sort((a, b) => a.time - b.time);
}

export const LyricsEditorView: React.FC<Props> = ({
  track,
  coverCacheBust,
  onPauseDaemonPlayback,
  onClose,
  onSaved,
  onNotify,
}) => {
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const waveformCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const rowRefs = useRef<(HTMLDivElement | null)[]>([]);

  const [lines, setLines] = useState<LyricsLine[]>([]);
  const [undoStack, setUndoStack] = useState<LyricsLine[][]>([]);
  const [redoStack, setRedoStack] = useState<LyricsLine[][]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);

  // Audio state
  const [isPlaying, setIsPlaying] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(track.duration_secs ?? 0);
  const [playbackRate, setPlaybackRate] = useState(1);
  const [waveformPeaks, setWaveformPeaks] = useState<Float32Array | null>(null);

  // Modes
  const [mode, setMode] = useState<EditorMode>("edit");
  const [syncCursor, setSyncCursor] = useState(0);
  const [tapOffsetMs, setTapOffsetMs] = useState(-100);
  const [autoFollow, setAutoFollow] = useState(true);

  // LRCLIB search dialog
  const [lrclibOpen, setLrclibOpen] = useState(false);
  const [qTitle, setQTitle] = useState(track.title);
  const [qArtist, setQArtist] = useState(track.artist_name);
  const [qAlbum, setQAlbum] = useState(track.is_singles ? "" : track.album_title);
  const [qDuration, setQDuration] = useState(
    track.duration_secs ? String(Math.round(track.duration_secs)) : "",
  );
  const [searchingLrclib, setSearchingLrclib] = useState(false);
  const [candidates, setCandidates] = useState<LrclibCandidate[] | null>(null);
  const [previewCandId, setPreviewCandId] = useState<number | null>(null);

  // Raw import modal
  const [pasteOpen, setPasteOpen] = useState(false);
  const [pasteText, setPasteText] = useState("");

  // Load existing lyrics
  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    api
      .getLyrics(track.id)
      .then((data) => {
        if (cancelled) return;
        setLines(normalizeEditableLines(data.lines ?? []));
        setUndoStack([]);
        setRedoStack([]);
        setDirty(false);
      })
      .catch(() => {
        if (!cancelled) setLines([]);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [track.id]);

  // Fetch fast server-side ffmpeg waveform peaks (instant, <2MB RAM, works for any codec)
  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    fetch(`/api/tracks/${track.id}/peaks`, { signal: controller.signal })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { peaks?: number[] } | null) => {
        if (!cancelled && data?.peaks && data.peaks.length > 0) {
          setWaveformPeaks(new Float32Array(data.peaks));
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [track.id]);

  // High-precision rAF clock synced to <audio> while playing
  useEffect(() => {
    let rafId = 0;
    const tick = () => {
      const a = audioRef.current;
      if (a && !a.paused) {
        setCurrentTime(a.currentTime);
        rafId = requestAnimationFrame(tick);
      }
    };
    if (isPlaying) {
      rafId = requestAnimationFrame(tick);
    }
    return () => cancelAnimationFrame(rafId);
  }, [isPlaying]);

  useEffect(() => {
    if (audioRef.current) {
      audioRef.current.playbackRate = playbackRate;
    }
  }, [playbackRate]);

  // Stop local audio on unmount
  useEffect(() => {
    return () => {
      audioRef.current?.pause();
    };
  }, []);

  const commitLines = useCallback(
    (updater: (prev: LyricsLine[]) => LyricsLine[], sortLines = true) => {
      setLines((prev) => {
        setUndoStack((u) => [...u.slice(-40), prev]);
        setRedoStack([]);
        setDirty(true);
        const rawNext = updater(prev);
        return sortLines ? normalizeEditableLines(rawNext) : rawNext;
      });
    },
    [],
  );

  const handleUndo = useCallback(() => {
    setUndoStack((u) => {
      if (u.length === 0) return u;
      const last = u[u.length - 1];
      setLines((cur) => {
        setRedoStack((r) => [...r, cur]);
        return last;
      });
      setDirty(true);
      return u.slice(0, -1);
    });
  }, []);

  const handleRedo = useCallback(() => {
    setRedoStack((r) => {
      if (r.length === 0) return r;
      const next = r[r.length - 1];
      setLines((cur) => {
        setUndoStack((u) => [...u, cur]);
        return next;
      });
      setDirty(true);
      return r.slice(0, -1);
    });
  }, []);

  const toggleAudioPlay = useCallback(() => {
    const a = audioRef.current;
    if (!a) return;
    if (a.paused) {
      onPauseDaemonPlayback();
      a.play().catch(() => {});
    } else {
      a.pause();
    }
  }, [onPauseDaemonPlayback]);

  const seekAudio = useCallback(
    (targetSecs: number) => {
      const a = audioRef.current;
      if (!a) return;
      const clamped = Math.max(0, Math.min(duration || a.duration || 99999, targetSecs));
      a.currentTime = clamped;
      setCurrentTime(clamped);
    },
    [duration],
  );

  const playFrom = useCallback(
    (secs: number) => {
      const a = audioRef.current;
      if (!a) return;
      onPauseDaemonPlayback();
      a.currentTime = Math.max(0, secs);
      setCurrentTime(Math.max(0, secs));
      a.play().catch(() => {});
    },
    [onPauseDaemonPlayback],
  );

  const handleSave = useCallback(async () => {
    setSaving(true);
    try {
      const clean = normalizeEditableLines(lines);
      const saved = await api.saveLyrics(track.id, { lines: clean });
      setLines(normalizeEditableLines(saved.lines ?? clean));
      setDirty(false);
      onSaved(track.id);
      onNotify("Zapisano zsynchronizowany tekst (.yaml)");
    } catch (err) {
      onNotify(`Błąd zapisu: ${(err as Error).message}`);
    } finally {
      setSaving(false);
    }
  }, [lines, track.id, onSaved, onNotify]);

  const handleDeleteAll = async () => {
    if (!window.confirm("Usunąć plik z tekstem (.yaml) dla tego utworu?")) return;
    try {
      await api.deleteLyrics(track.id);
      setLines([]);
      setDirty(false);
      onSaved(track.id);
      onNotify("Usunięto plik z tekstem");
    } catch (err) {
      onNotify(`Błąd: ${(err as Error).message}`);
    }
  };

  const addLineAtCurrent = useCallback(
    (text = "") => {
      const t = audioRef.current?.currentTime ?? currentTime;
      commitLines((prev) => [...prev, { time: Math.round(t * 100) / 100, text }]);
    },
    [commitLines, currentTime],
  );

  const shiftAllLines = (deltaSecs: number) => {
    commitLines((prev) =>
      prev.map((l) => ({
        ...l,
        time: Math.max(0, Math.round((l.time + deltaSecs) * 100) / 100),
      })),
    );
  };

  // Tap-to-sync action
  const handleTapSync = useCallback(() => {
    if (syncCursor >= lines.length) return;
    const rawTime = audioRef.current?.currentTime ?? currentTime;
    const stamped = Math.max(0, Math.round((rawTime + tapOffsetMs / 1000) * 100) / 100);
    commitLines(
      (prev) =>
        prev.map((line, i) => (i === syncCursor ? { ...line, time: stamped } : line)),
      false,
    );
    setSyncCursor((c) => Math.min(lines.length, c + 1));
  }, [syncCursor, lines.length, currentTime, tapOffsetMs, commitLines]);

  const handleUndoTap = useCallback(() => {
    if (syncCursor <= 0) return;
    const prevIdx = syncCursor - 1;
    setSyncCursor(prevIdx);
    const jumpTarget = Math.max(0, (lines[Math.max(0, prevIdx - 1)]?.time ?? currentTime) - 1.5);
    seekAudio(jumpTarget);
  }, [syncCursor, lines, currentTime, seekAudio]);

  // Draw waveform canvas with playhead & lyric markers
  useEffect(() => {
    const canvas = waveformCanvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    const w = Math.max(1, Math.floor(rect.width));
    const h = Math.max(1, Math.floor(rect.height));
    if (canvas.width !== Math.floor(w * dpr) || canvas.height !== Math.floor(h * dpr)) {
      canvas.width = Math.floor(w * dpr);
      canvas.height = Math.floor(h * dpr);
    }
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    ctx.save();
    ctx.scale(dpr, dpr);
    ctx.clearRect(0, 0, w, h);

    const style = getComputedStyle(canvas);
    const primary = style.getPropertyValue("--primary").trim() || "#D2BCFF";
    const mutedBar = style.getPropertyValue("--waveform-muted").trim() || "rgba(230,225,233,0.22)";
    const markerColor = style.getPropertyValue("--tertiary").trim() || "#EFB8C8";

    const dur = Math.max(0.001, duration);
    const playFrac = Math.max(0, Math.min(1, currentTime / dur));
    const playX = playFrac * w;

    // Bars
    if (waveformPeaks && waveformPeaks.length > 0) {
      const count = waveformPeaks.length;
      const barSpan = w / count;
      const barW = Math.max(1.5, barSpan * 0.62);
      const midY = h * 0.54;
      const maxH = h * 0.72;
      for (let i = 0; i < count; i++) {
        const x = i * barSpan;
        const barH = Math.max(3, waveformPeaks[i] * maxH);
        ctx.fillStyle = x <= playX ? primary : mutedBar;
        ctx.beginPath();
        ctx.roundRect(x, midY - barH / 2, barW, barH, barW / 2);
        ctx.fill();
      }
    } else {
      // Fallback progress bar while decoding
      const midY = h / 2;
      ctx.fillStyle = mutedBar;
      ctx.beginPath();
      ctx.roundRect(0, midY - 3, w, 6, 3);
      ctx.fill();
      ctx.fillStyle = primary;
      ctx.beginPath();
      ctx.roundRect(0, midY - 3, playX, 6, 3);
      ctx.fill();
    }

    // Lyric cue markers along top edge
    ctx.fillStyle = markerColor;
    for (const line of lines) {
      const lx = Math.max(0, Math.min(w, (line.time / dur) * w));
      ctx.fillRect(lx - 0.75, 0, 1.5, 9);
    }

    // Playhead needle
    ctx.fillStyle = "#FFFFFF";
    ctx.beginPath();
    ctx.roundRect(playX - 1.25, 0, 2.5, h, 1.25);
    ctx.fill();

    ctx.restore();
  }, [waveformPeaks, currentTime, duration, lines]);

  // Active lyric highlight in Edit mode
  const activeIndex = useMemo(
    () => activeLyricIndexAt(lines, currentTime * 1000),
    [lines, currentTime],
  );

  useEffect(() => {
    if (!autoFollow || mode !== "edit" || activeIndex < 0) return;
    const row = rowRefs.current[activeIndex];
    if (row) {
      row.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  }, [activeIndex, autoFollow, mode]);

  // Keyboard shortcuts for Lyrics Editor
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (lrclibOpen || pasteOpen) return;

      const target = e.target as HTMLElement | null;
      const inInput =
        target?.tagName === "INPUT" ||
        target?.tagName === "TEXTAREA" ||
        target?.isContentEditable;

      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        handleSave();
        return;
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") {
        if (!inInput) {
          e.preventDefault();
          if (e.shiftKey) handleRedo();
          else handleUndo();
        }
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
        return;
      }

      if (mode === "sync" && !inInput) {
        if (e.code === "Space" || e.code === "Enter" || e.code === "ArrowDown") {
          e.preventDefault();
          handleTapSync();
          return;
        }
        if (e.code === "Backspace") {
          e.preventDefault();
          handleUndoTap();
          return;
        }
      }

      if (!inInput) {
        if (e.code === "Space") {
          e.preventDefault();
          toggleAudioPlay();
        } else if (e.code === "ArrowLeft") {
          e.preventDefault();
          seekAudio(currentTime - (e.shiftKey ? 5 : 1));
        } else if (e.code === "ArrowRight") {
          e.preventDefault();
          seekAudio(currentTime + (e.shiftKey ? 5 : 1));
        } else if (e.code === "Enter" && mode === "edit") {
          e.preventDefault();
          addLineAtCurrent("");
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    lrclibOpen,
    pasteOpen,
    mode,
    currentTime,
    handleSave,
    handleUndo,
    handleRedo,
    handleTapSync,
    handleUndoTap,
    toggleAudioPlay,
    seekAudio,
    addLineAtCurrent,
    onClose,
  ]);

  const runLrclibSearch = async (e?: React.FormEvent) => {
    e?.preventDefault();
    setSearchingLrclib(true);
    try {
      const durVal = qDuration.trim() ? Number(qDuration) : null;
      const res = await api.searchLrclib(track.id, {
        title: qTitle.trim(),
        artist: qArtist.trim(),
        album: qAlbum.trim(),
        duration: durVal && Number.isFinite(durVal) ? durVal : null,
      });
      setCandidates(res.candidates ?? []);
      if (res.candidates?.length > 0) {
        setPreviewCandId(res.candidates[0].id);
      } else {
        setPreviewCandId(null);
      }
    } catch (err) {
      onNotify(`LRCLIB: ${(err as Error).message}`);
    } finally {
      setSearchingLrclib(false);
    }
  };

  const applyCandidate = (cand: LrclibCandidate) => {
    if (cand.has_synced && cand.synced_lines && cand.synced_lines.length > 0) {
      commitLines(() => cand.synced_lines!);
      setMode("edit");
      setLrclibOpen(false);
      onNotify(`Załadowano ${cand.synced_lines.length} wersów z lrcdb — pamiętaj zapisać!`);
    } else if (cand.has_plain && cand.plain_lines && cand.plain_lines.length > 0) {
      const prepared: LyricsLine[] = cand.plain_lines.map((txt, idx) => ({
        time: idx * 0.01,
        text: txt,
        transliteration: transliterateIfCyrillic(txt),
      }));
      commitLines(() => prepared, false);
      setSyncCursor(0);
      setMode("sync");
      setLrclibOpen(false);
      onNotify("Załadowano czysty tekst — kliknij Odtwórz i wciskaj Spację, by zsynchronizować!");
    }
  };

  const applyPastedLyrics = () => {
    const parsed = parseRawLyricsImport(pasteText);
    if (parsed.lines.length === 0) {
      onNotify("Brak tekstu do zaimportowania");
      return;
    }
    commitLines(() => parsed.lines, parsed.hadTimestamps);
    setPasteOpen(false);
    setPasteText("");
    if (!parsed.hadTimestamps) {
      setSyncCursor(0);
      setMode("sync");
      onNotify(`Załadowano ${parsed.lines.length} wersów do trybu Tap-to-Sync`);
    } else {
      setMode("edit");
      onNotify(`Zaimportowano ${parsed.lines.length} wersów LRC`);
    }
  };

  const selectedCandidate = useMemo(
    () => candidates?.find((c) => c.id === previewCandId) ?? null,
    [candidates, previewCandId],
  );

  return (
    <div className="lyrics-studio">
      <audio
        ref={audioRef}
        src={trackStreamUrl(track.id)}
        preload="auto"
        onLoadedMetadata={(e) => {
          const d = e.currentTarget.duration;
          if (Number.isFinite(d) && d > 0) setDuration(d);
        }}
        onPlay={() => setIsPlaying(true)}
        onPause={() => setIsPlaying(false)}
        onEnded={() => setIsPlaying(false)}
        onTimeUpdate={(e) => {
          if (e.currentTarget.paused) setCurrentTime(e.currentTarget.currentTime);
        }}
      />

      {/* Studio Header */}
      <header className="studio-header">
        <div className="studio-header-left">
          <button type="button" className="circle-icon-btn" onClick={onClose} title="Zamknij (Esc)">
            <IconClose size={20} />
          </button>
          <AlbumArtwork
            coverPath={track.cover_path}
            alt={track.album_title}
            size={42}
            radius={11}
            iconSize={18}
            cacheBust={coverCacheBust}
          />
          <div className="studio-track-title-wrap">
            <div className="studio-track-title">
              {track.title}
              {dirty && <span className="dirty-dot" title="Niezapisane zmiany" />}
            </div>
            <div className="studio-track-sub">
              {track.artist_name} · {track.album_title}
            </div>
          </div>
        </div>

        {/* Mode Switcher */}
        <div className="studio-mode-pills">
          <button
            type="button"
            className={`studio-mode-btn ${mode === "edit" ? "is-active" : ""}`}
            onClick={() => setMode("edit")}
          >
            Edycja
          </button>
          <button
            type="button"
            className={`studio-mode-btn ${mode === "sync" ? "is-active" : ""}`}
            onClick={() => {
              setMode("sync");
              setSyncCursor(Math.max(0, activeIndex));
            }}
          >
            <IconTap size={15} />
            <span>Tap-to-Sync</span>
          </button>
        </div>

        {/* Actions */}
        <div className="studio-header-actions">
          <button
            type="button"
            className="circle-icon-btn small"
            onClick={handleUndo}
            disabled={undoStack.length === 0}
            title="Cofnij (Ctrl+Z)"
          >
            <IconUndo size={18} />
          </button>
          <button
            type="button"
            className="circle-icon-btn small"
            onClick={handleRedo}
            disabled={redoStack.length === 0}
            title="Ponów (Ctrl+Shift+Z)"
          >
            <IconRedo size={18} />
          </button>
          <button
            type="button"
            className="pill-action-btn"
            onClick={() => {
              setLrclibOpen(true);
              if (candidates === null) {
                void runLrclibSearch();
              }
            }}
          >
            <IconCloudSync size={17} />
            <span>lrcdb (LRCLIB)</span>
          </button>
          <button
            type="button"
            className="pill-action-btn"
            onClick={() => setPasteOpen(true)}
          >
            Wklej LRC / Tekst
          </button>
          <button
            type="button"
            className="m3-filled-btn compact"
            onClick={handleSave}
            disabled={saving}
            title="Zapisz do .yaml (Ctrl+S)"
          >
            <IconSave size={17} />
            <span>{saving ? "Zapisywanie…" : "Zapisz"}</span>
          </button>
        </div>
      </header>

      {/* Waveform & Transport Deck */}
      <section className="studio-deck">
        <div className="studio-waveform-wrap">
          <canvas
            ref={waveformCanvasRef}
            className="studio-waveform-canvas"
            onClick={(e) => {
              const rect = e.currentTarget.getBoundingClientRect();
              const frac = Math.max(0, Math.min(1, (e.clientX - rect.left) / Math.max(1, rect.width)));
              seekAudio(frac * (duration || 0));
            }}
          />
          <div className="studio-time-readout">
            <span className="studio-time-cur">{formatLyricTimestamp(currentTime)}</span>
            <span className="studio-time-dur">{formatTrackTimeMs(duration * 1000)}</span>
          </div>
        </div>

        <div className="studio-controls-row">
          <div className="studio-scrub-group">
            <button type="button" className="nudge-pill" onClick={() => seekAudio(currentTime - 5)}>
              -5s
            </button>
            <button type="button" className="nudge-pill" onClick={() => seekAudio(currentTime - 1)}>
              -1s
            </button>
            <button
              type="button"
              className={`studio-play-btn ${isPlaying ? "is-playing" : ""}`}
              onClick={toggleAudioPlay}
              title="Odtwórz / Pauza (Spacja)"
            >
              {isPlaying ? <IconPause size={24} /> : <IconPlay size={24} />}
            </button>
            <button type="button" className="nudge-pill" onClick={() => seekAudio(currentTime + 1)}>
              +1s
            </button>
            <button type="button" className="nudge-pill" onClick={() => seekAudio(currentTime + 5)}>
              +5s
            </button>
          </div>

          {/* Speed pills */}
          <div className="studio-speed-group" title="Prędkość odtwarzania">
            {[0.5, 0.75, 1, 1.25].map((rate) => (
              <button
                key={rate}
                type="button"
                className={`speed-pill ${playbackRate === rate ? "is-active" : ""}`}
                onClick={() => setPlaybackRate(rate)}
              >
                {rate}×
              </button>
            ))}
          </div>

          {/* Global Offset Shift */}
          <div className="studio-offset-group" title="Przesuń wszystkie znaczniki czasu">
            <span className="studio-tool-label">Przesuń wszystko:</span>
            <button type="button" className="nudge-pill" onClick={() => shiftAllLines(-0.5)}>
              -0.5s
            </button>
            <button type="button" className="nudge-pill" onClick={() => shiftAllLines(-0.1)}>
              -0.1s
            </button>
            <button type="button" className="nudge-pill" onClick={() => shiftAllLines(0.1)}>
              +0.1s
            </button>
            <button type="button" className="nudge-pill" onClick={() => shiftAllLines(0.5)}>
              +0.5s
            </button>
          </div>
        </div>
      </section>

      {/* Main Editor Body */}
      {loading ? (
        <div className="studio-empty">Ładowanie tekstu…</div>
      ) : mode === "sync" ? (
        /* TAP-TO-SYNC STUDIO MODE */
        <section className="tap-sync-stage">
          {lines.length === 0 ? (
            <div className="studio-empty">
              <div className="studio-empty-title">Brak wersów do synchronizacji</div>
              <div className="studio-empty-sub">
                Pobierz tekst z lrcdb albo wklej zwykły tekst piosenki, a następnie synchronizuj go
                jednym klawiszem w rytm muzyki.
              </div>
              <div className="empty-library-actions">
                <button type="button" className="m3-filled-btn" onClick={() => setLrclibOpen(true)}>
                  <IconCloudSync size={18} />
                  <span>Szukaj w lrcdb</span>
                </button>
                <button type="button" className="m3-tonal-btn" onClick={() => setPasteOpen(true)}>
                  Wklej tekst piosenki
                </button>
              </div>
            </div>
          ) : (
            <>
              <div className="tap-sync-toolbar">
                <div className="tap-sync-progress">
                  Wers <strong>{Math.min(syncCursor + 1, lines.length)}</strong> / {lines.length}
                </div>
                <label className="tap-offset-control">
                  <span>Kompensacja reakcji:</span>
                  <select
                    value={tapOffsetMs}
                    onChange={(e) => setTapOffsetMs(Number(e.target.value))}
                  >
                    <option value={0}>0 ms</option>
                    <option value={-50}>-50 ms</option>
                    <option value={-100}>-100 ms (zalecane)</option>
                    <option value={-150}>-150 ms</option>
                    <option value={-200}>-200 ms</option>
                  </select>
                </label>
                <button type="button" className="pill-action-btn" onClick={handleUndoTap} disabled={syncCursor === 0}>
                  Cofnij wers (Backspace)
                </button>
                <button type="button" className="pill-action-btn" onClick={() => setSyncCursor(0)}>
                  Od początku
                </button>
              </div>

              <div className="tap-sync-cue-list">
                {lines.map((line, idx) => {
                  const isTarget = idx === syncCursor;
                  const isDone = idx < syncCursor;
                  return (
                    <button
                      key={`${idx}_${line.text}`}
                      type="button"
                      className={`tap-cue-row ${isTarget ? "is-target" : isDone ? "is-done" : "is-upcoming"}`}
                      onClick={() => setSyncCursor(idx)}
                    >
                      <span className="tap-cue-time">
                        {isDone ? formatLyricTimestamp(line.time) : "––:––.––"}
                      </span>
                      <span className="tap-cue-text">{line.text || "• • • (przerwa instrumentalna)"}</span>
                    </button>
                  );
                })}
              </div>

              <div className="tap-sync-footer">
                <button
                  type="button"
                  className="tap-big-btn"
                  onClick={handleTapSync}
                  disabled={syncCursor >= lines.length}
                >
                  <IconTap size={24} />
                  <span>
                    {syncCursor >= lines.length
                      ? "Wszystkie wersy zsynchronizowane! Kliknij Zapisz"
                      : "Oznacz teraz (Spacja / Enter)"}
                  </span>
                </button>
              </div>
            </>
          )}
        </section>
      ) : (
        /* FULL TIMELINE EDIT MODE */
        <section className="studio-edit-body">
          <div className="studio-list-toolbar">
            <div className="studio-list-left">
              <button
                type="button"
                className="m3-tonal-btn compact"
                onClick={() => addLineAtCurrent("")}
              >
                <IconPlus size={17} />
                <span>Dodaj wers ({formatLyricTimestamp(currentTime)})</span>
              </button>
              <button
                type="button"
                className="pill-action-btn"
                onClick={() => addLineAtCurrent("")}
                title="Dodaj pustą linię instrumentalną (3 pulsujące kropki)"
              >
                + Przerwa instrumentalna
              </button>
              <label className="m3-inline-check">
                <input
                  type="checkbox"
                  checked={autoFollow}
                  onChange={(e) => setAutoFollow(e.target.checked)}
                />
                <span>Śledź aktywny wers</span>
              </label>
            </div>

            <div className="studio-list-right">
              {lines.length > 0 && (
                <>
                  <button
                    type="button"
                    className="pill-action-btn"
                    onClick={() => {
                      navigator.clipboard?.writeText(formatAsLRC(lines));
                      onNotify("Skopiowano tekst w formacie LRC");
                    }}
                  >
                    Kopiuj LRC
                  </button>
                  <button
                    type="button"
                    className="pill-action-btn danger"
                    onClick={handleDeleteAll}
                  >
                    <IconDelete size={15} />
                    <span>Usuń tekst</span>
                  </button>
                </>
              )}
            </div>
          </div>

          {lines.length === 0 ? (
            <div className="studio-empty">
              <div className="studio-empty-title">Brak wersów</div>
              <div className="studio-empty-sub">
                Pobierz zsynchronizowany tekst z <strong>lrcdb</strong>, wklej tekst albo naciśnij{" "}
                <kbd>Enter</kbd> podczas odtwarzania, aby dodać pierwszy wers.
              </div>
            </div>
          ) : (
            <div className="studio-rows-scroll">
              {lines.map((line, idx) => {
                const isActive = idx === activeIndex;
                return (
                  <div
                    key={idx}
                    ref={(node) => {
                      rowRefs.current[idx] = node;
                    }}
                    className={`lyric-editor-row ${isActive ? "is-active" : ""}`}
                  >
                    <button
                      type="button"
                      className="row-mini-btn accent"
                      onClick={() => {
                        const now = audioRef.current?.currentTime ?? currentTime;
                        commitLines((prev) =>
                          prev.map((l, i) =>
                            i === idx ? { ...l, time: Math.round(now * 100) / 100 } : l,
                          ),
                        );
                      }}
                      title="Ustaw bieżący czas odtwarzania"
                    >
                      <IconTimer size={16} />
                    </button>

                    <button
                      type="button"
                      className="row-mini-btn"
                      onClick={() => playFrom(line.time)}
                      title="Odtwórz od tego wersu"
                    >
                      <IconPlay size={16} />
                    </button>

                    <div className="lyric-time-cell">
                      <button
                        type="button"
                        className="tiny-nudge"
                        onClick={() =>
                          commitLines((prev) =>
                            prev.map((l, i) =>
                              i === idx ? { ...l, time: Math.max(0, Math.round((l.time - 0.1) * 100) / 100) } : l,
                            ),
                          )
                        }
                        title="-100 ms"
                      >
                        −
                      </button>
                      <input
                        type="text"
                        className="lyric-time-input"
                        defaultValue={formatLyricTimestamp(line.time)}
                        key={`${idx}_${line.time}`}
                        onBlur={(e) => {
                          const parsed = parseLyricTimestamp(e.target.value);
                          if (parsed !== null && parsed !== line.time) {
                            commitLines((prev) =>
                              prev.map((l, i) => (i === idx ? { ...l, time: parsed } : l)),
                            );
                          }
                        }}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") {
                            e.currentTarget.blur();
                          }
                        }}
                      />
                      <button
                        type="button"
                        className="tiny-nudge"
                        onClick={() =>
                          commitLines((prev) =>
                            prev.map((l, i) =>
                              i === idx ? { ...l, time: Math.round((l.time + 0.1) * 100) / 100 } : l,
                            ),
                          )
                        }
                        title="+100 ms"
                      >
                        +
                      </button>
                    </div>

                    <div className="lyric-text-cell">
                      <input
                        type="text"
                        className="lyric-text-input"
                        value={line.text}
                        placeholder="Tekst wersu (zostaw puste dla przerwy instrumentalnej)…"
                        onChange={(e) => {
                          const val = sanitizeLyricText(e.target.value);
                          setLines((prev) =>
                            prev.map((l, i) =>
                              i === idx
                                ? { ...l, text: val, transliteration: transliterateIfCyrillic(val) }
                                : l,
                            ),
                          );
                          setDirty(true);
                        }}
                      />
                      {line.transliteration && (
                        <div className="lyric-translit-hint">{line.transliteration}</div>
                      )}
                    </div>

                    <button
                      type="button"
                      className="row-mini-btn"
                      onClick={() =>
                        commitLines(
                          (prev) => {
                            const next = [...prev];
                            const nextTime =
                              idx + 1 < prev.length
                                ? (line.time + prev[idx + 1].time) / 2
                                : line.time + 2;
                            next.splice(idx + 1, 0, {
                              time: Math.round(nextTime * 100) / 100,
                              text: "",
                            });
                            return next;
                          },
                          false,
                        )
                      }
                      title="Wstaw wers poniżej"
                    >
                      <IconPlus size={15} />
                    </button>

                    <button
                      type="button"
                      className="row-mini-btn danger"
                      onClick={() =>
                        commitLines((prev) => prev.filter((_, i) => i !== idx), false)
                      }
                      title="Usuń wers"
                    >
                      <IconDelete size={15} />
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      )}

      {/* LRCLIB (lrcdb) Search & Multi-Result Picker Modal */}
      {lrclibOpen && (
        <div className="modal-backdrop" onClick={() => setLrclibOpen(false)}>
          <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <div>
                <h2 className="modal-title">Pobierz tekst z lrcdb (LRCLIB)</h2>
                <p className="modal-sub">
                  Dostosuj parametry wyszukiwania, podglądnij dopasowania i wybierz najlepszą wersję.
                </p>
              </div>
              <button type="button" className="circle-icon-btn small" onClick={() => setLrclibOpen(false)}>
                <IconClose size={18} />
              </button>
            </div>

            <form className="lrclib-search-form" onSubmit={runLrclibSearch}>
              <input
                type="text"
                className="m3-input"
                value={qTitle}
                onChange={(e) => setQTitle(e.target.value)}
                placeholder="Tytuł utworu"
                required
              />
              <input
                type="text"
                className="m3-input"
                value={qArtist}
                onChange={(e) => setQArtist(e.target.value)}
                placeholder="Artysta"
                required
              />
              <input
                type="text"
                className="m3-input"
                value={qAlbum}
                onChange={(e) => setQAlbum(e.target.value)}
                placeholder="Album (opcjonalnie)"
              />
              <input
                type="number"
                className="m3-input narrow"
                value={qDuration}
                onChange={(e) => setQDuration(e.target.value)}
                placeholder="Czas (s)"
              />
              <button type="submit" className="m3-filled-btn compact" disabled={searchingLrclib}>
                <IconSearch size={17} />
                <span>{searchingLrclib ? "Szukam…" : "Szukaj"}</span>
              </button>
            </form>

            <div className="lrclib-results-split">
              <div className="lrclib-candidates-list">
                {searchingLrclib ? (
                  <div className="lrclib-placeholder">Przeszukiwanie lrclib.net…</div>
                ) : candidates === null ? (
                  <div className="lrclib-placeholder">Kliknij „Szukaj”, aby przeszukać lrcdb</div>
                ) : candidates.length === 0 ? (
                  <div className="lrclib-placeholder">
                    Brak wyników. Spróbuj wyczyścić pole Album lub skrócić tytuł.
                  </div>
                ) : (
                  candidates.map((cand) => {
                    const isSel = cand.id === previewCandId;
                    return (
                      <button
                        key={cand.id}
                        type="button"
                        className={`lrclib-cand-card ${isSel ? "is-selected" : ""}`}
                        onClick={() => setPreviewCandId(cand.id)}
                      >
                        <div className="lrclib-cand-top">
                          <span className="lrclib-cand-title">{cand.track_name}</span>
                          <span className={`lrclib-badge ${cand.has_synced ? "synced" : "plain"}`}>
                            {cand.has_synced ? "Synced" : "Tekst"}
                          </span>
                        </div>
                        <div className="lrclib-cand-sub">
                          {cand.artist_name}
                          {cand.album_name ? ` · ${cand.album_name}` : ""}
                        </div>
                        <div className="lrclib-cand-meta">
                          <span>{formatTrackTimeMs(cand.duration * 1000)}</span>
                          {cand.duration_delta != null && (
                            <span>Δ {cand.duration_delta.toFixed(1)}s</span>
                          )}
                          <span>
                            {cand.has_synced
                              ? `${cand.synced_lines?.length ?? 0} wersów`
                              : `${cand.plain_lines?.length ?? 0} wersów`}
                          </span>
                        </div>
                      </button>
                    );
                  })
                )}
              </div>

              <div className="lrclib-preview-pane">
                {selectedCandidate ? (
                  <>
                    <div className="lrclib-preview-header">
                      <div>
                        <strong>{selectedCandidate.track_name}</strong>
                        <div className="lrclib-cand-sub">{selectedCandidate.artist_name}</div>
                      </div>
                      <button
                        type="button"
                        className="m3-filled-btn compact"
                        onClick={() => applyCandidate(selectedCandidate)}
                      >
                        {selectedCandidate.has_synced
                          ? "Użyj tego tekstu"
                          : "Załaduj do Tap-to-Sync"}
                      </button>
                    </div>
                    <div className="lrclib-preview-lines">
                      {selectedCandidate.has_synced
                        ? selectedCandidate.synced_lines?.map((l, i) => (
                            <div key={i} className="lrclib-preview-line">
                              <span className="lrclib-prev-ts">{formatLyricTimestamp(l.time)}</span>
                              <span>{l.text || "•••"}</span>
                            </div>
                          ))
                        : selectedCandidate.plain_lines?.map((txt, i) => (
                            <div key={i} className="lrclib-preview-line">
                              <span>{txt || " "}</span>
                            </div>
                          ))}
                    </div>
                  </>
                ) : (
                  <div className="lrclib-placeholder">Wybierz wynik po lewej, aby zobaczyć podgląd</div>
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Raw LRC / Plain Text Paste Modal */}
      {pasteOpen && (
        <div className="modal-backdrop" onClick={() => setPasteOpen(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <div>
                <h2 className="modal-title">Wklej LRC lub czysty tekst</h2>
                <p className="modal-sub">
                  Wklej znaczniki <code>[mm:ss.xx]</code> albo zwykły tekst zwrotek — zwykły tekst
                  automatycznie otworzy się w trybie Tap-to-Sync.
                </p>
              </div>
              <button type="button" className="circle-icon-btn small" onClick={() => setPasteOpen(false)}>
                <IconClose size={18} />
              </button>
            </div>

            <textarea
              className="m3-textarea"
              rows={12}
              value={pasteText}
              onChange={(e) => setPasteText(e.target.value)}
              placeholder={"[00:12.40] Pierwszy wers...\n[00:16.80] Drugi wers...\n\nlub wklej czysty tekst bez czasów"}
            />

            <div className="modal-actions">
              <button type="button" className="m3-text-btn" onClick={() => setPasteOpen(false)}>
                Anuluj
              </button>
              <button type="button" className="m3-filled-btn compact" onClick={applyPastedLyrics}>
                Załaduj do edytora
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
