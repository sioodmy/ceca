import React, { useEffect, useMemo, useRef } from "react";
import type { AlbumWithTracks, Track } from "../types";
import { formatTrackTimeSecs, searchLibrary } from "../utils/format";
import { AlbumArtwork } from "../components/AlbumArtwork";
import { IconArrowBack, IconClose, IconLyrics, IconSearch } from "../components/Icons";
import { MiniEqualizer } from "../components/MiniEqualizer";

interface Props {
  query: string;
  albums: AlbumWithTracks[];
  playingTrackId: number | null;
  isPlaying: boolean;
  hasMiniPlayer: boolean;
  coverCacheBust: number;
  onQueryChange: (q: string) => void;
  onClose: () => void;
  onOpenAlbum: (albumId: number) => void;
  onPlayTrack: (track: Track) => void;
}

function segmentedRadius(index: number, count: number, isActive: boolean): string {
  const outer = 22;
  const inner = 6;
  const top = isActive || index === 0 ? outer : inner;
  const bottom = isActive || index === count - 1 ? outer : inner;
  return `${top}px ${top}px ${bottom}px ${bottom}px`;
}

export const SearchOverlay: React.FC<Props> = ({
  query,
  albums,
  playingTrackId,
  isPlaying,
  hasMiniPlayer,
  coverCacheBust,
  onQueryChange,
  onClose,
  onOpenAlbum,
  onPlayTrack,
}) => {
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const results = useMemo(() => searchLibrary(query, albums), [query, albums]);
  const isEmpty = results.albums.length === 0 && results.tracks.length === 0;

  return (
    <div className={`page-shell ${hasMiniPlayer ? "has-mini-player" : ""}`}>
      <div className="page-container">
        <div className="search-input-pill">
          <button type="button" className="search-inner-btn" onClick={onClose} title="Wstecz (Esc)">
            <IconArrowBack size={21} />
          </button>
          <input
            ref={inputRef}
            type="text"
            className="search-text-input"
            value={query}
            onChange={(e) => onQueryChange(e.target.value)}
            placeholder="Album, artysta lub utwór…"
          />
          {query && (
            <button
              type="button"
              className="search-inner-btn"
              onClick={() => onQueryChange("")}
              title="Wyczyść"
            >
              <IconClose size={20} />
            </button>
          )}
        </div>

        {!query.trim() ? (
          <div className="search-empty">
            <IconSearch size={42} className="search-empty-icon" />
            <div className="search-empty-title">Szukaj w bibliotece Ceca</div>
            <div className="search-empty-sub">
              Wyszukiwanie ignoruje polskie znaki diakrytyczne oraz wielkość liter
            </div>
          </div>
        ) : isEmpty ? (
          <div className="search-empty">
            <div className="search-empty-title">Brak wyników dla „{query.trim()}”</div>
          </div>
        ) : (
          <div className="search-results-wrap">
            {results.albums.length > 0 && (
              <section className="search-section">
                <div className="search-section-label">Albumy</div>
                <div className="segmented-list">
                  {results.albums.map((entry, idx) => (
                    <div
                      key={entry.album.id}
                      className="search-row"
                      style={{
                        borderRadius: segmentedRadius(idx, results.albums.length, false),
                      }}
                      onClick={() => onOpenAlbum(entry.album.id)}
                      role="button"
                      tabIndex={0}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") onOpenAlbum(entry.album.id);
                      }}
                    >
                      <AlbumArtwork
                        coverPath={entry.album.cover_path}
                        alt={entry.album.title}
                        size={50}
                        radius={14}
                        iconSize={20}
                        cacheBust={coverCacheBust}
                      />
                      <div className="search-row-meta">
                        <div className="search-row-title">{entry.album.title}</div>
                        <div className="search-row-sub">
                          {entry.album.artist_name}
                          {entry.album.year ? ` · ${entry.album.year}` : ""}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              </section>
            )}

            {results.tracks.length > 0 && (
              <section className="search-section">
                <div className="search-section-label">Utwory</div>
                <div className="segmented-list">
                  {results.tracks.map((track, idx) => {
                    const isCur = track.id === playingTrackId;
                    return (
                      <div
                        key={track.id}
                        className={`search-row ${isCur ? "is-active" : ""}`}
                        style={{
                          borderRadius: segmentedRadius(idx, results.tracks.length, isCur),
                        }}
                        onClick={() => onPlayTrack(track)}
                        role="button"
                        tabIndex={0}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") onPlayTrack(track);
                        }}
                      >
                        <AlbumArtwork
                          coverPath={track.cover_path}
                          alt={track.album_title}
                          size={44}
                          radius={12}
                          iconSize={18}
                          cacheBust={coverCacheBust}
                        />
                        <div className="search-row-meta">
                          <div className="search-row-title">{track.title}</div>
                          <div className="search-row-sub">
                            {track.artist_name} · {track.album_title}
                          </div>
                        </div>
                        {isCur ? (
                          <MiniEqualizer isPlaying={isPlaying} size={16} />
                        ) : (
                          <div className="search-row-right">
                            {track.has_lyrics && <IconLyrics size={14} />}
                            <span className="track-row-dur">
                              {formatTrackTimeSecs(track.duration_secs)}
                            </span>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </section>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
