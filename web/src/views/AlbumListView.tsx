import React, { useEffect, useRef, useState } from "react";
import type { AlbumSortOrder, AlbumWithTracks } from "../types";
import { AlbumArtwork } from "../components/AlbumArtwork";
import {
  IconCheck,
  IconPlay,
  IconRefresh,
  IconSearch,
  IconSettings,
  IconTune,
  IconUpload,
} from "../components/Icons";
import { MiniEqualizer } from "../components/MiniEqualizer";

interface Props {
  albums: AlbumWithTracks[];
  sortOrder: AlbumSortOrder;
  playingAlbumId: number | null;
  isPlaying: boolean;
  hasMiniPlayer: boolean;
  activeJobsCount: number;
  stagedCount: number;
  coverCacheBust: number;
  onAlbumClick: (albumId: number) => void;
  onPlayAlbum: (entry: AlbumWithTracks) => void;
  onOpenSearch: () => void;
  onOpenImport: () => void;
  onOpenSettings: () => void;
  onSortChange: (order: AlbumSortOrder) => void;
  onRefresh: () => void;
}

const SORT_LABELS: Record<AlbumSortOrder, string> = {
  recent: "Ostatnie",
  title: "Alfabetycznie",
  artist: "Artysta",
  year: "Rok",
};

function segmentedRadius(index: number, count: number, isActive: boolean): string {
  const outer = 26;
  const inner = 8;
  const top = isActive || index === 0 ? outer : inner;
  const bottom = isActive || index === count - 1 ? outer : inner;
  return `${top}px ${top}px ${bottom}px ${bottom}px`;
}

export const AlbumListView: React.FC<Props> = ({
  albums,
  sortOrder,
  playingAlbumId,
  isPlaying,
  hasMiniPlayer,
  activeJobsCount,
  stagedCount,
  coverCacheBust,
  onAlbumClick,
  onPlayAlbum,
  onOpenSearch,
  onOpenImport,
  onOpenSettings,
  onSortChange,
  onRefresh,
}) => {
  const [menuOpen, setMenuOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!menuOpen) return;
    const onDocClick = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, [menuOpen]);

  const badgeCount = activeJobsCount > 0 ? activeJobsCount : stagedCount;

  return (
    <div className={`page-shell ${hasMiniPlayer ? "has-mini-player" : ""}`}>
      <div className="page-container">
        {/* Google M3 Expressive Floating Search Bar + Import + Morphing Tune Action */}
        <header className="home-topbar">
          <button
            type="button"
            className="search-pill"
            onClick={onOpenSearch}
          >
            <IconSearch size={21} />
            <span className="search-pill-placeholder">Szukaj albumów i utworów</span>
            <kbd className="kbd-hint">Ctrl K</kbd>
          </button>

          <button
            type="button"
            className={`topbar-circle-btn ${activeJobsCount > 0 ? "is-busy" : ""}`}
            onClick={onOpenImport}
            title="Importuj muzykę (pliki, folder, ZIP, torrent, YouTube/SoundCloud)"
          >
            <IconUpload size={21} />
            {badgeCount > 0 && (
              <span className={`topbar-badge ${activeJobsCount > 0 ? "is-pulsing" : ""}`}>
                {badgeCount}
              </span>
            )}
          </button>

          <div className="menu-anchor" ref={menuRef}>
            <button
              type="button"
              className={`topbar-circle-btn tune-btn ${menuOpen ? "is-open" : ""}`}
              onClick={() => setMenuOpen((v) => !v)}
              title="Sortowanie i opcje"
            >
              <IconTune size={21} />
            </button>

            {menuOpen && (
              <div className="m3-dropdown">
                {(Object.keys(SORT_LABELS) as AlbumSortOrder[]).map((order) => {
                  const selected = order === sortOrder;
                  return (
                    <button
                      key={order}
                      type="button"
                      className={`m3-dropdown-item ${selected ? "is-selected" : ""}`}
                      onClick={() => {
                        setMenuOpen(false);
                        onSortChange(order);
                      }}
                    >
                      <span>{SORT_LABELS[order]}</span>
                      {selected && <IconCheck size={17} />}
                    </button>
                  );
                })}
                <div className="m3-dropdown-divider" />
                <button
                  type="button"
                  className="m3-dropdown-item"
                  onClick={() => {
                    setMenuOpen(false);
                    onRefresh();
                  }}
                >
                  <span className="m3-dropdown-leading">
                    <IconRefresh size={17} />
                    <span>Odśwież ceca.db</span>
                  </span>
                </button>
                <button
                  type="button"
                  className="m3-dropdown-item"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenSettings();
                  }}
                >
                  <span className="m3-dropdown-leading">
                    <IconSettings size={17} />
                    <span>Ustawienia biblioteki</span>
                  </span>
                </button>
              </div>
            )}
          </div>
        </header>

        {albums.length === 0 ? (
          <div className="empty-library-card">
            <div className="empty-library-title">Biblioteka jest pusta</div>
            <div className="empty-library-sub">
              Upuść tutaj pliki audio, folder, archiwum .zip, plik .torrent albo wskaż folder z{" "}
              <code>ceca.db</code>.
            </div>
            <div className="empty-library-actions">
              <button type="button" className="m3-filled-btn" onClick={onOpenImport}>
                <IconUpload size={18} />
                <span>Importuj muzykę</span>
              </button>
              <button type="button" className="m3-tonal-btn" onClick={onOpenSettings}>
                <IconSettings size={18} />
                <span>Wybierz folder ceca.db</span>
              </button>
            </div>
          </div>
        ) : (
          <div className="segmented-list">
            {albums.map((entry, idx) => {
              const { album } = entry;
              const isCurrent = album.id === playingAlbumId;
              return (
                <div
                  key={album.id}
                  className={`album-row ${isCurrent ? "is-active" : ""}`}
                  style={{ borderRadius: segmentedRadius(idx, albums.length, isCurrent) }}
                  onClick={() => onAlbumClick(album.id)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") onAlbumClick(album.id);
                  }}
                >
                  <AlbumArtwork
                    coverPath={album.cover_path}
                    alt={album.title}
                    size={62}
                    radius={16}
                    iconSize={26}
                    cacheBust={coverCacheBust}
                  />

                  <div className="album-row-meta">
                    <div className="album-row-title">{album.title}</div>
                    <div className="album-row-artist">
                      {album.artist_name}
                      {album.is_singles ? (
                        <span className="album-row-dot"> · Single</span>
                      ) : album.year ? (
                        <span className="album-row-dot"> · {album.year}</span>
                      ) : null}
                    </div>
                  </div>

                  {isCurrent ? (
                    <div className="album-row-eq-badge" aria-label="Odtwarzany album">
                      <MiniEqualizer isPlaying={isPlaying} size={16} />
                    </div>
                  ) : (
                    <button
                      type="button"
                      className="album-row-play-btn"
                      onClick={(e) => {
                        e.stopPropagation();
                        onPlayAlbum(entry);
                      }}
                      title={`Odtwórz ${album.title}`}
                    >
                      <IconPlay size={22} />
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
};
