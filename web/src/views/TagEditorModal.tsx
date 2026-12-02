import React, { useRef, useState } from "react";
import { api, coverUrl } from "../api/client";
import type { AlbumWithTracks, Track } from "../types";
import { IconCamera, IconClose, IconMusicNote, IconSave } from "../components/Icons";

interface TrackEditorProps {
  mode: "track";
  track: Track;
  coverCacheBust: number;
  onClose: () => void;
  onSaved: () => void;
  onNotify: (msg: string) => void;
}

interface AlbumEditorProps {
  mode: "album";
  entry: AlbumWithTracks;
  coverCacheBust: number;
  onClose: () => void;
  onSaved: () => void;
  onNotify: (msg: string) => void;
}

type Props = TrackEditorProps | AlbumEditorProps;

export const TagEditorModal: React.FC<Props> = (props) => {
  const isTrack = props.mode === "track";
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [title, setTitle] = useState(isTrack ? props.track.title : props.entry.album.title);
  const [artist, setArtist] = useState(
    isTrack ? props.track.artist_name : props.entry.album.artist_name,
  );
  const [album, setAlbum] = useState(
    isTrack
      ? props.track.is_singles
        ? ""
        : props.track.album_title
      : props.entry.album.title,
  );
  const [isSingle, setIsSingle] = useState(
    isTrack ? props.track.is_singles : props.entry.album.is_singles,
  );
  const [trackNum, setTrackNum] = useState(
    isTrack && props.track.track_number ? String(props.track.track_number) : "",
  );
  const [discNum, setDiscNum] = useState(
    isTrack ? String(props.track.disc_number || 1) : "1",
  );
  const [year, setYear] = useState(() => {
    const y = isTrack ? props.track.year : props.entry.album.year;
    return y && y > 0 ? String(y) : "";
  });

  const [pendingCoverFile, setPendingCoverFile] = useState<File | null>(null);
  const [pendingCoverPath, setPendingCoverPath] = useState<string | null>(null);
  const [coverPreview, setCoverPreview] = useState<string | null>(
    isTrack ? null : coverUrl(props.entry.album.cover_path, props.coverCacheBust),
  );
  const [saving, setSaving] = useState(false);

  const pickCover = async () => {
    if (window.cecaDesktop?.isNative) {
      const paths = await window.cecaDesktop.pickFiles("image");
      if (paths.length > 0) {
        setPendingCoverPath(paths[0]);
        setPendingCoverFile(null);
        props.onNotify(`Wybrano okładkę: ${paths[0].split("/").pop()}`);
      }
      return;
    }
    fileInputRef.current?.click();
  };

  const handleCoverFile = (file: File) => {
    setPendingCoverFile(file);
    setPendingCoverPath(null);
    const reader = new FileReader();
    reader.onload = (ev) => setCoverPreview(String(ev.target?.result ?? ""));
    reader.readAsDataURL(file);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const yearInt = year.trim() ? Number(year) : null;
      if (props.mode === "track") {
        await api.updateTrack(props.track.id, {
          title: title.trim() || undefined,
          artist: artist.trim() || undefined,
          album: isSingle ? "Singles" : album.trim() || undefined,
          is_single: isSingle,
          track_number: trackNum.trim() ? Number(trackNum) : null,
          disc_number: discNum.trim() ? Number(discNum) : 1,
          year: yearInt,
        });
      } else {
        await api.updateAlbum(props.entry.album.id, {
          title: title.trim() || undefined,
          artist: artist.trim() || undefined,
          year: yearInt,
          is_singles: isSingle,
        });
        if (pendingCoverPath) {
          await api.uploadAlbumCoverPath(props.entry.album.id, pendingCoverPath);
        } else if (pendingCoverFile) {
          await api.uploadAlbumCoverFile(props.entry.album.id, pendingCoverFile);
        }
      }
      props.onSaved();
      props.onNotify("Zapisano metadane");
      props.onClose();
    } catch (err) {
      props.onNotify(`Błąd zapisu tagów: ${(err as Error).message}`);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-backdrop" onClick={props.onClose}>
      <form className="modal-card" onSubmit={handleSubmit} onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <div>
            <h2 className="modal-title">
              {isTrack ? "Edytuj tagi utworu" : "Edytuj album"}
            </h2>
            <p className="modal-sub">
              Zmiany aktualizują tagi w pliku <code>.opus</code>, nazwy plików oraz bazę{" "}
              <code>ceca.db</code>.
            </p>
          </div>
          <button type="button" className="circle-icon-btn small" onClick={props.onClose}>
            <IconClose size={18} />
          </button>
        </div>

        {!isTrack && (
          <div
            className="cover-picker-box"
            onClick={pickCover}
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              if (e.dataTransfer.files?.[0]) handleCoverFile(e.dataTransfer.files[0]);
            }}
            role="button"
            tabIndex={0}
          >
            {coverPreview ? (
              <img src={coverPreview} alt="Okładka" className="cover-picker-img" />
            ) : (
              <div className="cover-picker-placeholder">
                <IconMusicNote size={40} />
              </div>
            )}
            <div className="cover-picker-overlay">
              <IconCamera size={22} />
              <span>{pendingCoverPath ? "Wybrano nowy plik" : "Zmień okładkę"}</span>
            </div>
            <input
              ref={fileInputRef}
              type="file"
              accept="image/*"
              style={{ display: "none" }}
              onChange={(e) => {
                if (e.target.files?.[0]) handleCoverFile(e.target.files[0]);
              }}
            />
          </div>
        )}

        <div className="modal-form-stack">
          <label className="m3-field">
            <span>{isTrack ? "Tytuł utworu" : "Tytuł albumu"}</span>
            <input
              type="text"
              className="m3-input"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              required
            />
          </label>

          <label className="m3-field">
            <span>Artysta</span>
            <input
              type="text"
              className="m3-input"
              value={artist}
              onChange={(e) => setArtist(e.target.value)}
              required
            />
          </label>

          {isTrack ? (
            <div className="m3-field">
              <span>Album</span>
              <div className="album-single-inline">
                <input
                  type="text"
                  className="m3-input"
                  value={isSingle ? "" : album}
                  placeholder={isSingle ? `${artist || "Artysta"} Singles` : "Nazwa albumu"}
                  disabled={isSingle}
                  onChange={(e) => setAlbum(e.target.value)}
                />
                <label className="m3-inline-check">
                  <input
                    type="checkbox"
                    checked={isSingle}
                    onChange={(e) => setIsSingle(e.target.checked)}
                  />
                  <span>Single release</span>
                </label>
              </div>
            </div>
          ) : (
            <label className="m3-inline-check">
              <input
                type="checkbox"
                checked={isSingle}
                onChange={(e) => setIsSingle(e.target.checked)}
              />
              <span>Album singli (is_singles)</span>
            </label>
          )}

          <div className="modal-row-grid">
            {isTrack && (
              <>
                <label className="m3-field">
                  <span>Nr ścieżki</span>
                  <input
                    type="number"
                    className="m3-input"
                    value={trackNum}
                    onChange={(e) => setTrackNum(e.target.value)}
                  />
                </label>
                <label className="m3-field">
                  <span>Nr płyty</span>
                  <input
                    type="number"
                    className="m3-input"
                    value={discNum}
                    onChange={(e) => setDiscNum(e.target.value)}
                  />
                </label>
              </>
            )}
            <label className="m3-field">
              <span>Rok</span>
              <input
                type="number"
                className="m3-input"
                value={year}
                onChange={(e) => setYear(e.target.value)}
                placeholder="np. 2026"
              />
            </label>
          </div>
        </div>

        <div className="modal-actions">
          <button type="button" className="m3-text-btn" onClick={props.onClose}>
            Anuluj
          </button>
          <button type="submit" className="m3-filled-btn compact" disabled={saving}>
            <IconSave size={17} />
            <span>{saving ? "Zapisywanie…" : "Zapisz"}</span>
          </button>
        </div>
      </form>
    </div>
  );
};
