package organizer

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ceca/daemon/internal/db"
	"github.com/ceca/daemon/internal/lyrics"
	"github.com/ceca/daemon/internal/media"
	"github.com/ceca/daemon/internal/palette"
	"github.com/google/uuid"
)

type ProcessProgress struct {
	Total       int      `json:"total"`
	Processed   int      `json:"processed"`
	Failed      int      `json:"failed"`
	CurrentFile string   `json:"current_file"`
	Errors      []string `json:"errors"`
}

type TrackOrderItem struct {
	ID          int64 `json:"id"`
	TrackNumber int   `json:"track_number"`
}

type TrackUpdate struct {
	Title       *string `json:"title"`
	Artist      *string `json:"artist"`
	Album       *string `json:"album"`
	IsSingle    *bool   `json:"is_single"`
	TrackNumber *int    `json:"track_number"`
	DiscNumber  *int    `json:"disc_number"`
	Year        *int    `json:"year"`
}

type AlbumUpdate struct {
	Title     *string `json:"title"`
	Artist    *string `json:"artist"`
	Year      *int    `json:"year"`
	IsSingles *bool   `json:"is_singles"`
}

type Organizer struct {
	mu              sync.RWMutex
	libraryDir      string
	bitrate         int
	autoFetchLyrics bool
	db              *db.Database
	palette         *palette.Extractor
}

func New(libraryDir string, bitrate int, autoFetchLyrics bool, pal *palette.Extractor) (*Organizer, error) {
	absDir, err := filepath.Abs(libraryDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, err
	}
	_ = os.MkdirAll(filepath.Join(absDir, "new"), 0o755)

	dbPath := filepath.Join(absDir, "ceca.db")
	_, statErr := os.Stat(dbPath)
	dbExisted := statErr == nil

	database, err := db.Open(dbPath)
	if err != nil {
		return nil, err
	}

	if pal == nil {
		pal = palette.NewExtractor()
	}

	org := &Organizer{
		libraryDir:      absDir,
		bitrate:         bitrate,
		autoFetchLyrics: autoFetchLyrics,
		db:              database,
		palette:         pal,
	}

	stats, err := org.db.GetStats()
	if !dbExisted || (err == nil && stats.TotalTracks == 0) {
		_ = org.RebuildDatabase(context.Background())
	} else {
		_, _ = org.db.VerifyFiles(absDir)
	}

	return org, nil
}

func (o *Organizer) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.db != nil {
		return o.db.Close()
	}
	return nil
}

func (o *Organizer) DB() *db.Database {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.db
}

func (o *Organizer) LibraryDir() string {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.libraryDir
}

func (o *Organizer) Bitrate() int {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.bitrate
}

func (o *Organizer) SetOptions(bitrate int, autoFetchLyrics bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if bitrate >= 32 && bitrate <= 512 {
		o.bitrate = bitrate
	}
	o.autoFetchLyrics = autoFetchLyrics
}

func (o *Organizer) Palette() *palette.Extractor {
	return o.palette
}

// ParsePrimaryArtist mirrors Ceca's existing rule: split on ',' or ';', take first trimmed segment.
func ParsePrimaryArtist(fullArtist string) string {
	for _, sep := range []string{",", ";"} {
		if idx := strings.Index(fullArtist, sep); idx >= 0 {
			fullArtist = fullArtist[:idx]
		}
	}
	trimmed := strings.TrimSpace(fullArtist)
	if trimmed == "" {
		return "Unknown Artist"
	}
	return trimmed
}

// IsSingleAlbum determines if a track belongs to the artist's virtual Singles album.
func IsSingleAlbum(album string, artist string) bool {
	trimmed := strings.TrimSpace(album)
	if trimmed == "" {
		return true
	}
	if strings.HasSuffix(trimmed, " - Single") {
		return true
	}
	if strings.EqualFold(trimmed, "Singles") {
		return true
	}
	if artist != "" && strings.EqualFold(trimmed, artist+" Singles") {
		return true
	}
	return false
}

// SanitizeFilename produces a clean cross-platform filename compatible with Linux & Android storage.
func SanitizeFilename(name string) string {
	replacer := strings.NewReplacer(
		"/", "_",
		"\\", "_",
		":", "_",
		"*", "_",
		"?", "",
		"\"", "",
		"<", "_",
		">", "_",
		"|", "_",
		"\x00", "",
	)
	out := replacer.Replace(strings.TrimSpace(name))
	out = strings.TrimRight(out, ". ")
	if out == "" {
		return "Unknown"
	}
	return out
}

