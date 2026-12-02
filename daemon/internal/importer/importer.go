package importer

import (
	"archive/zip"
	"bufio"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ceca/daemon/internal/media"
	"github.com/ceca/daemon/internal/organizer"
	"github.com/google/uuid"
)

type JobKind string

const (
	JobKindURL     JobKind = "yt-dlp"
	JobKindTorrent JobKind = "torrent"
	JobKindLocal   JobKind = "local"
	JobKindProcess JobKind = "process"
)

type JobStatus string

const (
	StatusRunning   JobStatus = "running"
	StatusCompleted JobStatus = "completed"
	StatusFailed    JobStatus = "failed"
	StatusCancelled JobStatus = "cancelled"
)

type Job struct {
	ID          string    `json:"id"`
	Kind        JobKind   `json:"kind"`
	Title       string    `json:"title"`
	Status      JobStatus `json:"status"`
	Progress    float64   `json:"progress"` // 0..100
	Detail      string    `json:"detail"`
	Speed       string    `json:"speed,omitempty"`
	Error       string    `json:"error,omitempty"`
	Errors      []string  `json:"errors,omitempty"`
	Processed   int       `json:"processed,omitempty"`
	Failed      int       `json:"failed,omitempty"`
	Total       int       `json:"total,omitempty"`
	CreatedAt   int64     `json:"created_at"`
	CompletedAt int64     `json:"completed_at,omitempty"`
}

type StagedFile struct {
	Filename string          `json:"filename"` // relative to new/
	Size     int64           `json:"size"`
	IsSingle bool            `json:"is_single"`
	Meta     media.AudioMeta `json:"meta"`
}

type StagedBatchUpdate struct {
	Filenames  []string `json:"filenames"`
	Artist     *string  `json:"artist"`
	Album      *string  `json:"album"`
	Year       *int     `json:"year"`
	IsSingle   *bool    `json:"is_single"`
	AutoNumber bool     `json:"auto_number"`
}

type Manager struct {
	mu               sync.Mutex
	org              *organizer.Organizer
	jobs             map[string]*Job
	cancels          map[string]context.CancelFunc
	onUpdate         func(jobs []Job)
	onLibraryChanged func()
	onStagedChanged  func()
}

func NewManager(org *organizer.Organizer, onUpdate func([]Job), onLibraryChanged, onStagedChanged func()) *Manager {
	return &Manager{
		org:              org,
		jobs:             make(map[string]*Job),
		cancels:          make(map[string]context.CancelFunc),
		onUpdate:         onUpdate,
		onLibraryChanged: onLibraryChanged,
		onStagedChanged:  onStagedChanged,
	}
}

func (m *Manager) SetOrganizer(org *organizer.Organizer) {
	m.mu.Lock()
	m.org = org
	m.mu.Unlock()
}

func (m *Manager) Jobs() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobsSnapshotLocked()
}

func (m *Manager) jobsSnapshotLocked() []Job {
	list := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		list = append(list, *j)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt > list[j].CreatedAt
	})
	return list
}

func (m *Manager) broadcastLocked() {
	snap := m.jobsSnapshotLocked()
	cb := m.onUpdate
	if cb != nil {
		go cb(snap)
	}
}

func (m *Manager) createJob(kind JobKind, title string) (*Job, context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	job := &Job{
		ID:        uuid.NewString()[:8],
		Kind:      kind,
		Title:     title,
		Status:    StatusRunning,
		Progress:  0,
		Detail:    "Przygotowywanie…",
		CreatedAt: time.Now().UnixMilli(),
	}
	m.mu.Lock()
	m.jobs[job.ID] = job
	m.cancels[job.ID] = cancel
	m.broadcastLocked()
	m.mu.Unlock()
	return job, ctx
}

func (m *Manager) updateJob(id string, fn func(j *Job)) {
	m.mu.Lock()
	if j, ok := m.jobs[id]; ok {
		fn(j)
		m.broadcastLocked()
	}
	m.mu.Unlock()
}

