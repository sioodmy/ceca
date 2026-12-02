package db

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

type Artist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type AlbumAccent struct {
	Seed      string `json:"seed"`
	Secondary string `json:"secondary"`
}

type Album struct {
	ID                int64        `json:"id"`
	ArtistID          int64        `json:"artist_id"`
	ArtistName        string       `json:"artist_name"`
	Title             string       `json:"title"`
	IsSingles         bool         `json:"is_singles"`
	CoverPath         *string      `json:"cover_path"`
	Year              *int         `json:"year"`
	TrackCount        int          `json:"track_count"`
	TotalDurationSecs float64      `json:"total_duration_secs"`
	Accent            *AlbumAccent `json:"accent,omitempty"`
}

type Track struct {
	ID           int64    `json:"id"`
	AlbumID      int64    `json:"album_id"`
	ArtistID     int64    `json:"artist_id,omitempty"`
	ArtistName   string   `json:"artist_name"`
	AlbumTitle   string   `json:"album_title"`
	IsSingles    bool     `json:"is_singles"`
	CoverPath    *string  `json:"cover_path"`
	Year         *int     `json:"year"`
	Title        string   `json:"title"`
	TrackNumber  *int     `json:"track_number"`
	DiscNumber   int      `json:"disc_number"`
	DurationSecs *float64 `json:"duration_secs"`
	FilePath     string   `json:"file_path"`
	LyricsPath   *string  `json:"lyrics_path"`
	HasLyrics    bool     `json:"has_lyrics"`
}

type AlbumWithTracks struct {
	Album  Album   `json:"album"`
	Tracks []Track `json:"tracks"`
}

type LibraryStats struct {
	TotalArtists      int64   `json:"total_artists"`
	TotalAlbums       int64   `json:"total_albums"`
	TotalTracks       int64   `json:"total_tracks"`
	TotalDurationSecs float64 `json:"total_duration_secs"`
}

type Database struct {
	mu   sync.RWMutex
	conn *sql.DB
	path string
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS artists (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS albums (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	artist_id INTEGER NOT NULL,
	title TEXT NOT NULL,
	is_singles INTEGER NOT NULL DEFAULT 0,
	cover_path TEXT,
	year INTEGER,
	FOREIGN KEY (artist_id) REFERENCES artists(id),
	UNIQUE(artist_id, title)
);
CREATE TABLE IF NOT EXISTS tracks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	album_id INTEGER NOT NULL,
	title TEXT NOT NULL,
	track_number INTEGER,
	disc_number INTEGER DEFAULT 1,
	duration_secs REAL,
	file_path TEXT NOT NULL UNIQUE,
	lyrics_path TEXT,
	FOREIGN KEY (album_id) REFERENCES albums(id)
);
`

func Open(dbPath string) (*Database, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}

	// Keep DELETE journal mode so ceca.db remains a single self-contained file
	// friendly to Syncthing and Android's CecaDatabaseReader.
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=journal_mode(DELETE)", dbPath)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)

	if _, err := conn.Exec(schemaSQL); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("init ceca.db schema: %w", err)
	}

	return &Database{
		conn: conn,
		path: dbPath,
	}, nil
}

func (d *Database) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn == nil {
		return nil
	}
	return d.conn.Close()
}

func (d *Database) Path() string {
	return d.path
}

func (d *Database) GetOrCreateArtist(name string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.getOrCreateArtistLocked(name)
}

func (d *Database) getOrCreateArtistLocked(name string) (int64, error) {
	var id int64
	err := d.conn.QueryRow(`SELECT id FROM artists WHERE name = ?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := d.conn.Exec(`INSERT INTO artists (name) VALUES (?)`, name)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *Database) GetOrCreateAlbum(artistID int64, title string, isSingles bool, year *int) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.getOrCreateAlbumLocked(artistID, title, isSingles, year)
}