func (o *Organizer) EnrichAlbumsWithAccents(albums []db.AlbumWithTracks) []db.AlbumWithTracks {
	libDir := o.LibraryDir()
	for i := range albums {
		coverAbs := o.ResolveCoverAbsPath(libDir, albums[i].Album.CoverPath, albums[i].Tracks)
		if coverAbs != "" {
			albums[i].Album.Accent = o.palette.Extract(coverAbs)
		}
	}
	return albums
}

func (o *Organizer) ResolveCoverAbsPath(libDir string, coverPath *string, tracks []db.Track) string {
	if coverPath != nil && *coverPath != "" {
		full := filepath.Join(libDir, filepath.FromSlash(*coverPath))
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return full
		}
	}
	if len(tracks) > 0 {
		dir := filepath.Dir(filepath.Join(libDir, filepath.FromSlash(tracks[0].FilePath)))
		for _, name := range []string{"cover.jpg", "cover.png"} {
			full := filepath.Join(dir, name)
			if info, err := os.Stat(full); err == nil && !info.IsDir() {
				return full
			}
		}
	}
	return ""
}

// ProcessFile transcodes a single audio file into Ceca's Opus library layout, extracts cover art,
// optionally fetches synced lyrics from LRCLIB, and indexes into ceca.db.
func (o *Organizer) ProcessFile(ctx context.Context, srcPath string) error {
	meta, err := media.ReadMetadata(ctx, srcPath)
	if err != nil {
		return err
	}

	fullArtist := meta.Artist
	if fullArtist == "" {
		fullArtist = meta.AlbumArtist
	}
	if fullArtist == "" {
		fullArtist = "Unknown Artist"
	}
	artistName := ParsePrimaryArtist(fullArtist)

	trackTitle := strings.TrimSpace(meta.Title)
	if trackTitle == "" {
		base := filepath.Base(srcPath)
		trackTitle = strings.TrimSuffix(base, filepath.Ext(base))
		if trackTitle == "" {
			trackTitle = "Unknown Title"
		}
	}

	isSingle := IsSingleAlbum(meta.Album, artistName)
	albumTitle := strings.TrimSpace(meta.Album)
	if isSingle {
		albumTitle = fmt.Sprintf("%s Singles", artistName)
	}

	libDir := o.LibraryDir()
	bitrate := o.Bitrate()
	o.mu.RLock()
	autoLyrics := o.autoFetchLyrics
	o.mu.RUnlock()

	artistDir := filepath.Join(libDir, SanitizeFilename(artistName))
	destDir := filepath.Join(artistDir, SanitizeFilename(albumTitle))
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	artistID, err := o.db.GetOrCreateArtist(artistName)
	if err != nil {
		return err
	}
	albumID, err := o.db.GetOrCreateAlbum(artistID, albumTitle, isSingle, meta.Year)
	if err != nil {
		return err
	}

	trackNum := 0
	if isSingle {
		maxTN, _ := o.db.GetMaxTrackNumberForAlbum(albumID)
		trackNum = maxTN + 1
	} else if meta.TrackNumber != nil {
		trackNum = *meta.TrackNumber
	}

	trackFilename := fmt.Sprintf("%02d - %s.opus", trackNum, SanitizeFilename(trackTitle))
	destPath := filepath.Join(destDir, trackFilename)

	// Idempotent skip if exact target already exists
	if _, statErr := os.Stat(destPath); statErr == nil {
		return nil
	}

	destMeta := meta
	destMeta.Title = trackTitle
	destMeta.Artist = fullArtist
	destMeta.TrackNumber = &trackNum
	if isSingle {
		destMeta.Album = "Singles"
	} else {
		destMeta.Album = albumTitle
	}
	if destMeta.DiscNumber == nil {
		one := 1
		destMeta.DiscNumber = &one
	}

	if err := media.TranscodeToOpus(ctx, srcPath, destPath, bitrate, &destMeta); err != nil {
		return err
	}

	relPath, err := filepath.Rel(libDir, destPath)
	if err != nil {
		return err
	}
	relPath = filepath.ToSlash(relPath)

	// Cover art: embedded first, then external cover in source dir
	coverPath := filepath.Join(destDir, "cover.jpg")
	if _, statErr := os.Stat(coverPath); os.IsNotExist(statErr) {
		coverSaved := false
		if coverBytes, err := media.ExtractCover(ctx, srcPath); err == nil && len(coverBytes) > 0 {
			if media.SaveCover(coverBytes, coverPath) == nil {
				coverSaved = true
			}
		}
		if !coverSaved {
			if extCover := media.FindCoverInDir(filepath.Dir(srcPath)); extCover != "" {
				if data, err := os.ReadFile(extCover); err == nil {
					if media.SaveCover(data, coverPath) == nil {
						coverSaved = true
					}
				}
			}
		}
		if coverSaved {
			if relCover, err := filepath.Rel(libDir, coverPath); err == nil {
				s := filepath.ToSlash(relCover)
				_ = o.db.UpdateAlbumCover(albumID, &s)
				o.palette.Invalidate(coverPath)
			}
		}
	} else {
		if relCover, err := filepath.Rel(libDir, coverPath); err == nil {
			s := filepath.ToSlash(relCover)
			_ = o.db.UpdateAlbumCover(albumID, &s)
		}
	}

	// Duration from transcoded file for accuracy
	dur := meta.DurationSecs
	if d, err := media.GetDuration(ctx, destPath); err == nil && d > 0 {
		dur = &d
	}

	// Synced lyrics: check adjacent .yaml/.lrc in source dir first, else LRCLIB if enabled
	var lyricsRelPath *string
	lyricsFilename := fmt.Sprintf("%02d - %s.yaml", trackNum, SanitizeFilename(trackTitle))
	lyricsPath := filepath.Join(destDir, lyricsFilename)
	if _, statErr := os.Stat(lyricsPath); statErr == nil {
		if rel, err := filepath.Rel(libDir, lyricsPath); err == nil {
			s := filepath.ToSlash(rel)
			lyricsRelPath = &s
		}
	} else {
		// Check if source had a sidecar .lrc or .yaml
		srcStem := strings.TrimSuffix(srcPath, filepath.Ext(srcPath))
		copiedSidecar := false
		for _, ext := range []string{".yaml", ".lrc"} {
			if data, err := os.ReadFile(srcStem + ext); err == nil {
				parsed := lyrics.Parse(string(data))
				if len(parsed.Lines) > 0 && lyrics.Save(parsed, lyricsPath) == nil {
					if rel, err := filepath.Rel(libDir, lyricsPath); err == nil {
						s := filepath.ToSlash(rel)
						lyricsRelPath = &s
						copiedSidecar = true
					}
					break
				}
			}
		}

		if !copiedSidecar && autoLyrics {
			albumQuery := albumTitle
			if isSingle {
				albumQuery = ""
			}
			if fetched, err := lyrics.FetchBest(ctx, artistName, trackTitle, albumQuery, dur); err == nil && fetched != nil && len(fetched.Lines) > 0 {
				if lyrics.Save(*fetched, lyricsPath) == nil {
					if rel, err := filepath.Rel(libDir, lyricsPath); err == nil {
						s := filepath.ToSlash(rel)
						lyricsRelPath = &s
					}
				}
			}
		}
	}

	_, err = o.db.UpsertTrack(
		albumID,
		trackTitle,
		&trackNum,
		destMeta.DiscNumber,
		dur,
		relPath,
		lyricsRelPath,
	)
	return err
}