func (m *Manager) finishJob(id string, status JobStatus, detail string, errMsg string) {
	m.mu.Lock()
	if j, ok := m.jobs[id]; ok {
		if j.Status == StatusCancelled {
			delete(m.cancels, id)
			m.mu.Unlock()
			return
		}
		j.Status = status
		if detail != "" {
			j.Detail = detail
		}
		if errMsg != "" {
			j.Error = errMsg
		}
		if status == StatusCompleted {
			j.Progress = 100
		}
		j.CompletedAt = time.Now().UnixMilli()
		delete(m.cancels, id)
		m.broadcastLocked()
	}
	m.mu.Unlock()
}

func (m *Manager) CancelJob(id string) bool {
	m.mu.Lock()
	cancel, hasCancel := m.cancels[id]
	j, hasJob := m.jobs[id]
	if hasJob && j.Status == StatusRunning {
		j.Status = StatusCancelled
		j.Detail = "Anulowano"
		j.CompletedAt = time.Now().UnixMilli()
	}
	delete(m.cancels, id)
	m.broadcastLocked()
	m.mu.Unlock()

	if hasCancel {
		cancel()
		return true
	}
	return false
}

func (m *Manager) ClearFinishedJobs() {
	m.mu.Lock()
	for id, j := range m.jobs {
		if j.Status != StatusRunning {
			delete(m.jobs, id)
		}
	}
	m.broadcastLocked()
	m.mu.Unlock()
}

