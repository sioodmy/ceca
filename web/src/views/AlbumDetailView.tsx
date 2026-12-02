import React, { useMemo, useState } from "react";
import type { AlbumWithTracks, Track } from "../types";
import {
  formatAlbumDuration,
  formatTrackCountPl,
  formatTrackTimeSecs,
  resolveAlbumPalette,
} from "../utils/format";
import { AlbumArtwork } from "../components/AlbumArtwork";
import {
  IconArrowBack,
  IconDelete,
  IconDragHandle,
  IconEdit,
  IconLyrics,
  IconPlay,
  IconQueue,
  IconReorder,
  IconSave,
  IconShuffle,
} from "../components/Icons";
import { MiniEqualizer } from "../components/MiniEqualizer";

interface Props {
  entry: AlbumWithTracks;
  playingTrackId: number | null;
  isPlaying: boolean;
  hasMiniPlayer: boolean;
  isDark: boolean;
  coverCacheBust: number;
  onBack: () => void;
  onPlayAll: () => void;
  onShuffleAll: () => void;
  onPlayTrackAt: (index: number) => void;
  onQueueNext: (track: Track) => void;
  onOpenLyricsEditor: (track: Track) => void;
  onEditTrack: (track: Track) => void;
  onDeleteTrack: (track: Track) => void;
  onEditAlbum: (entry: AlbumWithTracks) => void;
  onDeleteAlbum: (entry: AlbumWithTracks) => void;
  onSaveTrackOrder: (albumId: number, orderedIds: number[]) => Promise<void>;
}

function segmentedRadius(index: number, count: number, isActive: boolean): string {
  const outer = 24;
  const inner = 6;
  const top = isActive || index === 0 ? outer : inner;
  const bottom = isActive || index === count - 1 ? outer : inner;
  return `${top}px ${top}px ${bottom}px ${bottom}px`;
}