// ProcessNewDir processes all audio files inside <library>/new (excluding hidden .downloads dir),
// removing successfully processed files and empty subdirectories.
func (o *Organizer) ProcessNewDir(ctx context.Context, onProgress func(ProcessProgress)) (ProcessProgress, error) {
	newDir := filepath.Join(o.LibraryDir(), "new")
	var progress ProcessProgress
	if _, err := os.Stat(newDir); os.IsNotExist(err) {
		return progress, nil
	}

	audioFiles := make([]string, 0)
	_ = filepath.WalkDir(newDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			// Never touch hidden staging dirs like .downloads
			if path != newDir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if media.IsAudioFile(path) {
			audioFiles = append(audioFiles, path)
		}
		return nil
	})

	progress.Total = len(audioFiles)
	if onProgress != nil {
		onProgress(progress)
	}
	if len(audioFiles) == 0 {
		return progress, nil
	}

	// Process with bounded worker concurrency (3 workers keeps M1 responsive while utilizing cores)
	const maxWorkers = 3
	sem := make(chan struct{}, maxWorkers)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, filePath := range audioFiles {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(fp string) {
			defer wg.Done()
			defer func() { <-sem }()

			mu.Lock()
			progress.CurrentFile = filepath.Base(fp)
			snap := progress
			mu.Unlock()
			if onProgress != nil {
				onProgress(snap)
			}

			err := o.ProcessFile(ctx, fp)

			mu.Lock()
			if err != nil {
				progress.Failed++
				progress.Errors = append(progress.Errors, fmt.Sprintf("%s: %v", filepath.Base(fp), err))
			} else {
				progress.Processed++
				_ = os.Remove(fp)
			}
			snap = progress
			mu.Unlock()
			if onProgress != nil {
				onProgress(snap)
			}
		}(filePath)
	}
	wg.Wait()

	// Clean up empty directories & leftover cover files inside processed folders in new/
	if progress.Failed == 0 {
		cleanupProcessedNewDirs(newDir)
	}

	return progress, nil
}