func (m *Manager) newDir() string {
	m.mu.Lock()
	dir := filepath.Join(m.org.LibraryDir(), "new")
	m.mu.Unlock()
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// ImportLocalPaths stages local files, folders, .zip archives, and .torrent files into <library>/new/.
func (m *Manager) ImportLocalPaths(paths []string) []Job {
	started := make([]Job, 0)
	regularPaths := make([]string, 0)

	for _, p := range paths {
		clean := strings.TrimSpace(p)
		if clean == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(clean), "magnet:") {
			started = append(started, m.StartTorrentImport(clean))
			continue
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext == ".torrent" {
			started = append(started, m.StartTorrentImport(clean))
			continue
		}
		regularPaths = append(regularPaths, clean)
	}

	if len(regularPaths) > 0 {
		title := filepath.Base(regularPaths[0])
		if len(regularPaths) > 1 {
			title = fmt.Sprintf("%s (+%d)", title, len(regularPaths)-1)
		}
		job, ctx := m.createJob(JobKindLocal, title)
		started = append(started, *job)

		go func() {
			newDir := m.newDir()
			importedCount := 0
			for idx, src := range regularPaths {
				if ctx.Err() != nil {
					return
				}
				m.updateJob(job.ID, func(j *Job) {
					j.Progress = float64(idx) / float64(len(regularPaths)) * 100
					j.Detail = fmt.Sprintf("Importowanie: %s", filepath.Base(src))
				})
				info, err := os.Stat(src)
				if err != nil {
					continue
				}
				if info.IsDir() {
					n, err := copyDirToStaging(ctx, src, filepath.Join(newDir, filepath.Base(src)))
					if err != nil {
						m.finishJob(job.ID, StatusFailed, "Błąd kopiowania folderu", err.Error())
						return
					}
					importedCount += n
				} else if strings.ToLower(filepath.Ext(src)) == ".zip" {
					destSub := filepath.Join(newDir, strings.TrimSuffix(filepath.Base(src), filepath.Ext(src)))
					n, err := ExtractZipSafe(src, destSub)
					if err != nil {
						m.finishJob(job.ID, StatusFailed, "Błąd rozpakowywania ZIP", err.Error())
						return
					}
					importedCount += n
				} else if media.IsAudioFile(src) || isImageOrLyrics(src) {
					dst := filepath.Join(newDir, filepath.Base(src))
					if err := copyFile(src, dst); err != nil {
						m.finishJob(job.ID, StatusFailed, "Błąd kopiowania pliku", err.Error())
						return
					}
					importedCount++
				}
			}
			m.finishJob(job.ID, StatusCompleted, fmt.Sprintf("Dodano %d plików do poczekalni", importedCount), "")
			if m.onStagedChanged != nil {
				m.onStagedChanged()
			}
		}()
	}

	return started
}

// StageUploadedFile handles a single multipart-uploaded file (audio, .zip, or .torrent).
func (m *Manager) StageUploadedFile(relName string, r io.Reader) (*Job, error) {
	cleaned := filepath.Clean(strings.ReplaceAll(relName, "\\", "/"))
	if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return nil, fmt.Errorf("invalid filename")
	}
	newDir := m.newDir()
	ext := strings.ToLower(filepath.Ext(cleaned))

	if ext == ".torrent" {
		tmpDir := filepath.Join(newDir, ".downloads", "torrents")
		if err := os.MkdirAll(tmpDir, 0o755); err != nil {
			return nil, err
		}
		torrentPath := filepath.Join(tmpDir, uuid.NewString()+"_"+filepath.Base(cleaned))
		f, err := os.Create(torrentPath)
		if err != nil {
			return nil, err
		}
		_, copyErr := io.Copy(f, r)
		_ = f.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		job := m.StartTorrentImport(torrentPath)
		return &job, nil
	}

	if ext == ".zip" {
		tmpZip, err := os.CreateTemp("", "ceca-upload-*.zip")
		if err != nil {
			return nil, err
		}
		tmpZipPath := tmpZip.Name()
		_, copyErr := io.Copy(tmpZip, r)
		_ = tmpZip.Close()
		defer os.Remove(tmpZipPath)
		if copyErr != nil {
			return nil, copyErr
		}
		destSub := filepath.Join(newDir, strings.TrimSuffix(filepath.Base(cleaned), ext))
		if _, err := ExtractZipSafe(tmpZipPath, destSub); err != nil {
			return nil, err
		}
		if m.onStagedChanged != nil {
			m.onStagedChanged()
		}
		return nil, nil
	}

	dst := filepath.Join(newDir, cleaned)
	if !strings.HasPrefix(dst, newDir+string(filepath.Separator)) {
		return nil, fmt.Errorf("path escapes staging directory")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(dst)
	if err != nil {
		return nil, err
	}
	_, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		return nil, copyErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if m.onStagedChanged != nil {
		m.onStagedChanged()
	}
	return nil, nil
}

// StartURLImport downloads audio from YouTube, SoundCloud, Bandcamp, or any yt-dlp supported URL.
func (m *Manager) StartURLImport(rawURL string) Job {
	rawURL = strings.TrimSpace(rawURL)
	if strings.HasPrefix(strings.ToLower(rawURL), "magnet:") || strings.HasSuffix(strings.ToLower(rawURL), ".torrent") {
		return m.StartTorrentImport(rawURL)
	}

	job, ctx := m.createJob(JobKindURL, rawURL)

	go func() {
		ytdlpBin := os.Getenv("CECA_YTDLP")
		if ytdlpBin == "" {
			ytdlpBin = "yt-dlp"
		}
		newDir := m.newDir()
		outputTemplate := filepath.Join(newDir, "%(title)s.%(ext)s")

		args := []string{
			"--newline",
			"--no-color",
			"-x",
			"--audio-format", "flac",
			"--audio-quality", "0",
			"--embed-metadata",
			"--embed-thumbnail",
			"--parse-metadata", "title:%(artist)s - %(title)s",
			"--parse-metadata", "title:%(title)s",
			"--progress-template", "CECA_PROG:%(progress._percent_str)s|%(progress._speed_str)s|%(info.title)s",
			"-o", outputTemplate,
			rawURL,
		}

		cmd := exec.CommandContext(ctx, ytdlpBin, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			m.finishJob(job.ID, StatusFailed, "Nie udało się uruchomić yt-dlp", err.Error())
			return
		}
		cmd.Stderr = cmd.Stdout

		if err := cmd.Start(); err != nil {
			m.finishJob(job.ID, StatusFailed, "Brak yt-dlp w PATH", err.Error())
			return
		}

		// Ensure entire process group is killed on cancel
		doneWait := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				if cmd.Process != nil {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
					time.Sleep(400 * time.Millisecond)
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
			case <-doneWait:
			}
		}()

		scanner := bufio.NewScanner(stdout)
		var lastErrLine string
		itemRegex := regexp.MustCompile(`Downloading item (\d+) of (\d+)`)
		var itemPrefix string

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "ERROR:") {
				lastErrLine = strings.TrimPrefix(line, "ERROR:")
			}
			if im := itemRegex.FindStringSubmatch(line); len(im) == 3 {
				itemPrefix = fmt.Sprintf("[%s/%s] ", im[1], im[2])
			}
			if strings.HasPrefix(line, "CECA_PROG:") {
				parts := strings.SplitN(strings.TrimPrefix(line, "CECA_PROG:"), "|", 3)
				if len(parts) >= 2 {
					pctStr := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(parts[0]), "%"))
					pct, _ := strconv.ParseFloat(pctStr, 64)
					speed := strings.TrimSpace(parts[1])
					title := ""
					if len(parts) == 3 {
						title = strings.TrimSpace(parts[2])
					}
					m.updateJob(job.ID, func(j *Job) {
						if pct >= 0 && pct <= 100 {
							j.Progress = pct
						}
						if speed != "" && speed != "NA" && speed != "Unknown B/s" {
							j.Speed = speed
						}
						if title != "" && title != "NA" {
							j.Title = title
							j.Detail = itemPrefix + "Pobieranie: " + title
						} else {
							j.Detail = itemPrefix + "Pobieranie audio…"
						}
					})
				}
			} else if strings.Contains(line, "[ExtractAudio]") {
				m.updateJob(job.ID, func(j *Job) {
					j.Detail = itemPrefix + "Konwersja i zapisywanie metadanych…"
				})
			}
		}

		waitErr := cmd.Wait()
		close(doneWait)

		if ctx.Err() != nil {
			return
		}
		if waitErr != nil {
			errMsg := strings.TrimSpace(lastErrLine)
			if errMsg == "" {
				errMsg = waitErr.Error()
			}
			m.finishJob(job.ID, StatusFailed, "Pobieranie nie powiodło się", errMsg)
			return
		}

		m.finishJob(job.ID, StatusCompleted, "Pobrano — gotowe do sprawdzenia metadanych", "")
		if m.onStagedChanged != nil {
			m.onStagedChanged()
		}
	}()

	return *job
}