export const AlbumDetailView: React.FC<Props> = ({
  entry,
  playingTrackId,
  isPlaying,
  hasMiniPlayer,
  isDark,
  coverCacheBust,
  onBack,
  onPlayAll,
  onShuffleAll,
  onPlayTrackAt,
  onQueueNext,
  onOpenLyricsEditor,
  onEditTrack,
  onDeleteTrack,
  onEditAlbum,
  onDeleteAlbum,
  onSaveTrackOrder,
}) => {
  const { album, tracks } = entry;
  const pal = useMemo(() => resolveAlbumPalette(album.accent, isDark), [album.accent, isDark]);

  const [reorderMode, setReorderMode] = useState(false);
  const [draftTracks, setDraftTracks] = useState<Track[]>(tracks);
  const [dragIdx, setDragIdx] = useState<number | null>(null);
  const [savingOrder, setSavingOrder] = useState(false);

  const displayedTracks = reorderMode ? draftTracks : tracks;
  const hasMultipleDiscs = useMemo(() => {
    const discs = new Set(displayedTracks.map((t) => t.disc_number || 1));
    return discs.size > 1;
  }, [displayedTracks]);

  const metadataSummary = useMemo(() => {
    const parts: string[] = [];
    if (album.is_singles) {
      parts.push("Single");
    } else if (album.year && album.year > 0) {
      parts.push(String(album.year));
    }
    parts.push(formatTrackCountPl(album.track_count));
    if (album.total_duration_secs > 0) {
      parts.push(formatAlbumDuration(album.total_duration_secs));
    }
    return parts.join(" · ");
  }, [album]);

  const enterReorder = () => {
    setDraftTracks(tracks);
    setReorderMode(true);
  };

  const handleDropOn = (targetIdx: number) => {
    if (dragIdx === null || dragIdx === targetIdx) return;
    const next = [...draftTracks];
    const [moved] = next.splice(dragIdx, 1);
    next.splice(targetIdx, 0, moved);
    setDraftTracks(next);
    setDragIdx(null);
  };

  const commitOrder = async () => {
    setSavingOrder(true);
    try {
      await onSaveTrackOrder(
        album.id,
        draftTracks.map((t) => t.id),
      );
      setReorderMode(false);
    } finally {
      setSavingOrder(false);
    }
  };

  return (
    <div
      className={`page-shell album-detail-shell ${hasMiniPlayer ? "has-mini-player" : ""}`}
      style={{
        backgroundColor: "var(--surface)",
        backgroundImage: `linear-gradient(180deg, ${pal.surfaceTint} 0%, var(--surface) 44%, var(--surface) 100%)`,
      }}
    >
      <div className="page-container">
        {/* Top bar */}
        <div className="detail-topbar">
          <button
            type="button"
            className="circle-icon-btn"
            onClick={onBack}
            title="Wstecz (Esc)"
          >
            <IconArrowBack size={21} />
          </button>

          <div className="detail-topbar-actions">
            {reorderMode ? (
              <>
                <button
                  type="button"
                  className="m3-text-btn"
                  onClick={() => setReorderMode(false)}
                  disabled={savingOrder}
                >
                  Anuluj
                </button>
                <button
                  type="button"
                  className="m3-filled-btn compact"
                  onClick={commitOrder}
                  disabled={savingOrder}
                >
                  <IconSave size={17} />
                  <span>{savingOrder ? "Zapisywanie…" : "Zapisz kolejność"}</span>
                </button>
              </>
            ) : (
              <>
                {tracks.length > 1 && (
                  <button
                    type="button"
                    className="pill-action-btn"
                    onClick={enterReorder}
                    title="Zmień kolejność utworów"
                  >
                    <IconReorder size={17} />
                    <span>Kolejność</span>
                  </button>
                )}
                <button
                  type="button"
                  className="pill-action-btn"
                  onClick={() => onEditAlbum(entry)}
                  title="Edytuj metadane i okładkę albumu"
                >
                  <IconEdit size={17} />
                  <span>Edytuj</span>
                </button>
                <button
                  type="button"
                  className="circle-icon-btn danger"
                  onClick={() => onDeleteAlbum(entry)}
                  title="Usuń album"
                >
                  <IconDelete size={18} />
                </button>
              </>
            )}
          </div>
        </div>

        {/* Hero */}
        <section className="album-hero">
          <AlbumArtwork
            coverPath={album.cover_path}
            alt={album.title}
            size={224}
            radius={28}
            iconSize={64}
            cacheBust={coverCacheBust}
            className="album-hero-art"
          />

          <h1 className="album-hero-title">{album.title}</h1>
          <div className="album-hero-artist" style={{ color: pal.accentText }}>
            {album.artist_name}
          </div>
          <div className="album-hero-meta">{metadataSummary}</div>

          {/* M3 Expressive Asymmetric Connected Button Group */}
          <div className="connected-btn-group">
            <button
              type="button"
              className="connected-btn-primary"
              onClick={onPlayAll}
            >
              <IconPlay size={22} />
              <span>Odtwórz</span>
            </button>
            <button
              type="button"
              className="connected-btn-tonal"
              onClick={onShuffleAll}
            >
              <IconShuffle size={20} />
              <span>Losowo</span>
            </button>
          </div>
        </section>

        {reorderMode && (
          <div className="reorder-hint">
            Przeciągnij utwory za uchwyt po lewej stronie, a następnie kliknij „Zapisz kolejność”.
            Pliki <code>.opus</code>, <code>.yaml</code> i tagi zostaną automatycznie zaktualizowane.
          </div>
        )}

        {/* Sculpted Segmented Track Cards */}
        <div className="segmented-list">
          {displayedTracks.map((track, idx) => {
            const showDisc =
              hasMultipleDiscs &&
              (idx === 0 || (displayedTracks[idx - 1].disc_number || 1) !== (track.disc_number || 1));
            const isCurrent = track.id === playingTrackId;
            const displayIdx = reorderMode
              ? idx + 1
              : track.track_number && track.track_number > 0
                ? track.track_number
                : idx + 1;

            return (
              <React.Fragment key={track.id}>
                {showDisc && (
                  <div className="disc-header">Płyta {track.disc_number || 1}</div>
                )}
                <div
                  className={`track-row ${isCurrent ? "is-active" : ""} ${reorderMode ? "is-reorder" : ""} ${dragIdx === idx ? "is-dragging" : ""}`}
                  style={{ borderRadius: segmentedRadius(idx, displayedTracks.length, isCurrent) }}
                  draggable={reorderMode}
                  onDragStart={() => setDragIdx(idx)}
                  onDragOver={(e) => {
                    if (reorderMode) e.preventDefault();
                  }}
                  onDrop={() => reorderMode && handleDropOn(idx)}
                  onDragEnd={() => setDragIdx(null)}
                  onClick={() => {
                    if (!reorderMode) onPlayTrackAt(idx);
                  }}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (!reorderMode && e.key === "Enter") onPlayTrackAt(idx);
                  }}
                >
                  <div className="track-row-num">
                    {reorderMode ? (
                      <IconDragHandle size={18} className="drag-grip" />
                    ) : isCurrent ? (
                      <MiniEqualizer isPlaying={isPlaying} size={15} />
                    ) : (
                      <span>{displayIdx}</span>
                    )}
                  </div>

                  <div className="track-row-title">{track.title}</div>

                  {!reorderMode && (
                    <div
                      className="track-row-actions"
                      onClick={(e) => e.stopPropagation()}
                    >
                      <button
                        type="button"
                        className="row-mini-btn"
                        onClick={() => onOpenLyricsEditor(track)}
                        title="Edytor zsynchronizowanego tekstu"
                      >
                        <IconLyrics size={16} />
                      </button>
                      <button
                        type="button"
                        className="row-mini-btn"
                        onClick={() => onEditTrack(track)}
                        title="Edytuj tagi utworu"
                      >
                        <IconEdit size={16} />
                      </button>
                      <button
                        type="button"
                        className="row-mini-btn"
                        onClick={() => onQueueNext(track)}
                        title="Odtwórz jako następny"
                      >
                        <IconQueue size={16} />
                      </button>
                      <button
                        type="button"
                        className="row-mini-btn danger"
                        onClick={() => onDeleteTrack(track)}
                        title="Usuń utwór"
                      >
                        <IconDelete size={16} />
                      </button>
                    </div>
                  )}

                  {track.has_lyrics && (
                    <span className="track-lyrics-flag" title="Zsynchronizowany tekst">
                      <IconLyrics size={14} />
                    </span>
                  )}

                  <div className="track-row-dur">
                    {formatTrackTimeSecs(track.duration_secs)}
                  </div>
                </div>
              </React.Fragment>
            );
          })}
        </div>
      </div>
    </div>
  );
};