func cleanupProcessedNewDirs(newDir string) {
	entries, err := os.ReadDir(newDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		full := filepath.Join(newDir, entry.Name())
		if !entry.IsDir() {
			continue
		}
		hasAudio := false
		_ = filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && media.IsAudioFile(p) {
				hasAudio = true
				return filepath.SkipAll
			}
			return nil
		})
		if !hasAudio {
			_ = os.RemoveAll(full)
		}
	}
}

// RebuildDatabase walks the library directory and rebuilds/reconciles ceca.db from .opus files.
func (o *Organizer) RebuildDatabase(ctx context.Context) error {
	libDir := o.LibraryDir()

	return filepath.WalkDir(libDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if path != libDir {
				name := d.Name()
				if name == "new" || strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.ToLower(filepath.Ext(path)) != ".opus" {
			return nil
		}

		meta, err := media.ReadMetadata(ctx, path)
		if err != nil {
			return nil
		}

		relPath, err := filepath.Rel(libDir, path)
		if err != nil {
			return nil
		}
		relPath = filepath.ToSlash(relPath)

		// Infer artist & album from tags, falling back to directory structure
		relParts := strings.Split(relPath, "/")
		fullArtist := meta.Artist
		if fullArtist == "" {
			fullArtist = meta.AlbumArtist
		}
		if fullArtist == "" && len(relParts) >= 3 {
			fullArtist = relParts[0]
		}
		artistName := ParsePrimaryArtist(fullArtist)

		trackTitle := strings.TrimSpace(meta.Title)
		if trackTitle == "" {
			trackTitle = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}

		albumRaw := strings.TrimSpace(meta.Album)
		parentDirName := filepath.Base(filepath.Dir(path))
		isSingle := IsSingleAlbum(albumRaw, artistName) || strings.HasSuffix(parentDirName, " Singles")

		albumTitle := albumRaw
		if isSingle {
			albumTitle = fmt.Sprintf("%s Singles", artistName)
		} else if albumTitle == "" && len(relParts) >= 3 {
			albumTitle = relParts[1]
		}
		if albumTitle == "" {
			albumTitle = fmt.Sprintf("%s Singles", artistName)
			isSingle = true
		}

		artistID, err := o.db.GetOrCreateArtist(artistName)
		if err != nil {
			return nil
		}
		albumID, err := o.db.GetOrCreateAlbum(artistID, albumTitle, isSingle, meta.Year)
		if err != nil {
			return nil
		}

		// Cover in album directory
		coverFile := filepath.Join(filepath.Dir(path), "cover.jpg")
		if info, statErr := os.Stat(coverFile); statErr == nil && !info.IsDir() {
			if relCover, err := filepath.Rel(libDir, coverFile); err == nil {
				s := filepath.ToSlash(relCover)
				_ = o.db.UpdateAlbumCover(albumID, &s)
			}
		}

		// Lyrics sidecar
		var lyricsRel *string
		if existingLyrics := lyrics.ResolveExistingPath(libDir, nil, relPath, trackTitle); existingLyrics != "" {
			if rel, err := filepath.Rel(libDir, existingLyrics); err == nil {
				s := filepath.ToSlash(rel)
				lyricsRel = &s
			}
		}

		_, _ = o.db.UpsertTrack(
			albumID,
			trackTitle,
			meta.TrackNumber,
			meta.DiscNumber,
			meta.DurationSecs,
			relPath,
			lyricsRel,
		)
		return nil
	})
}