var transmissionProgressRegex = regexp.MustCompile(`Progress:\s*([0-9]+(?:\.[0-9]+)?)%.*?(?:\(([^)]+/s)\))?`)

// StartTorrentImport downloads a .torrent file or magnet: URI via transmission-cli,
// automatically stopping as soon as download hits 100% and moving audio+cover files into new/.
func (m *Manager) StartTorrentImport(source string) Job {
	source = strings.TrimSpace(source)
	displayTitle := source
	if !strings.HasPrefix(strings.ToLower(source), "magnet:") {
		displayTitle = filepath.Base(source)
	} else if dnIdx := strings.Index(source, "dn="); dnIdx >= 0 {
		rest := source[dnIdx+3:]
		if amp := strings.Index(rest, "&"); amp >= 0 {
			rest = rest[:amp]
		}
		if decoded := strings.ReplaceAll(rest, "+", " "); decoded != "" {
			displayTitle = decoded
		}
	}

	job, ctx := m.createJob(JobKindTorrent, displayTitle)

	go func() {
		transBin := os.Getenv("CECA_TRANSMISSION")
		if transBin == "" {
			transBin = "transmission-cli"
		}
		newDir := m.newDir()
		workDir := filepath.Join(newDir, ".downloads", "torrent-"+job.ID)
		dlDir := filepath.Join(workDir, "data")
		cfgDir := filepath.Join(workDir, "config")
		doneFlag := filepath.Join(workDir, "done")
		if err := os.MkdirAll(dlDir, 0o755); err != nil {
			m.finishJob(job.ID, StatusFailed, "Błąd katalogu roboczego", err.Error())
			return
		}
		_ = os.MkdirAll(cfgDir, 0o755)
		defer os.RemoveAll(workDir)

		// Finish script executed by transmission-cli the exact instant download finishes.
		// Writes doneFlag and terminates parent transmission-cli cleanly so it does not hang seeding.
		finishScript := filepath.Join(workDir, "finish.sh")
		scriptBody := fmt.Sprintf("#!/bin/sh\ntouch %q\nkill -TERM $PPID 2>/dev/null || true\n", doneFlag)
		if err := os.WriteFile(finishScript, []byte(scriptBody), 0o755); err != nil {
			m.finishJob(job.ID, StatusFailed, "Błąd skryptu zakończenia", err.Error())
			return
		}

		cmd := exec.CommandContext(
			ctx,
			transBin,
			"--config-dir", cfgDir,
			"--download-dir", dlDir,
			"--finish", finishScript,
			"--uplimit", "50",
			source,
		)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			m.finishJob(job.ID, StatusFailed, "Nie udało się uruchomić transmission-cli", err.Error())
			return
		}
		cmd.Stderr = cmd.Stdout

		if err := cmd.Start(); err != nil {
			m.finishJob(job.ID, StatusFailed, "Brak transmission-cli w PATH", err.Error())
			return
		}

		doneWait := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				if cmd.Process != nil {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
					time.Sleep(400 * time.Millisecond)
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
			case <-doneWait:
			}
		}()

		// transmission-cli uses \r to update progress in place; split on both \r and \n
		scanner := bufio.NewScanner(stdout)
		scanner.Split(scanCRLF)
		var lastErr string
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if pm := transmissionProgressRegex.FindStringSubmatch(line); len(pm) >= 2 {
				pct, _ := strconv.ParseFloat(pm[1], 64)
				speed := ""
				if len(pm) >= 3 {
					speed = strings.TrimSpace(pm[2])
				}
				m.updateJob(job.ID, func(j *Job) {
					j.Progress = pct
					j.Speed = speed
					j.Detail = fmt.Sprintf("Pobieranie torrenta (%.1f%%)", pct)
				})
				if pct >= 100.0 {
					// Safety fallback: if finish script hasn't stopped it within 2s, terminate cleanly
					go func(pid int) {
						time.Sleep(2 * time.Second)
						_ = os.WriteFile(doneFlag, []byte("1"), 0o644)
						_ = syscall.Kill(-pid, syscall.SIGTERM)
					}(cmd.Process.Pid)
				}
			} else if strings.Contains(strings.ToLower(line), "error") || strings.Contains(strings.ToLower(line), "failed") {
				lastErr = line
			}
		}

		waitErr := cmd.Wait()
		close(doneWait)

		if ctx.Err() != nil {
			return
		}

		_, doneStatErr := os.Stat(doneFlag)
		if doneStatErr != nil && waitErr != nil {
			msg := lastErr
			if msg == "" {
				msg = waitErr.Error()
			}
			m.finishJob(job.ID, StatusFailed, "Pobieranie torrenta nie powiodło się", msg)
			return
		}

		// Move downloaded audio/cover/lyrics files into new/
		destBase := filepath.Join(newDir, organizer.SanitizeFilename(strings.TrimSuffix(displayTitle, ".torrent")))
		moved, moveErr := copyDirToStaging(context.Background(), dlDir, destBase)
		if moveErr != nil || moved == 0 {
			errStr := "Nie znaleziono plików audio w torrencie"
			if moveErr != nil {
				errStr = moveErr.Error()
			}
			m.finishJob(job.ID, StatusFailed, "Brak plików audio", errStr)
			return
		}

		m.finishJob(job.ID, StatusCompleted, fmt.Sprintf("Pobrano %d plików z torrenta", moved), "")
		if m.onStagedChanged != nil {
			m.onStagedChanged()
		}
	}()

	return *job
}