func (d *Database) getOrCreateAlbumLocked(artistID int64, title string, isSingles bool, year *int) (int64, error) {
	var id int64
	var existingYear sql.NullInt64
	var existingSingles int
	err := d.conn.QueryRow(
		`SELECT id, year, is_singles FROM albums WHERE artist_id = ? AND title = ?`,
		artistID, title,
	).Scan(&id, &existingYear, &existingSingles)
	if err == nil {
		if year != nil && *year > 0 && !existingYear.Valid {
			_, _ = d.conn.Exec(`UPDATE albums SET year = ? WHERE id = ?`, *year, id)
		}
		if isSingles && existingSingles == 0 {
			_, _ = d.conn.Exec(`UPDATE albums SET is_singles = 1 WHERE id = ?`, id)
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	singlesInt := 0
	if isSingles {
		singlesInt = 1
	}
	var yearVal any
	if year != nil && *year > 0 {
		yearVal = *year
	}
	res, err := d.conn.Exec(
		`INSERT INTO albums (artist_id, title, is_singles, year) VALUES (?, ?, ?, ?)`,
		artistID, title, singlesInt, yearVal,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *Database) UpsertTrack(
	albumID int64,
	title string,
	trackNumber *int,
	discNumber *int,
	durationSecs *float64,
	filePath string,
	lyricsPath *string,
) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	disc := 1
	if discNumber != nil && *discNumber > 0 {
		disc = *discNumber
	}

	var id int64
	err := d.conn.QueryRow(`SELECT id FROM tracks WHERE file_path = ?`, filePath).Scan(&id)
	if err == nil {
		_, err = d.conn.Exec(
			`UPDATE tracks SET album_id = ?, title = ?, track_number = ?, disc_number = ?, duration_secs = ?, lyrics_path = ? WHERE id = ?`,
			albumID, title, trackNumber, disc, durationSecs, lyricsPath, id,
		)
		return id, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	res, err := d.conn.Exec(
		`INSERT INTO tracks (album_id, title, track_number, disc_number, duration_secs, file_path, lyrics_path) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		albumID, title, trackNumber, disc, durationSecs, filePath, lyricsPath,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *Database) UpdateAlbumCover(albumID int64, coverPath *string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.conn.Exec(`UPDATE albums SET cover_path = ? WHERE id = ?`, coverPath, albumID)
	return err
}

func (d *Database) UpdateAlbumMetadata(albumID int64, artistID int64, title string, isSingles bool, year *int, coverPath *string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	singlesInt := 0
	if isSingles {
		singlesInt = 1
	}
	var yearVal any
	if year != nil && *year > 0 {
		yearVal = *year
	}
	_, err := d.conn.Exec(
		`UPDATE albums SET artist_id = ?, title = ?, is_singles = ?, year = ?, cover_path = ? WHERE id = ?`,
		artistID, title, singlesInt, yearVal, coverPath, albumID,
	)
	return err
}

func (d *Database) UpdateTrackDetails(
	id int64,
	albumID int64,
	title string,
	trackNumber *int,
	discNumber int,
	filePath string,
	lyricsPath *string,
) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if discNumber < 1 {
		discNumber = 1
	}
	_, err := d.conn.Exec(
		`UPDATE tracks SET album_id = ?, title = ?, track_number = ?, disc_number = ?, file_path = ?, lyrics_path = ? WHERE id = ?`,
		albumID, title, trackNumber, discNumber, filePath, lyricsPath, id,
	)
	return err
}

func (d *Database) UpdateTrackLyricsPath(id int64, lyricsPath *string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.conn.Exec(`UPDATE tracks SET lyrics_path = ? WHERE id = ?`, lyricsPath, id)
	return err
}

func (d *Database) DeleteTrack(id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, err := d.conn.Exec(`DELETE FROM tracks WHERE id = ?`, id); err != nil {
		return err
	}
	return d.pruneOrphansLocked()
}

func (d *Database) DeleteAlbum(id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, err := d.conn.Exec(`DELETE FROM tracks WHERE album_id = ?`, id); err != nil {
		return err
	}
	if _, err := d.conn.Exec(`DELETE FROM albums WHERE id = ?`, id); err != nil {
		return err
	}
	return d.pruneOrphansLocked()
}

func (d *Database) PruneOrphans() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pruneOrphansLocked()
}

func (d *Database) pruneOrphansLocked() error {
	if _, err := d.conn.Exec(`DELETE FROM albums WHERE id NOT IN (SELECT DISTINCT album_id FROM tracks)`); err != nil {
		return err
	}
	if _, err := d.conn.Exec(`DELETE FROM artists WHERE id NOT IN (SELECT DISTINCT artist_id FROM albums)`); err != nil {
		return err
	}
	return nil
}

func (d *Database) GetMaxTrackNumberForAlbum(albumID int64) (int, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var max sql.NullInt64
	err := d.conn.QueryRow(`SELECT MAX(track_number) FROM tracks WHERE album_id = ?`, albumID).Scan(&max)
	if err != nil {
		return 0, err
	}
	if !max.Valid {
		return 0, nil
	}
	return int(max.Int64), nil
}

func (d *Database) GetAllAlbumsWithTracks() ([]AlbumWithTracks, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	albumRows, err := d.conn.Query(`
		SELECT al.id, al.artist_id, a.name, al.title, al.is_singles, al.cover_path, al.year
		FROM albums al
		JOIN artists a ON al.artist_id = a.id
		ORDER BY al.id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer albumRows.Close()

	albumOrder := make([]int64, 0, 64)
	albumMap := make(map[int64]*AlbumWithTracks, 64)

	for albumRows.Next() {
		var al Album
		var isSingles int
		var coverPath sql.NullString
		var year sql.NullInt64
		if err := albumRows.Scan(&al.ID, &al.ArtistID, &al.ArtistName, &al.Title, &isSingles, &coverPath, &year); err != nil {
			return nil, err
		}
		al.IsSingles = isSingles != 0
		if coverPath.Valid && coverPath.String != "" {
			s := coverPath.String
			al.CoverPath = &s
		}
		if year.Valid && year.Int64 > 0 {
			y := int(year.Int64)
			al.Year = &y
		}
		albumOrder = append(albumOrder, al.ID)
		albumMap[al.ID] = &AlbumWithTracks{
			Album:  al,
			Tracks: make([]Track, 0),
		}
	}
	if err := albumRows.Err(); err != nil {
		return nil, err
	}

	trackRows, err := d.conn.Query(`
		SELECT t.id, t.album_id, t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path
		FROM tracks t
		ORDER BY t.album_id, COALESCE(t.disc_number, 1), COALESCE(t.track_number, 0), t.id
	`)
	if err != nil {
		return nil, err
	}
	defer trackRows.Close()

	for trackRows.Next() {
		var t Track
		var tn sql.NullInt64
		var dn sql.NullInt64
		var dur sql.NullFloat64
		var lp sql.NullString
		if err := trackRows.Scan(&t.ID, &t.AlbumID, &t.Title, &tn, &dn, &dur, &t.FilePath, &lp); err != nil {
			return nil, err
		}
		entry, ok := albumMap[t.AlbumID]
		if !ok {
			continue
		}
		t.ArtistID = entry.Album.ArtistID
		t.ArtistName = entry.Album.ArtistName
		t.AlbumTitle = entry.Album.Title
		t.IsSingles = entry.Album.IsSingles
		t.CoverPath = entry.Album.CoverPath
		t.Year = entry.Album.Year
		if tn.Valid {
			v := int(tn.Int64)
			t.TrackNumber = &v
		}
		t.DiscNumber = 1
		if dn.Valid && dn.Int64 > 0 {
			t.DiscNumber = int(dn.Int64)
		}
		if dur.Valid {
			v := dur.Float64
			t.DurationSecs = &v
			entry.Album.TotalDurationSecs += v
		}
		if lp.Valid && lp.String != "" {
			s := lp.String
			t.LyricsPath = &s
			t.HasLyrics = true
		}
		entry.Tracks = append(entry.Tracks, t)
		entry.Album.TrackCount = len(entry.Tracks)
	}
	if err := trackRows.Err(); err != nil {
		return nil, err
	}

	result := make([]AlbumWithTracks, 0, len(albumOrder))
	for _, id := range albumOrder {
		entry := albumMap[id]
		if len(entry.Tracks) > 0 {
			result = append(result, *entry)
		}
	}
	return result, nil
}

func (d *Database) GetAlbumWithTracks(albumID int64) (*AlbumWithTracks, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	var al Album
	var isSingles int
	var coverPath sql.NullString
	var year sql.NullInt64
	err := d.conn.QueryRow(`
		SELECT al.id, al.artist_id, a.name, al.title, al.is_singles, al.cover_path, al.year
		FROM albums al
		JOIN artists a ON al.artist_id = a.id
		WHERE al.id = ?
	`, albumID).Scan(&al.ID, &al.ArtistID, &al.ArtistName, &al.Title, &isSingles, &coverPath, &year)
	if err != nil {
		return nil, err
	}
	al.IsSingles = isSingles != 0
	if coverPath.Valid && coverPath.String != "" {
		s := coverPath.String
		al.CoverPath = &s
	}
	if year.Valid && year.Int64 > 0 {
		y := int(year.Int64)
		al.Year = &y
	}

	rows, err := d.conn.Query(`
		SELECT t.id, t.album_id, t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path
		FROM tracks t
		WHERE t.album_id = ?
		ORDER BY COALESCE(t.disc_number, 1), COALESCE(t.track_number, 0), t.id
	`, albumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tracks := make([]Track, 0)
	for rows.Next() {
		var t Track
		var tn sql.NullInt64
		var dn sql.NullInt64
		var dur sql.NullFloat64
		var lp sql.NullString
		if err := rows.Scan(&t.ID, &t.AlbumID, &t.Title, &tn, &dn, &dur, &t.FilePath, &lp); err != nil {
			return nil, err
		}
		t.ArtistID = al.ArtistID
		t.ArtistName = al.ArtistName
		t.AlbumTitle = al.Title
		t.IsSingles = al.IsSingles
		t.CoverPath = al.CoverPath
		t.Year = al.Year
		if tn.Valid {
			v := int(tn.Int64)
			t.TrackNumber = &v
		}
		t.DiscNumber = 1
		if dn.Valid && dn.Int64 > 0 {
			t.DiscNumber = int(dn.Int64)
		}
		if dur.Valid {
			v := dur.Float64
			t.DurationSecs = &v
			al.TotalDurationSecs += v
		}
		if lp.Valid && lp.String != "" {
			s := lp.String
			t.LyricsPath = &s
			t.HasLyrics = true
		}
		tracks = append(tracks, t)
	}
	al.TrackCount = len(tracks)
	return &AlbumWithTracks{Album: al, Tracks: tracks}, nil
}

func (d *Database) GetTrack(trackID int64) (*Track, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	var t Track
	var tn sql.NullInt64
	var dn sql.NullInt64
	var dur sql.NullFloat64
	var lp sql.NullString
	var isSingles int
	var coverPath sql.NullString
	var year sql.NullInt64
	err := d.conn.QueryRow(`
		SELECT t.id, t.album_id, al.artist_id, a.name, al.title, al.is_singles, al.cover_path, al.year,
		       t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path
		FROM tracks t
		JOIN albums al ON t.album_id = al.id
		JOIN artists a ON al.artist_id = a.id
		WHERE t.id = ?
	`, trackID).Scan(
		&t.ID, &t.AlbumID, &t.ArtistID, &t.ArtistName, &t.AlbumTitle, &isSingles, &coverPath, &year,
		&t.Title, &tn, &dn, &dur, &t.FilePath, &lp,
	)
	if err != nil {
		return nil, err
	}
	t.IsSingles = isSingles != 0
	if coverPath.Valid && coverPath.String != "" {
		s := coverPath.String
		t.CoverPath = &s
	}
	if year.Valid && year.Int64 > 0 {
		y := int(year.Int64)
		t.Year = &y
	}
	if tn.Valid {
		v := int(tn.Int64)
		t.TrackNumber = &v
	}
	t.DiscNumber = 1
	if dn.Valid && dn.Int64 > 0 {
		t.DiscNumber = int(dn.Int64)
	}
	if dur.Valid {
		v := dur.Float64
		t.DurationSecs = &v
	}
	if lp.Valid && lp.String != "" {
		s := lp.String
		t.LyricsPath = &s
		t.HasLyrics = true
	}
	return &t, nil
}

func (d *Database) GetSingleTracks() ([]Track, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	rows, err := d.conn.Query(`
		SELECT t.id, t.album_id, al.artist_id, a.name, al.title, al.cover_path, al.year,
		       t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path
		FROM tracks t
		JOIN albums al ON t.album_id = al.id
		JOIN artists a ON al.artist_id = a.id
		WHERE al.is_singles = 1
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tracks := make([]Track, 0)
	for rows.Next() {
		var t Track
		var tn sql.NullInt64
		var dn sql.NullInt64
		var dur sql.NullFloat64
		var lp sql.NullString
		var coverPath sql.NullString
		var year sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.AlbumID, &t.ArtistID, &t.ArtistName, &t.AlbumTitle, &coverPath, &year,
			&t.Title, &tn, &dn, &dur, &t.FilePath, &lp,
		); err != nil {
			return nil, err
		}
		t.IsSingles = true
		if coverPath.Valid && coverPath.String != "" {
			s := coverPath.String
			t.CoverPath = &s
		}
		if year.Valid && year.Int64 > 0 {
			y := int(year.Int64)
			t.Year = &y
		}
		if tn.Valid {
			v := int(tn.Int64)
			t.TrackNumber = &v
		}
		t.DiscNumber = 1
		if dn.Valid && dn.Int64 > 0 {
			t.DiscNumber = int(dn.Int64)
		}
		if dur.Valid {
			v := dur.Float64
			t.DurationSecs = &v
		}
		if lp.Valid && lp.String != "" {
			s := lp.String
			t.LyricsPath = &s
			t.HasLyrics = true
		}
		tracks = append(tracks, t)
	}
	return tracks, nil
}

func (d *Database) GetAllArtists() ([]Artist, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	rows, err := d.conn.Query(`SELECT id, name FROM artists ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	artists := make([]Artist, 0)
	for rows.Next() {
		var a Artist
		if err := rows.Scan(&a.ID, &a.Name); err != nil {
			return nil, err
		}
		artists = append(artists, a)
	}
	return artists, nil
}

func (d *Database) GetStats() (LibraryStats, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	var stats LibraryStats
	var dur sql.NullFloat64
	if err := d.conn.QueryRow(`SELECT COUNT(*) FROM artists`).Scan(&stats.TotalArtists); err != nil {
		return stats, err
	}
	if err := d.conn.QueryRow(`SELECT COUNT(*) FROM albums`).Scan(&stats.TotalAlbums); err != nil {
		return stats, err
	}
	if err := d.conn.QueryRow(`SELECT COUNT(*), SUM(duration_secs) FROM tracks`).Scan(&stats.TotalTracks, &dur); err != nil {
		return stats, err
	}
	if dur.Valid {
		stats.TotalDurationSecs = dur.Float64
	}
	return stats, nil
}

// VerifyFiles removes DB rows whose .opus files no longer exist on disk,
// and repairs broken lyrics_path / cover_path pointers.
func (d *Database) VerifyFiles(libraryDir string) (removed int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	type rowInfo struct {
		id         int64
		filePath   string
		lyricsPath sql.NullString
	}

	rows, err := d.conn.Query(`SELECT id, file_path, lyrics_path FROM tracks`)
	if err != nil {
		return 0, err
	}
	var all []rowInfo
	for rows.Next() {
		var r rowInfo
		if err := rows.Scan(&r.id, &r.filePath, &r.lyricsPath); err != nil {
			rows.Close()
			return 0, err
		}
		all = append(all, r)
	}
	rows.Close()

	// Safety guard: if DB has tracks and ZERO of them exist on disk, the drive/mount is likely offline.
	if len(all) > 0 {
		existing := 0
		for _, r := range all {
			if _, statErr := os.Stat(filepath.Join(libraryDir, filepath.FromSlash(r.filePath))); statErr == nil {
				existing++
			}
		}
		if existing == 0 {
			return 0, nil
		}
	}

	for _, r := range all {
		fullPath := filepath.Join(libraryDir, filepath.FromSlash(r.filePath))
		if _, statErr := os.Stat(fullPath); errors.Is(statErr, os.ErrNotExist) {
			if _, delErr := d.conn.Exec(`DELETE FROM tracks WHERE id = ?`, r.id); delErr == nil {
				removed++
			}
			continue
		}
		if r.lyricsPath.Valid && r.lyricsPath.String != "" {
			fullLyrics := filepath.Join(libraryDir, filepath.FromSlash(r.lyricsPath.String))
			if _, statErr := os.Stat(fullLyrics); errors.Is(statErr, os.ErrNotExist) {
				_, _ = d.conn.Exec(`UPDATE tracks SET lyrics_path = NULL WHERE id = ?`, r.id)
			}
		}
	}

	if removed > 0 {
		_ = d.pruneOrphansLocked()
	}
	return removed, nil
}