// UpdateTrackFullMetadata edits tags, rewrites Vorbis comments on the .opus file,
// safely renames/moves .opus and .yaml on disk (including single <-> album transitions!),
// and updates ceca.db.
func (o *Organizer) UpdateTrackFullMetadata(ctx context.Context, trackID int64, upd TrackUpdate) (*db.Track, error) {
	track, err := o.db.GetTrack(trackID)
	if err != nil {
		return nil, err
	}
	libDir := o.LibraryDir()
	oldAbsPath := filepath.Join(libDir, filepath.FromSlash(track.FilePath))

	curMeta, _ := media.ReadMetadata(ctx, oldAbsPath)

	newTitle := track.Title
	if upd.Title != nil && strings.TrimSpace(*upd.Title) != "" {
		newTitle = strings.TrimSpace(*upd.Title)
	}
	newArtistFull := track.ArtistName
	if curMeta.Artist != "" {
		newArtistFull = curMeta.Artist
	}
	if upd.Artist != nil && strings.TrimSpace(*upd.Artist) != "" {
		newArtistFull = strings.TrimSpace(*upd.Artist)
	}
	primaryArtist := ParsePrimaryArtist(newArtistFull)

	isSingle := track.IsSingles
	if upd.IsSingle != nil {
		isSingle = *upd.IsSingle
	}

	newAlbumTitle := track.AlbumTitle
	if upd.Album != nil {
		val := strings.TrimSpace(*upd.Album)
		if upd.IsSingle == nil && IsSingleAlbum(val, primaryArtist) {
			isSingle = true
		} else if !isSingle && val != "" {
			newAlbumTitle = val
		}
	}
	if isSingle {
		newAlbumTitle = fmt.Sprintf("%s Singles", primaryArtist)
	}

	newTrackNum := track.TrackNumber
	if upd.TrackNumber != nil {
		v := *upd.TrackNumber
		newTrackNum = &v
	}
	newDiscNum := track.DiscNumber
	if upd.DiscNumber != nil && *upd.DiscNumber > 0 {
		newDiscNum = *upd.DiscNumber
	}
	newYear := track.Year
	if upd.Year != nil {
		if *upd.Year > 0 {
			v := *upd.Year
			newYear = &v
		} else {
			newYear = nil
		}
	}

	// Resolve target artist & album in DB
	artistID, err := o.db.GetOrCreateArtist(primaryArtist)
	if err != nil {
		return nil, err
	}
	albumID, err := o.db.GetOrCreateAlbum(artistID, newAlbumTitle, isSingle, newYear)
	if err != nil {
		return nil, err
	}

	// If moved into a singles album and track number isn't explicitly changed, assign next sequential number
	if isSingle && albumID != track.AlbumID && upd.TrackNumber == nil {
		maxTN, _ := o.db.GetMaxTrackNumberForAlbum(albumID)
		nextTN := maxTN + 1
		newTrackNum = &nextTN
	}

	// Write metadata tags to audio file
	writeMeta := curMeta
	writeMeta.Title = newTitle
	writeMeta.Artist = newArtistFull
	writeMeta.TrackNumber = newTrackNum
	writeMeta.DiscNumber = &newDiscNum
	writeMeta.Year = newYear
	if isSingle {
		writeMeta.Album = "Singles"
	} else {
		writeMeta.Album = newAlbumTitle
	}
	if _, statErr := os.Stat(oldAbsPath); statErr == nil {
		if err := media.WriteMetadata(ctx, oldAbsPath, writeMeta); err != nil {
			return nil, err
		}
	}

	// Compute destination path
	targetDir := filepath.Dir(oldAbsPath)
	if albumID != track.AlbumID {
		targetDir = filepath.Join(libDir, SanitizeFilename(primaryArtist), SanitizeFilename(newAlbumTitle))
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, err
		}
	}

	tn := 0
	if newTrackNum != nil {
		tn = *newTrackNum
	}
	newFilename := fmt.Sprintf("%02d - %s.opus", tn, SanitizeFilename(newTitle))
	targetAbsPath := filepath.Join(targetDir, newFilename)

	relTargetPath := track.FilePath
	if targetAbsPath != oldAbsPath {
		if _, statErr := os.Stat(oldAbsPath); statErr == nil {
			if err := moveFileSafe(oldAbsPath, targetAbsPath); err != nil {
				return nil, err
			}
		}
		if rel, err := filepath.Rel(libDir, targetAbsPath); err == nil {
			relTargetPath = filepath.ToSlash(rel)
		}
	}

	// Rename/move lyrics sidecar if present
	relLyricsPath := track.LyricsPath
	if track.LyricsPath != nil && *track.LyricsPath != "" {
		oldLyricsAbs := filepath.Join(libDir, filepath.FromSlash(*track.LyricsPath))
		if _, statErr := os.Stat(oldLyricsAbs); statErr == nil {
			newLyrFilename := fmt.Sprintf("%02d - %s.yaml", tn, SanitizeFilename(newTitle))
			targetLyricsAbs := filepath.Join(targetDir, newLyrFilename)
			if oldLyricsAbs != targetLyricsAbs {
				if err := moveFileSafe(oldLyricsAbs, targetLyricsAbs); err == nil {
					if rel, err := filepath.Rel(libDir, targetLyricsAbs); err == nil {
						s := filepath.ToSlash(rel)
						relLyricsPath = &s
					}
				}
			}
		}
	}

	if err := o.db.UpdateTrackDetails(trackID, albumID, newTitle, newTrackNum, newDiscNum, relTargetPath, relLyricsPath); err != nil {
		return nil, err
	}

	// If track moved to a different album, prune empty source dir and orphaned DB entries
	if albumID != track.AlbumID {
		oldDir := filepath.Dir(oldAbsPath)
		cleanupEmptyDirs(oldDir, libDir)
		_ = o.db.PruneOrphans()
	}

	return o.db.GetTrack(trackID)
}