// StartProcessing transcodes and imports all staged files in <library>/new/ to Opus + ceca.db.
func (m *Manager) StartProcessing() Job {
	// Prevent concurrent process jobs
	m.mu.Lock()
	for _, j := range m.jobs {
		if j.Kind == JobKindProcess && j.Status == StatusRunning {
			copyJob := *j
			m.mu.Unlock()
			return copyJob
		}
	}
	m.mu.Unlock()

	job, ctx := m.createJob(JobKindProcess, "Transkodowanie do Opus")

	go func() {
		m.mu.Lock()
		org := m.org
		m.mu.Unlock()

		res, err := org.ProcessNewDir(ctx, func(p organizer.ProcessProgress) {
			pct := 0.0
			if p.Total > 0 {
				pct = float64(p.Processed+p.Failed) / float64(p.Total) * 100.0
			}
			detail := fmt.Sprintf("%d / %d", p.Processed+p.Failed, p.Total)
			if p.CurrentFile != "" {
				detail = fmt.Sprintf("%s (%d/%d)", p.CurrentFile, p.Processed+p.Failed, p.Total)
			}
			m.updateJob(job.ID, func(j *Job) {
				j.Progress = pct
				j.Detail = detail
				j.Processed = p.Processed
				j.Failed = p.Failed
				j.Total = p.Total
				j.Errors = p.Errors
			})
		})

		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.finishJob(job.ID, StatusFailed, "Błąd przetwarzania", err.Error())
			return
		}
		if res.Failed > 0 && res.Processed == 0 {
			m.finishJob(job.ID, StatusFailed, fmt.Sprintf("Błąd dla %d plików", res.Failed), strings.Join(res.Errors, "; "))
		} else {
			detail := fmt.Sprintf("Zaimportowano %d utworów", res.Processed)
			if res.Failed > 0 {
				detail += fmt.Sprintf(" (%d błędów)", res.Failed)
			}
			m.finishJob(job.ID, StatusCompleted, detail, "")
		}

		if m.onStagedChanged != nil {
			m.onStagedChanged()
		}
		if m.onLibraryChanged != nil {
			m.onLibraryChanged()
		}
	}()

	return *job
}

