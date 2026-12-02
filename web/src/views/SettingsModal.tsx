import React, { useState } from "react";
import { api } from "../api/client";
import type { AppSettings, LibraryStats } from "../types";
import { formatAlbumCountPl, formatAlbumDuration, formatTrackCountPl } from "../utils/format";
import {
  IconClose,
  IconFolder,
  IconPower,
  IconRefresh,
  IconSave,
} from "../components/Icons";

interface Props {
  settings: AppSettings;
  stats: LibraryStats | null;
  onClose: () => void;
  onSettingsUpdated: (s: AppSettings) => void;
  onLibraryChanged: () => void;
  onNotify: (msg: string) => void;
}

const BITRATES = [96, 128, 160, 192, 256, 320];

export const SettingsModal: React.FC<Props> = ({
  settings,
  stats,
  onClose,
  onSettingsUpdated,
  onLibraryChanged,
  onNotify,
}) => {
  const [draft, setDraft] = useState<AppSettings>(settings);
  const [saving, setSaving] = useState(false);
  const [rebuilding, setRebuilding] = useState(false);

  const pickLibraryFolder = async () => {
    if (window.cecaDesktop?.isNative) {
      const dir = await window.cecaDesktop.pickFolder();
      if (dir) {
        setDraft((d) => ({ ...d, library_dir: dir }));
      }
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const updated = await api.updateSettings(draft);
      onSettingsUpdated(updated);
      onLibraryChanged();
      onNotify("Zapisano ustawienia");
      onClose();
    } catch (err) {
      onNotify(`Błąd zapisu ustawień: ${(err as Error).message}`);
    } finally {
      setSaving(false);
    }
  };

  const handleRebuild = async () => {
    setRebuilding(true);
    try {
      await api.rebuildLibrary();
      onLibraryChanged();
      onNotify("Przebudowano bazę ceca.db ze struktury plików");
    } catch (err) {
      onNotify(`Błąd przebudowy: ${(err as Error).message}`);
    } finally {
      setRebuilding(false);
    }
  };

  const handleQuitDaemon = async () => {
    if (!window.confirm("Zatrzymać daemon cecad w tle i wyłączyć muzykę?")) return;
    try {
      await api.quitDaemon();
      window.cecaDesktop?.closeWindow();
    } catch {
      window.cecaDesktop?.closeWindow();
    }
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <form className="modal-card" onSubmit={handleSave} onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <div>
            <h2 className="modal-title">Ustawienia Ceca</h2>
            {stats && (
              <p className="modal-sub">
                {formatAlbumCountPl(stats.total_albums)} · {formatTrackCountPl(stats.total_tracks)}
                {stats.total_duration_secs > 0
                  ? ` · ${formatAlbumDuration(stats.total_duration_secs)}`
                  : ""}
              </p>
            )}
          </div>
          <button type="button" className="circle-icon-btn small" onClick={onClose}>
            <IconClose size={18} />
          </button>
        </div>

        <div className="modal-form-stack">
          <div className="m3-field">
            <span>Folder biblioteki (ceca.db)</span>
            <div className="folder-picker-row">
              <input
                type="text"
                className="m3-input"
                value={draft.library_dir}
                onChange={(e) => setDraft((d) => ({ ...d, library_dir: e.target.value }))}
                required
              />
              {window.cecaDesktop?.isNative && (
                <button
                  type="button"
                  className="m3-tonal-btn compact"
                  onClick={pickLibraryFolder}
                  title="Wybierz folder"
                >
                  <IconFolder size={18} />
                </button>
              )}
            </div>
          </div>

          <div className="m3-field">
            <span>Bitrate transkodowania Opus (kbps)</span>
            <div className="bitrate-pills">
              {BITRATES.map((br) => (
                <button
                  key={br}
                  type="button"
                  className={`bitrate-pill ${draft.bitrate === br ? "is-active" : ""}`}
                  onClick={() => setDraft((d) => ({ ...d, bitrate: br }))}
                >
                  {br}k
                </button>
              ))}
            </div>
          </div>

          <div className="m3-field">
            <span>Motyw</span>
            <div className="bitrate-pills">
              {(
                [
                  ["dark", "Ciemny"],
                  ["light", "Jasny"],
                  ["system", "Systemowy"],
                ] as const
              ).map(([val, label]) => (
                <button
                  key={val}
                  type="button"
                  className={`bitrate-pill ${draft.theme === val ? "is-active" : ""}`}
                  onClick={() => setDraft((d) => ({ ...d, theme: val }))}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          <label className="m3-inline-check">
            <input
              type="checkbox"
              checked={draft.auto_fetch_lyrics}
              onChange={(e) => setDraft((d) => ({ ...d, auto_fetch_lyrics: e.target.checked }))}
            />
            <span>Automatycznie pobieraj zsynchronizowane teksty z lrcdb podczas importu</span>
          </label>

          <div className="settings-daemon-box">
            <div className="settings-daemon-info">
              <strong>Daemon w tle (cecad)</strong>
              <span>
                Zamknięcie okna nie zatrzymuje muzyki — odtwarzanie oraz MPRIS2 działają w tle.
              </span>
            </div>
            <div className="settings-daemon-actions">
              <button
                type="button"
                className="pill-action-btn"
                onClick={handleRebuild}
                disabled={rebuilding}
              >
                <IconRefresh size={16} />
                <span>{rebuilding ? "Przebudowa…" : "Przebuduj ceca.db"}</span>
              </button>
              <button
                type="button"
                className="pill-action-btn danger"
                onClick={handleQuitDaemon}
              >
                <IconPower size={16} />
                <span>Zatrzymaj daemon</span>
              </button>
            </div>
          </div>
        </div>

        <div className="modal-actions">
          <button type="button" className="m3-text-btn" onClick={onClose}>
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
