import React, { useMemo, useState } from "react";
import type {
  AlbumAccent,
  AudioOutputState,
  PlaybackState,
  SyncedLyrics,
  Track,
} from "../types";
import {
  activeLyricIndexAt,
  formatTrackTimeMs,
  resolveAlbumPalette,
  transliterateIfCyrillic,
} from "../utils/format";
import { AlbumArtwork } from "../components/AlbumArtwork";
import { AudioOutputPill } from "../components/AudioOutputPill";
import {
  IconChevronDown,
  IconClose,
  IconEdit,
  IconLyrics,
  IconQueue,
  IconRepeat,
  IconRepeatOne,
  IconShuffle,
  IconSkipNext,
  IconSkipPrev,
  IconVolume,
  IconVolumeMute,
} from "../components/Icons";
import { MiniEqualizer } from "../components/MiniEqualizer";
import { MorphingPlayButton } from "../components/MorphingPlayButton";
import { SyncedLyricsView } from "../components/SyncedLyricsView";
import { WavySeekBar } from "../components/WavySeekBar";

interface Props {
  playback: PlaybackState;
  positionMs: number;
  lyrics: SyncedLyrics;
  albumAccent: AlbumAccent | null | undefined;
  outputs: AudioOutputState;
  isLyricsOpen: boolean;
  isDark: boolean;
  coverCacheBust: number;
  onCollapse: () => void;
  onOpenAlbum: (albumId: number) => void;
  onToggleLyrics: () => void;
  onOpenLyricsEditor: (track: Track) => void;
  onTogglePlay: () => void;
  onSeekMs: (ms: number) => void;
  onNext: () => void;
  onPrev: () => void;
  onToggleShuffle: () => void;
  onCycleRepeat: () => void;
  onVolumeChange: (vol: number) => void;
  onToggleMute: () => void;
  onSelectOutput: (id: string) => void;
  onJumpQueue: (index: number) => void;
  onRemoveQueue: (index: number) => void;
}