// --- Staging `new/` review operations ---

func (m *Manager) ListStagedFiles(ctx context.Context) ([]StagedFile, error) {
	newDir := m.newDir()
	files := make([]StagedFile, 0)

	err := filepath.WalkDir(newDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != newDir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !media.IsAudioFile(path) {
			return nil
		}
		rel, err := filepath.Rel(newDir, path)
		if err != nil {
			return nil
		}
		meta, _ := media.ReadMetadata(ctx, path)
		if meta.Title == "" {
			meta.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
		info, _ := d.Info()
		var sz int64
		if info != nil {
			sz = info.Size()
		}
		artist := organizer.ParsePrimaryArtist(meta.Artist)
		isSingle := organizer.IsSingleAlbum(meta.Album, artist)
		files = append(files, StagedFile{
			Filename: filepath.ToSlash(rel),
			Size:     sz,
			IsSingle: isSingle,
			Meta:     meta,
		})
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Filename < files[j].Filename
	})
	return files, nil
}

func (m *Manager) resolveStagedPath(relFilename string) (string, error) {
	newDir := m.newDir()
	cleaned := filepath.Clean(filepath.FromSlash(relFilename))
	if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("invalid staged filename")
	}
	full := filepath.Join(newDir, cleaned)
	if !strings.HasPrefix(full, newDir+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes staging directory")
	}
	return full, nil
}