// UpdateAlbumMetadata edits album title, artist, year, and is_singles, renames album directory if needed,
// updates Opus tags of all tracks, and updates ceca.db.
func (o *Organizer) UpdateAlbumMetadata(ctx context.Context, albumID int64, upd AlbumUpdate) (*db.AlbumWithTracks, error) {
	entry, err := o.db.GetAlbumWithTracks(albumID)
	if err != nil {
		return nil, err
	}
	libDir := o.LibraryDir()

	newArtistName := entry.Album.ArtistName
	if upd.Artist != nil && strings.TrimSpace(*upd.Artist) != "" {
		newArtistName = ParsePrimaryArtist(*upd.Artist)
	}
	isSingles := entry.Album.IsSingles
	if upd.IsSingles != nil {
		isSingles = *upd.IsSingles
	}
	newTitle := entry.Album.Title
	if upd.Title != nil && strings.TrimSpace(*upd.Title) != "" {
		newTitle = strings.TrimSpace(*upd.Title)
	}
	if isSingles && !strings.HasSuffix(newTitle, " Singles") {
		newTitle = fmt.Sprintf("%s Singles", newArtistName)
	}

	newYear := entry.Album.Year
	if upd.Year != nil {
		if *upd.Year > 0 {
			y := *upd.Year
			newYear = &y
		} else {
			newYear = nil
		}
	}

	artistID, err := o.db.GetOrCreateArtist(newArtistName)
	if err != nil {
		return nil, err
	}

	// Determine if directory move is needed
	targetDir := filepath.Join(libDir, SanitizeFilename(newArtistName), SanitizeFilename(newTitle))
	var oldDir string
	if len(entry.Tracks) > 0 {
		oldDir = filepath.Dir(filepath.Join(libDir, filepath.FromSlash(entry.Tracks[0].FilePath)))
	}

	newCoverPath := entry.Album.CoverPath
	if oldDir != "" && oldDir != targetDir {
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, err
		}
		// Move cover.jpg if present
		if entry.Album.CoverPath != nil && *entry.Album.CoverPath != "" {
			oldCover := filepath.Join(libDir, filepath.FromSlash(*entry.Album.CoverPath))
			targetCover := filepath.Join(targetDir, "cover.jpg")
			if _, statErr := os.Stat(oldCover); statErr == nil {
				if moveFileSafe(oldCover, targetCover) == nil {
					if rel, err := filepath.Rel(libDir, targetCover); err == nil {
						s := filepath.ToSlash(rel)
						newCoverPath = &s
						o.palette.Invalidate(oldCover)
						o.palette.Invalidate(targetCover)
					}
				}
			}
		}

		// Move each track & lyrics file
		for _, t := range entry.Tracks {
			oldAudio := filepath.Join(libDir, filepath.FromSlash(t.FilePath))
			targetAudio := filepath.Join(targetDir, filepath.Base(oldAudio))
			newRelAudio := t.FilePath
			if _, statErr := os.Stat(oldAudio); statErr == nil {
				if moveFileSafe(oldAudio, targetAudio) == nil {
					if rel, err := filepath.Rel(libDir, targetAudio); err == nil {
						newRelAudio = filepath.ToSlash(rel)
					}
				}
			}
			newRelLyrics := t.LyricsPath
			if t.LyricsPath != nil && *t.LyricsPath != "" {
				oldLyr := filepath.Join(libDir, filepath.FromSlash(*t.LyricsPath))
				targetLyr := filepath.Join(targetDir, filepath.Base(oldLyr))
				if _, statErr := os.Stat(oldLyr); statErr == nil {
					if moveFileSafe(oldLyr, targetLyr) == nil {
						if rel, err := filepath.Rel(libDir, targetLyr); err == nil {
							s := filepath.ToSlash(rel)
							newRelLyrics = &s
						}
					}
				}
			}
			_ = o.db.UpdateTrackDetails(t.ID, albumID, t.Title, t.TrackNumber, t.DiscNumber, newRelAudio, newRelLyrics)
		}
		cleanupEmptyDirs(oldDir, libDir)
	}

	if err := o.db.UpdateAlbumMetadata(albumID, artistID, newTitle, isSingles, newYear, newCoverPath); err != nil {
		return nil, err
	}

	// Update Vorbis comments on tracks in the album
	updated, err := o.db.GetAlbumWithTracks(albumID)
	if err != nil {
		return nil, err
	}
	albumTag := newTitle
	if isSingles {
		albumTag = "Singles"
	}
	for _, t := range updated.Tracks {
		absPath := filepath.Join(libDir, filepath.FromSlash(t.FilePath))
		if _, statErr := os.Stat(absPath); statErr != nil {
			continue
		}
		m, _ := media.ReadMetadata(ctx, absPath)
		m.Title = t.Title
		m.Artist = newArtistName
		m.Album = albumTag
		m.Year = newYear
		m.TrackNumber = t.TrackNumber
		dn := t.DiscNumber
		m.DiscNumber = &dn
		_ = media.WriteMetadata(ctx, absPath, m)
	}

	_ = o.db.PruneOrphans()
	return o.db.GetAlbumWithTracks(albumID)
}