export const NowPlayingView: React.FC<Props> = ({
  playback,
  positionMs,
  lyrics,
  albumAccent,
  outputs,
  isLyricsOpen,
  isDark,
  coverCacheBust,
  onCollapse,
  onOpenAlbum,
  onToggleLyrics,
  onOpenLyricsEditor,
  onTogglePlay,
  onSeekMs,
  onNext,
  onPrev,
  onToggleShuffle,
  onCycleRepeat,
  onVolumeChange,
  onToggleMute,
  onSelectOutput,
  onJumpQueue,
  onRemoveQueue,
}) => {
  const track = playback.current_track;
  const [scrubFraction, setScrubFraction] = useState<number | null>(null);
  const [queueOpen, setQueueOpen] = useState(false);

  const pal = useMemo(() => resolveAlbumPalette(albumAccent, isDark), [albumAccent, isDark]);

  const activeTeaserLine = useMemo(() => {
    if (lyrics.lines.length === 0) return null;
    const idx = activeLyricIndexAt(lyrics.lines, positionMs);
    if (idx < 0) return null;
    const line = lyrics.lines[idx];
    if (!line.text.trim()) return null;
    return {
      text: line.text,
      transliteration: line.transliteration || transliterateIfCyrillic(line.text),
    };
  }, [lyrics, positionMs]);

  if (!track) return null;

  const durationMs = playback.duration_ms;
  const progress =
    scrubFraction !== null
      ? scrubFraction
      : durationMs > 0
        ? Math.max(0, Math.min(1, positionMs / durationMs))
        : 0;
  const shownPosMs = scrubFraction !== null ? Math.round(scrubFraction * durationMs) : positionMs;

  return (
    <div
      className="now-playing-overlay"
      style={{
        backgroundColor: "var(--surface)",
        backgroundImage: `linear-gradient(180deg, ${pal.surfaceTint} 0%, var(--surface) 58%, color-mix(in srgb, ${pal.containerTint} 55%, var(--surface)) 100%)`,
      }}
    >
      {/* Top Header */}
      <header className="np-header">
        <button
          type="button"
          className="circle-icon-btn"
          onClick={onCollapse}
          title="Zwiń odtwarzacz (Esc)"
        >
          <IconChevronDown size={25} />
        </button>

        <button
          type="button"
          className="np-album-pill"
          onClick={() => onOpenAlbum(track.album_id)}
        >
          <span className="np-album-kicker">Z ALBUMU</span>
          <span className="np-album-name">{track.album_title}</span>
        </button>

        <div className="np-header-right">
          <button
            type="button"
            className="circle-icon-btn"
            onClick={() => onOpenLyricsEditor(track)}
            title="Edytuj zsynchronizowany tekst (E)"
          >
            <IconEdit size={19} />
          </button>
          <button
            type="button"
            className={`circle-icon-btn ${queueOpen ? "is-selected" : ""}`}
            onClick={() => setQueueOpen((v) => !v)}
            title="Kolejka odtwarzania"
          >
            <IconQueue size={20} />
          </button>
        </div>
      </header>

      {/* Main Stage */}
      <div className={`np-stage ${isLyricsOpen ? "is-lyrics-open" : ""}`}>
        {/* Player Column */}
        <div className="np-player-col">
          <div className="np-art-stage">
            <div className={`np-art-frame ${playback.is_playing ? "is-playing" : "is-paused"}`}>
              <AlbumArtwork
                coverPath={track.cover_path}
                alt={track.album_title}
                size="100%"
                radius={30}
                iconSize={80}
                cacheBust={coverCacheBust}
              />
            </div>

            {!isLyricsOpen && lyrics.lines.length > 0 && (
              <button
                type="button"
                className="np-lyric-teaser"
                onClick={onToggleLyrics}
              >
                <span
                  className="np-lyric-teaser-main"
                  style={{ color: activeTeaserLine ? pal.accentText : undefined }}
                >
                  {activeTeaserLine?.text ?? "Kliknij, aby otworzyć tekst"}
                </span>
                {activeTeaserLine?.transliteration && (
                  <span
                    className="np-lyric-teaser-sub"
                    style={{ color: pal.accentText }}
                  >
                    {activeTeaserLine.transliteration}
                  </span>
                )}
              </button>
            )}
          </div>

          <div className="np-track-meta">
            <div className="np-track-title">{track.title}</div>
            <div className="np-track-artist">{track.artist_name}</div>
          </div>

          {/* Wavy SeekBar + Timestamps */}
          <div className="np-seek-block">
            <WavySeekBar
              progress={progress}
              isPlaying={playback.is_playing}
              activeColor={pal.accentText}
              onSeekPreview={(f) => setScrubFraction(f)}
              onSeekCommit={(f) => {
                setScrubFraction(null);
                onSeekMs(Math.round(f * durationMs));
              }}
            />
            <div className="np-time-row">
              <span>{formatTrackTimeMs(shownPosMs)}</span>
              <span>{formatTrackTimeMs(durationMs)}</span>
            </div>
          </div>

          {/* Connected M3E Transport Cluster */}
          <div className="np-transport-row">
            <button
              type="button"
              className={`np-toggle-btn ${playback.shuffle ? "is-selected" : ""}`}
              onClick={onToggleShuffle}
              title="Odtwarzanie losowe"
            >
              <IconShuffle size={21} />
            </button>

            <div className="np-main-cluster">
              <button
                type="button"
                className="np-skip-btn prev"
                onClick={onPrev}
                title="Poprzedni utwór"
              >
                <IconSkipPrev size={28} />
              </button>

              <MorphingPlayButton
                isPlaying={playback.is_playing}
                onClick={onTogglePlay}
                size={74}
                iconSize={35}
              />

              <button
                type="button"
                className="np-skip-btn next"
                onClick={onNext}
                title="Następny utwór"
              >
                <IconSkipNext size={28} />
              </button>
            </div>

            <button
              type="button"
              className={`np-toggle-btn ${playback.repeat !== "off" ? "is-selected" : ""}`}
              onClick={onCycleRepeat}
              title={
                playback.repeat === "one"
                  ? "Powtarzaj jeden utwór"
                  : playback.repeat === "all"
                    ? "Powtarzaj kolejkę"
                    : "Powtarzanie wyłączone"
              }
            >
              {playback.repeat === "one" ? <IconRepeatOne size={21} /> : <IconRepeat size={21} />}
            </button>
          </div>
        </div>

        {/* Synced Lyrics Column */}
        {isLyricsOpen && (
          <div className="np-lyrics-col">
            <SyncedLyricsView
              lyrics={lyrics}
              positionMs={positionMs}
              isPlaying={playback.is_playing}
              onSeekToMs={onSeekMs}
              onOpenEditor={() => onOpenLyricsEditor(track)}
            />
          </div>
        )}
      </div>

      {/* Bottom Utility Bar: Audio Output Pill + Volume + Synced Lyrics Toggle */}
      <footer className="np-footer">
        <AudioOutputPill
          outputs={outputs}
          isPlaying={playback.is_playing}
          onSelect={onSelectOutput}
        />

        <div className="np-volume-box">
          <button
            type="button"
            className="np-vol-icon-btn"
            onClick={onToggleMute}
            title={playback.muted ? "Wyłącz wyciszenie (M)" : "Wycisz (M)"}
          >
            {playback.muted || playback.volume <= 0 ? (
              <IconVolumeMute size={18} />
            ) : (
              <IconVolume size={18} />
            )}
          </button>
          <input
            type="range"
            min={0}
            max={100}
            step={1}
            value={playback.muted ? 0 : Math.round(playback.volume)}
            onChange={(e) => onVolumeChange(Number(e.target.value))}
            className="np-volume-slider"
            aria-label="Głośność"
          />
        </div>

        <button
          type="button"
          className={`np-lyrics-pill ${isLyricsOpen ? "is-selected" : ""} ${lyrics.lines.length === 0 ? "is-dim" : ""}`}
          onClick={onToggleLyrics}
          title="Przełącz widok tekstu (L)"
        >
          <IconLyrics size={18} />
          <span>Tekst</span>
        </button>
      </footer>

      {/* Slide-over Queue Drawer */}
      {queueOpen && (
        <aside className="queue-drawer">
          <div className="queue-drawer-header">
            <div className="queue-drawer-title">Kolejka ({playback.queue.length})</div>
            <button
              type="button"
              className="circle-icon-btn small"
              onClick={() => setQueueOpen(false)}
            >
              <IconClose size={18} />
            </button>
          </div>
          <div className="queue-drawer-list">
            {playback.queue.map((item, idx) => {
              const isCur = idx === playback.current_index;
              return (
                <div
                  key={`${item.id}_${idx}`}
                  className={`queue-row ${isCur ? "is-active" : ""}`}
                  onClick={() => onJumpQueue(idx)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") onJumpQueue(idx);
                  }}
                >
                  <AlbumArtwork
                    coverPath={item.cover_path}
                    alt={item.album_title}
                    size={40}
                    radius={10}
                    iconSize={16}
                    cacheBust={coverCacheBust}
                  />
                  <div className="queue-row-meta">
                    <div className="queue-row-title">{item.title}</div>
                    <div className="queue-row-sub">{item.artist_name}</div>
                  </div>
                  {isCur ? (
                    <MiniEqualizer isPlaying={playback.is_playing} size={15} />
                  ) : (
                    <button
                      type="button"
                      className="row-mini-btn"
                      onClick={(e) => {
                        e.stopPropagation();
                        onRemoveQueue(idx);
                      }}
                      title="Usuń z kolejki"
                    >
                      <IconClose size={15} />
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </aside>
      )}
    </div>
  );
};