func (m *Manager) UpdateStagedFile(ctx context.Context, relFilename string, meta media.AudioMeta, isSingle bool) error {
	full, err := m.resolveStagedPath(relFilename)
	if err != nil {
		return err
	}
	if !media.IsAudioFile(full) {
		return fmt.Errorf("not an audio file")
	}
	if isSingle {
		meta.Album = ""
	}
	if err := media.WriteMetadata(ctx, full, meta); err != nil {
		return err
	}
	if m.onStagedChanged != nil {
		m.onStagedChanged()
	}
	return nil
}

func (m *Manager) BatchUpdateStagedFiles(ctx context.Context, upd StagedBatchUpdate) error {
	for i, fn := range upd.Filenames {
		full, err := m.resolveStagedPath(fn)
		if err != nil {
			continue
		}
		meta, _ := media.ReadMetadata(ctx, full)
		if meta.Title == "" {
			meta.Title = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
		}
		if upd.Artist != nil {
			meta.Artist = strings.TrimSpace(*upd.Artist)
		}
		if upd.IsSingle != nil && *upd.IsSingle {
			meta.Album = ""
		} else if upd.Album != nil {
			meta.Album = strings.TrimSpace(*upd.Album)
		}
		if upd.Year != nil {
			if *upd.Year > 0 {
				y := *upd.Year
				meta.Year = &y
			} else {
				meta.Year = nil
			}
		}
		if upd.AutoNumber {
			tn := i + 1
			meta.TrackNumber = &tn
		}
		if err := media.WriteMetadata(ctx, full, meta); err != nil {
			return err
		}
	}
	if m.onStagedChanged != nil {
		m.onStagedChanged()
	}
	return nil
}

func (m *Manager) DeleteStagedFile(relFilename string) error {
	full, err := m.resolveStagedPath(relFilename)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil {
		return err
	}
	if m.onStagedChanged != nil {
		m.onStagedChanged()
	}
	return nil
}

func (m *Manager) ExtractStagedCover(ctx context.Context, relFilename string) ([]byte, error) {
	full, err := m.resolveStagedPath(relFilename)
	if err != nil {
		return nil, err
	}
	if data, err := media.ExtractCover(ctx, full); err == nil && len(data) > 0 {
		return data, nil
	}
	if extCover := media.FindCoverInDir(filepath.Dir(full)); extCover != "" {
		return os.ReadFile(extCover)
	}
	return nil, os.ErrNotExist
}

// ExtractZipSafe extracts audio, cover, and lyrics files from a ZIP archive with strict zip-slip checks.
func ExtractZipSafe(zipPath, destDir string) (int, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer r.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return 0, err
	}
	cleanDest := filepath.Clean(destDir)
	count := 0

	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := filepath.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		target := filepath.Join(cleanDest, name)
		if !strings.HasPrefix(target, cleanDest+string(filepath.Separator)) {
			continue
		}
		if !media.IsAudioFile(target) && !isImageOrLyrics(target) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return count, err
		}
		rc, err := f.Open()
		if err != nil {
			return count, err
		}
		out, err := os.Create(target)
		if err != nil {
			_ = rc.Close()
			return count, err
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		_ = out.Close()
		if copyErr != nil {
			return count, copyErr
		}
		if media.IsAudioFile(target) {
			count++
		}
	}
	return count, nil
}

func copyDirToStaging(ctx context.Context, srcDir, dstDir string) (int, error) {
	count := 0
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ToLower(filepath.Ext(path)) == ".zip" {
			sub := filepath.Join(dstDir, strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())))
			n, err := ExtractZipSafe(path, sub)
			if err == nil {
				count += n
			}
			return nil
		}
		if !media.IsAudioFile(path) && !isImageOrLyrics(path) {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return nil
		}
		target := filepath.Join(dstDir, rel)
		if err := copyFile(path, target); err != nil {
			return err
		}
		if media.IsAudioFile(path) {
			count++
		}
		return nil
	})
	return count, err
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func isImageOrLyrics(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".yaml", ".yml", ".lrc":
		return true
	default:
		return false
	}
}

func scanCRLF(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' || data[i] == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