func (o *Organizer) UploadAlbumCover(albumID int64, imageBytes []byte) (*db.AlbumWithTracks, error) {
	entry, err := o.db.GetAlbumWithTracks(albumID)
	if err != nil {
		return nil, err
	}
	if len(entry.Tracks) == 0 {
		return nil, fmt.Errorf("album has no tracks")
	}
	libDir := o.LibraryDir()
	albumDir := filepath.Dir(filepath.Join(libDir, filepath.FromSlash(entry.Tracks[0].FilePath)))
	coverAbs := filepath.Join(albumDir, "cover.jpg")
	if err := media.SaveCover(imageBytes, coverAbs); err != nil {
		return nil, err
	}
	relCover, err := filepath.Rel(libDir, coverAbs)
	if err != nil {
		return nil, err
	}
	s := filepath.ToSlash(relCover)
	if err := o.db.UpdateAlbumCover(albumID, &s); err != nil {
		return nil, err
	}
	o.palette.Invalidate(coverAbs)
	updated, err := o.db.GetAlbumWithTracks(albumID)
	if err != nil {
		return nil, err
	}
	updated.Album.Accent = o.palette.Extract(coverAbs)
	return updated, nil
}

// ReorderAlbumTracks performs a collision-free two-phase rename of .opus & .yaml files
// and updates Opus track tags and ceca.db.
func (o *Organizer) ReorderAlbumTracks(ctx context.Context, albumID int64, orders []TrackOrderItem) (*db.AlbumWithTracks, error) {
	entry, err := o.db.GetAlbumWithTracks(albumID)
	if err != nil {
		return nil, err
	}
	libDir := o.LibraryDir()

	byID := make(map[int64]db.Track, len(entry.Tracks))
	for _, t := range entry.Tracks {
		byID[t.ID] = t
	}

	type renamePlan struct {
		track       db.Track
		newTN       int
		oldAudio    string
		tmpAudio    string
		targetAudio string
		relAudio    string
		oldLyrics   string
		tmpLyrics   string
		targetLyr   string
		relLyrics   *string
	}

	plans := make([]renamePlan, 0, len(orders))
	for _, item := range orders {
		t, ok := byID[item.ID]
		if !ok {
			continue
		}
		oldAudio := filepath.Join(libDir, filepath.FromSlash(t.FilePath))
		albumDir := filepath.Dir(oldAudio)
		newAudioName := fmt.Sprintf("%02d - %s.opus", item.TrackNumber, SanitizeFilename(t.Title))
		targetAudio := filepath.Join(albumDir, newAudioName)
		relAudio, _ := filepath.Rel(libDir, targetAudio)

		plan := renamePlan{
			track:       t,
			newTN:       item.TrackNumber,
			oldAudio:    oldAudio,
			tmpAudio:    filepath.Join(albumDir, fmt.Sprintf(".tmp_reorder_%d_%s.opus", t.ID, uuid.NewString())),
			targetAudio: targetAudio,
			relAudio:    filepath.ToSlash(relAudio),
			relLyrics:   t.LyricsPath,
		}

		if t.LyricsPath != nil && *t.LyricsPath != "" {
			oldLyr := filepath.Join(libDir, filepath.FromSlash(*t.LyricsPath))
			if _, statErr := os.Stat(oldLyr); statErr == nil {
				newLyrName := fmt.Sprintf("%02d - %s.yaml", item.TrackNumber, SanitizeFilename(t.Title))
				targetLyr := filepath.Join(albumDir, newLyrName)
				relLyr, _ := filepath.Rel(libDir, targetLyr)
				s := filepath.ToSlash(relLyr)
				plan.oldLyrics = oldLyr
				plan.tmpLyrics = filepath.Join(albumDir, fmt.Sprintf(".tmp_reorder_lyr_%d_%s.yaml", t.ID, uuid.NewString()))
				plan.targetLyr = targetLyr
				plan.relLyrics = &s
			}
		}

		// Update Opus track number tag before rename
		if _, statErr := os.Stat(oldAudio); statErr == nil {
			if m, err := media.ReadMetadata(ctx, oldAudio); err == nil {
				tn := item.TrackNumber
				m.TrackNumber = &tn
				_ = media.WriteMetadata(ctx, oldAudio, m)
			}
		}

		plans = append(plans, plan)
	}

	// Phase 1: move to temporary names
	for _, p := range plans {
		if _, statErr := os.Stat(p.oldAudio); statErr == nil {
			if err := os.Rename(p.oldAudio, p.tmpAudio); err != nil {
				return nil, err
			}
		}
		if p.oldLyrics != "" {
			if err := os.Rename(p.oldLyrics, p.tmpLyrics); err != nil {
				return nil, err
			}
		}
	}

	// Phase 2: move to final names and update DB
	for _, p := range plans {
		if _, statErr := os.Stat(p.tmpAudio); statErr == nil {
			if err := os.Rename(p.tmpAudio, p.targetAudio); err != nil {
				return nil, err
			}
		}
		if p.tmpLyrics != "" {
			if _, statErr := os.Stat(p.tmpLyrics); statErr == nil {
				if err := os.Rename(p.tmpLyrics, p.targetLyr); err != nil {
					return nil, err
				}
			}
		}
		tn := p.newTN
		if err := o.db.UpdateTrackDetails(p.track.ID, albumID, p.track.Title, &tn, p.track.DiscNumber, p.relAudio, p.relLyrics); err != nil {
			return nil, err
		}
	}

	return o.db.GetAlbumWithTracks(albumID)
}

