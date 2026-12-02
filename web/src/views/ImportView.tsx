import React, { useRef, useState } from "react";
import { api, stagedCoverUrl } from "../api/client";
import type { ImportJob, StagedFile } from "../types";
import { formatBytes } from "../utils/format";
import {
  IconArrowBack,
  IconCheck,
  IconClose,
  IconDelete,
  IconDownload,
  IconFolder,
  IconLink,
  IconMusicNote,
  IconPlay,
  IconSave,
  IconUpload,
} from "../components/Icons";

interface Props {
  jobs: ImportJob[];
  stagedFiles: StagedFile[];
  hasMiniPlayer: boolean;
  onBack: () => void;
  onRefreshStaged: () => void;
  onNotify: (msg: string) => void;
}

export const ImportView: React.FC<Props> = ({
  jobs,
  stagedFiles,
  hasMiniPlayer,
  onBack,
  onRefreshStaged,
  onNotify,
}) => {
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const folderInputRef = useRef<HTMLInputElement | null>(null);

  const [urlInput, setUrlInput] = useState("");
  const [submittingUrl, setSubmittingUrl] = useState(false);
  const [isDragging, setIsDragging] = useState(false);

  // Local edits map for staged files
  const [edits, setEdits] = useState<
    Record<
      string,
      {
        title: string;
        artist: string;
        album: string;
        trackNumber: string;
        year: string;
        isSingle: boolean;
      }
    >
  >({});

  // Batch apply fields
  const [batchArtist, setBatchArtist] = useState("");
  const [batchAlbum, setBatchAlbum] = useState("");
  const [batchYear, setBatchYear] = useState("");
  const [batchSingle, setBatchSingle] = useState(false);
  const [batchAutoNumber, setBatchAutoNumber] = useState(false);
  const [applyingBatch, setApplyingBatch] = useState(false);

  const getRowEdit = (f: StagedFile) => {
    if (edits[f.filename]) return edits[f.filename];
    return {
      title: f.meta.title || "",
      artist: f.meta.artist || "",
      album: f.meta.album || "",
      trackNumber: f.meta.track_number ? String(f.meta.track_number) : "",
      year: f.meta.year ? String(f.meta.year) : "",
      isSingle: f.is_single,
    };
  };

  const setRowField = (
    f: StagedFile,
    patch: Partial<{
      title: string;
      artist: string;
      album: string;
      trackNumber: string;
      year: string;
      isSingle: boolean;
    }>,
  ) => {
    setEdits((prev) => ({
      ...prev,
      [f.filename]: { ...getRowEdit(f), ...patch },
    }));
  };

  const handleBrowseFiles = async () => {
    if (window.cecaDesktop?.isNative) {
      const paths = await window.cecaDesktop.pickFiles("audio");
      if (paths.length > 0) {
        await api.importPaths(paths);
        onNotify(`Rozpoczęto import ${paths.length} elementów`);
      }
      return;
    }
    fileInputRef.current?.click();
  };

  const handleBrowseFolder = async () => {
    if (window.cecaDesktop?.isNative) {
      const dir = await window.cecaDesktop.pickFolder();
      if (dir) {
        await api.importPaths([dir]);
        onNotify("Kopiowanie folderu do poczekalni…");
      }
      return;
    }
    folderInputRef.current?.click();
  };

  const handleBrowseTorrent = async () => {
    if (window.cecaDesktop?.isNative) {
      const paths = await window.cecaDesktop.pickFiles("torrent");
      if (paths.length > 0) {
        await api.importPaths(paths);
        onNotify("Rozpoczęto pobieranie torrenta");
      }
      return;
    }
    fileInputRef.current?.click();
  };

  const uploadBrowserFiles = async (fileList: FileList | File[]) => {
    const files = Array.from(fileList);
    if (files.length === 0) return;
    try {
      onNotify(`Przesyłanie ${files.length} plików…`);
      await api.importUpload(files);
      onRefreshStaged();
      onNotify("Pliki gotowe do sprawdzenia metadanych");
    } catch (err) {
      onNotify(`Błąd importu: ${(err as Error).message}`);
    }
  };

  const handleUrlSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const raw = urlInput.trim();
    if (!raw) return;
    setSubmittingUrl(true);
    try {
      if (raw.toLowerCase().startsWith("magnet:") || raw.toLowerCase().endsWith(".torrent")) {
        await api.importTorrent(raw);
        onNotify("Rozpoczęto pobieranie torrenta w tle");
      } else {
        await api.importURL(raw);
        onNotify("Rozpoczęto pobieranie przez yt-dlp w tle");
      }
      setUrlInput("");
    } catch (err) {
      onNotify(`Błąd: ${(err as Error).message}`);
    } finally {
      setSubmittingUrl(false);
    }
  };

  const handleSaveRow = async (f: StagedFile) => {
    const cur = getRowEdit(f);
    try {
      await api.updateStagedFile(
        f.filename,
        {
          ...f.meta,
          title: cur.title.trim(),
          artist: cur.artist.trim(),
          album: cur.isSingle ? "" : cur.album.trim(),
          track_number: cur.trackNumber ? Number(cur.trackNumber) : null,
          year: cur.year ? Number(cur.year) : null,
        },
        cur.isSingle,
      );
      onNotify("Zapisano metadane pliku");
    } catch (err) {
      onNotify(`Błąd zapisu: ${(err as Error).message}`);
    }
  };

  const handleDeleteRow = async (f: StagedFile) => {
    try {
      await api.deleteStagedFile(f.filename);
      onRefreshStaged();
    } catch (err) {
      onNotify(`Błąd usuwania: ${(err as Error).message}`);
    }
  };

  const handleBatchApply = async () => {
    if (stagedFiles.length === 0) return;
    setApplyingBatch(true);
    try {
      await api.batchUpdateStaged({
        filenames: stagedFiles.map((f) => f.filename),
        artist: batchArtist.trim() || undefined,
        album: batchSingle ? "" : batchAlbum.trim() || undefined,
        year: batchYear.trim() ? Number(batchYear) : undefined,
        is_single: batchSingle ? true : batchAlbum.trim() ? false : undefined,
        auto_number: batchAutoNumber,
      });
      setEdits({});
      onRefreshStaged();
      onNotify(`Zaktualizowano metadane dla ${stagedFiles.length} plików`);
    } catch (err) {
      onNotify(`Błąd aktualizacji: ${(err as Error).message}`);
    } finally {
      setApplyingBatch(false);
    }
  };

  const handleStartProcess = async () => {
    // Auto-save any unsaved inline edits first
    for (const f of stagedFiles) {
      if (edits[f.filename]) {
        await handleSaveRow(f);
      }
    }
    setEdits({});
    try {
      await api.processStaged();
      onNotify("Rozpoczęto transkodowanie do Opus w tle");
    } catch (err) {
      onNotify(`Błąd: ${(err as Error).message}`);
    }
  };

  const isProcessing = jobs.some((j) => j.kind === "process" && j.status === "running");

  return (
    <div className={`page-shell ${hasMiniPlayer ? "has-mini-player" : ""}`}>
      <div className="page-container wide">
        <header className="detail-topbar">
          <div className="view-title-group">
            <button type="button" className="circle-icon-btn" onClick={onBack} title="Wstecz (Esc)">
              <IconArrowBack size={21} />
            </button>
            <div>
              <h1 className="page-heading">Import muzyki</h1>
              <p className="page-sub">
                Pliki audio, foldery, archiwa .zip, .torrent / magnet, YouTube, SoundCloud i wszystko
                wspierane przez yt-dlp
              </p>
            </div>
          </div>
        </header>

        {/* Dropzone */}
        <section
          className={`import-dropzone ${isDragging ? "is-dragging" : ""}`}
          onDragOver={(e) => {
            e.preventDefault();
            setIsDragging(true);
          }}
          onDragLeave={() => setIsDragging(false)}
          onDrop={(e) => {
            e.preventDefault();
            setIsDragging(false);
            if (!window.cecaDesktop?.isNative && e.dataTransfer?.files?.length) {
              void uploadBrowserFiles(e.dataTransfer.files);
            }
          }}
        >
          <div className="dropzone-icon-circle">
            <IconUpload size={28} />
          </div>
          <div className="dropzone-title">Upuść muzykę, folder, .zip albo .torrent</div>
          <div className="dropzone-sub">
            FLAC, MP3, WAV, M4A, OGG, Opus, archiwa ZIP, pliki .torrent — wszystko trafi najpierw do{" "}
            <code>new/</code>, gdzie sprawdzisz tagi przed transkodowaniem do Opus.
          </div>
          <div className="dropzone-actions">
            <button type="button" className="m3-filled-btn" onClick={handleBrowseFiles}>
              <IconMusicNote size={18} />
              <span>Wybierz pliki / ZIP</span>
            </button>
            <button type="button" className="m3-tonal-btn" onClick={handleBrowseFolder}>
              <IconFolder size={18} />
              <span>Wybierz folder</span>
            </button>
            <button type="button" className="m3-tonal-btn" onClick={handleBrowseTorrent}>
              <IconDownload size={18} />
              <span>Plik .torrent</span>
            </button>
          </div>
          <input
            ref={fileInputRef}
            type="file"
            multiple
            accept=".mp3,.flac,.ogg,.opus,.m4a,.wav,.wma,.aac,.aiff,.zip,.torrent"
            style={{ display: "none" }}
            onChange={(e) => {
              if (e.target.files) void uploadBrowserFiles(e.target.files);
              e.target.value = "";
            }}
          />
          <input
            ref={folderInputRef}
            type="file"
            multiple
            webkitdirectory=""
            style={{ display: "none" }}
            onChange={(e) => {
              if (e.target.files) void uploadBrowserFiles(e.target.files);
              e.target.value = "";
            }}
          />
        </section>

        {/* Universal URL / Magnet Download */}
        <section className="import-url-card">
          <div className="import-url-head">
            <IconLink size={20} />
            <div>
              <div className="import-card-title">Pobierz z linku (yt-dlp lub magnet)</div>
              <div className="import-card-sub">
                YouTube, YouTube Music, SoundCloud, Bandcamp, playlisty albo link <code>magnet:?</code>
              </div>
            </div>
          </div>

          <form className="import-url-form" onSubmit={handleUrlSubmit}>
            <input
              type="text"
              className="import-url-input"
              value={urlInput}
              onChange={(e) => setUrlInput(e.target.value)}
              placeholder="https://youtube.com/watch?v=... · https://soundcloud.com/... · magnet:?xt=..."
            />
            <button
              type="submit"
              className="m3-filled-btn"
              disabled={submittingUrl || !urlInput.trim()}
            >
              <IconDownload size={18} />
              <span>{submittingUrl ? "Start…" : "Pobierz"}</span>
            </button>
          </form>
        </section>

        {/* Background Jobs Queue */}
        {jobs.length > 0 && (
          <section className="import-jobs-section">
            <div className="section-row-head">
              <h2 className="section-label">Zadania w tle</h2>
              {jobs.some((j) => j.status !== "running") && (
                <button
                  type="button"
                  className="m3-text-btn"
                  onClick={() => api.clearFinishedJobs()}
                >
                  Wyczyść zakończone
                </button>
              )}
            </div>
            <div className="jobs-list">
              {jobs.map((job) => (
                <div key={job.id} className={`job-card status-${job.status}`}>
                  <div className="job-card-top">
                    <span className="job-kind-pill">{job.kind}</span>
                    <span className="job-title">{job.title}</span>
                    {job.speed && job.status === "running" && (
                      <span className="job-speed">{job.speed}</span>
                    )}
                    {job.status === "running" ? (
                      <button
                        type="button"
                        className="row-mini-btn danger"
                        onClick={() => api.cancelJob(job.id)}
                        title="Anuluj zadanie"
                      >
                        <IconClose size={16} />
                      </button>
                    ) : job.status === "completed" ? (
                      <span className="job-done-icon">
                        <IconCheck size={17} />
                      </span>
                    ) : null}
                  </div>
                  <div className="job-progress-bar">
                    <div
                      className="job-progress-fill"
                      style={{ width: `${Math.max(4, Math.min(100, job.progress))}%` }}
                    />
                  </div>
                  <div className="job-detail">
                    <span>{job.detail}</span>
                    {job.error && <span className="job-error-text">{job.error}</span>}
                  </div>
                </div>
              ))}
            </div>
          </section>
        )}

        {/* Staging `new/` Review Section */}
        {stagedFiles.length > 0 && (
          <section className="staging-section">
            <div className="staging-header">
              <div>
                <h2 className="section-heading">
                  Poczekalnia <code>new/</code> ({stagedFiles.length})
                </h2>
                <p className="page-sub">
                  Sprawdź metadane i oznacz single przed transkodowaniem do Opus i dodaniem do{" "}
                  <code>ceca.db</code>.
                </p>
              </div>
              <button
                type="button"
                className="m3-filled-btn"
                onClick={handleStartProcess}
                disabled={isProcessing}
              >
                <IconPlay size={19} />
                <span>
                  {isProcessing ? "Transkodowanie…" : "Transkoduj do Opus i importuj"}
                </span>
              </button>
            </div>

            {/* Batch Apply Toolbar */}
            {stagedFiles.length > 1 && (
              <div className="batch-bar">
                <div className="batch-bar-title">Zastosuj dla wszystkich ({stagedFiles.length}):</div>
                <div className="batch-bar-fields">
                  <input
                    type="text"
                    className="m3-input compact"
                    value={batchArtist}
                    onChange={(e) => setBatchArtist(e.target.value)}
                    placeholder="Artysta"
                  />
                  <input
                    type="text"
                    className="m3-input compact"
                    value={batchAlbum}
                    onChange={(e) => setBatchAlbum(e.target.value)}
                    placeholder="Album"
                    disabled={batchSingle}
                  />
                  <input
                    type="number"
                    className="m3-input compact narrow"
                    value={batchYear}
                    onChange={(e) => setBatchYear(e.target.value)}
                    placeholder="Rok"
                  />
                  <label className="m3-inline-check">
                    <input
                      type="checkbox"
                      checked={batchSingle}
                      onChange={(e) => setBatchSingle(e.target.checked)}
                    />
                    <span>Single release</span>
                  </label>
                  <label className="m3-inline-check">
                    <input
                      type="checkbox"
                      checked={batchAutoNumber}
                      onChange={(e) => setBatchAutoNumber(e.target.checked)}
                    />
                    <span>Auto # (1..N)</span>
                  </label>
                  <button
                    type="button"
                    className="m3-tonal-btn compact"
                    onClick={handleBatchApply}
                    disabled={applyingBatch}
                  >
                    {applyingBatch ? "Zapis…" : "Zastosuj"}
                  </button>
                </div>
              </div>
            )}

            {/* Staged File Cards */}
            <div className="staged-list">
              {stagedFiles.map((f) => {
                const cur = getRowEdit(f);
                return (
                  <div key={f.filename} className="staged-card">
                    <div className="staged-card-top">
                      <div className="staged-cover-thumb">
                        <img
                          src={stagedCoverUrl(f.filename)}
                          alt=""
                          onError={(e) => {
                            e.currentTarget.style.display = "none";
                          }}
                        />
                        <IconMusicNote size={18} />
                      </div>
                      <div className="staged-file-path">{f.filename}</div>
                      <span className="staged-file-size">{formatBytes(f.size)}</span>
                    </div>

                    <div className="staged-fields-grid">
                      <label className="m3-field">
                        <span>Tytuł</span>
                        <input
                          type="text"
                          className="m3-input compact"
                          value={cur.title}
                          onChange={(e) => setRowField(f, { title: e.target.value })}
                        />
                      </label>
                      <label className="m3-field">
                        <span>Artysta</span>
                        <input
                          type="text"
                          className="m3-input compact"
                          value={cur.artist}
                          onChange={(e) => setRowField(f, { artist: e.target.value })}
                        />
                      </label>
                      <div className="m3-field">
                        <span>Album</span>
                        <div className="album-single-inline">
                          <input
                            type="text"
                            className="m3-input compact"
                            value={cur.isSingle ? "" : cur.album}
                            placeholder={cur.isSingle ? "Single" : "Nazwa albumu"}
                            disabled={cur.isSingle}
                            onChange={(e) => setRowField(f, { album: e.target.value })}
                          />
                          <label className="m3-inline-check">
                            <input
                              type="checkbox"
                              checked={cur.isSingle}
                              onChange={(e) => setRowField(f, { isSingle: e.target.checked })}
                            />
                            <span>Single</span>
                          </label>
                        </div>
                      </div>
                      <label className="m3-field narrow-col">
                        <span>Nr</span>
                        <input
                          type="number"
                          className="m3-input compact"
                          value={cur.trackNumber}
                          onChange={(e) => setRowField(f, { trackNumber: e.target.value })}
                        />
                      </label>
                      <label className="m3-field narrow-col">
                        <span>Rok</span>
                        <input
                          type="number"
                          className="m3-input compact"
                          value={cur.year}
                          onChange={(e) => setRowField(f, { year: e.target.value })}
                        />
                      </label>
                      <div className="staged-row-btns">
                        <button
                          type="button"
                          className="m3-tonal-btn compact"
                          onClick={() => handleSaveRow(f)}
                          title="Zapisz tagi pliku"
                        >
                          <IconSave size={16} />
                          <span>Zapisz</span>
                        </button>
                        <button
                          type="button"
                          className="circle-icon-btn small danger"
                          onClick={() => handleDeleteRow(f)}
                          title="Usuń z poczekalni"
                        >
                          <IconDelete size={16} />
                        </button>
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          </section>
        )}
      </div>
    </div>
  );
};
