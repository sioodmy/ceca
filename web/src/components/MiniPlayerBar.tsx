import React from "react";
import type { AlbumAccent, AudioOutputDevice, PlaybackState } from "../types";
import { resolveAlbumPalette } from "../utils/format";
import { AlbumArtwork } from "./AlbumArtwork";
import { IconBluetoothAudio, IconHeadphones, IconLyrics, IconSkipNext, IconSkipPrev } from "./Icons";
import { MorphingPlayButton } from "./MorphingPlayButton";

interface Props {
  playback: PlaybackState;
  positionMs: number;
  albumAccent: AlbumAccent | null | undefined;
  activeOutput: AudioOutputDevice;
  isDark: boolean;
  coverCacheBust: number;
  onExpand: (openLyrics?: boolean) => void;
  onTogglePlay: () => void;
  onNext: () => void;
  onPrev: () => void;
}

/**
 * Floating docked M3 Expressive Mini Player pill matching Android MiniPlayerBar.kt.
 */
export const MiniPlayerBar: React.FC<Props> = ({
  playback,
  positionMs,
  albumAccent,
  activeOutput,
  isDark,
  coverCacheBust,
  onExpand,
  onTogglePlay,
  onNext,
  onPrev,
}) => {
  const track = playback.current_track;
  if (!track) return null;

  const pal = resolveAlbumPalette(albumAccent, isDark);
  const fraction =
    playback.duration_ms > 0
      ? Math.max(0, Math.min(1, positionMs / playback.duration_ms))
      : 0;

  return (
    <div className="mini-player-scrim">
      <div
        className="mini-player-pill"
        style={{ backgroundColor: pal.containerTint }}
        onClick={() => onExpand(false)}
        role="button"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === "Enter") onExpand(false);
        }}
      >
        <div className="mini-player-row">
          <AlbumArtwork
            coverPath={track.cover_path}
            alt={track.album_title}
            size={48}
            radius={16}
            iconSize={22}
            cacheBust={coverCacheBust}
          />

          <div className="mini-player-meta">
            <div className="mini-player-title">{track.title}</div>
            <div className="mini-player-sub">
              <span className="mini-player-artist">{track.artist_name}</span>
              {activeOutput.is_external && (
                <>
                  <span className="mini-player-dot">·</span>
                  <span className="mini-output-badge" style={{ color: pal.accentText }}>
                    {activeOutput.is_bluetooth ? (
                      <IconBluetoothAudio size={12} />
                    ) : (
                      <IconHeadphones size={12} />
                    )}
                    <span>{activeOutput.name}</span>
                  </span>
                </>
              )}
            </div>
          </div>

          <div
            className="mini-player-controls"
            onClick={(e) => e.stopPropagation()}
          >
            <button
              type="button"
              className="mini-ctrl-btn"
              onClick={() => onExpand(true)}
              title="Zsynchronizowany tekst (L)"
            >
              <IconLyrics size={19} />
            </button>
            <button
              type="button"
              className="mini-ctrl-btn"
              onClick={onPrev}
              title="Poprzedni utwór"
            >
              <IconSkipPrev size={22} />
            </button>
            <MorphingPlayButton
              isPlaying={playback.is_playing}
              onClick={(e) => {
                e.stopPropagation();
                onTogglePlay();
              }}
              size={46}
              iconSize={23}
            />
            <button
              type="button"
              className="mini-ctrl-btn"
              onClick={onNext}
              title="Następny utwór"
            >
              <IconSkipNext size={22} />
            </button>
          </div>
        </div>

        <div className="mini-player-progress-track">
          <div
            className="mini-player-progress-fill"
            style={{
              width: `${fraction * 100}%`,
              backgroundColor: pal.accentText,
            }}
          />
        </div>
      </div>
    </div>
  );
};