func (o *Organizer) DeleteTrack(trackID int64) error {
	track, err := o.db.GetTrack(trackID)
	if err != nil {
		return err
	}
	libDir := o.LibraryDir()
	audioAbs := filepath.Join(libDir, filepath.FromSlash(track.FilePath))
	albumDir := filepath.Dir(audioAbs)
	_ = os.Remove(audioAbs)

	if track.LyricsPath != nil && *track.LyricsPath != "" {
		_ = os.Remove(filepath.Join(libDir, filepath.FromSlash(*track.LyricsPath)))
	}
	if err := o.db.DeleteTrack(trackID); err != nil {
		return err
	}
	cleanupEmptyDirs(albumDir, libDir)
	return nil
}

func (o *Organizer) DeleteAlbum(albumID int64) error {
	entry, err := o.db.GetAlbumWithTracks(albumID)
	if err != nil {
		return err
	}
	libDir := o.LibraryDir()
	var albumDir string
	for _, t := range entry.Tracks {
		p := filepath.Join(libDir, filepath.FromSlash(t.FilePath))
		if albumDir == "" {
			albumDir = filepath.Dir(p)
		}
		_ = os.Remove(p)
		if t.LyricsPath != nil && *t.LyricsPath != "" {
			_ = os.Remove(filepath.Join(libDir, filepath.FromSlash(*t.LyricsPath)))
		}
	}
	if entry.Album.CoverPath != nil && *entry.Album.CoverPath != "" {
		c := filepath.Join(libDir, filepath.FromSlash(*entry.Album.CoverPath))
		_ = os.Remove(c)
		o.palette.Invalidate(c)
	}
	if albumDir != "" {
		cleanupEmptyDirs(albumDir, libDir)
	}
	return o.db.DeleteAlbum(albumID)
}

func moveFileSafe(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return err
	}
	return os.Remove(src)
}

func cleanupEmptyDirs(dir string, stopAt string) {
	cleanStop := filepath.Clean(stopAt)
	cur := filepath.Clean(dir)
	for cur != cleanStop && strings.HasPrefix(cur, cleanStop+string(filepath.Separator)) {
		entries, err := os.ReadDir(cur)
		if err != nil || len(entries) > 0 {
			break
		}
		_ = os.Remove(cur)
		cur = filepath.Dir(cur)
	}
}
