use rusqlite::{params, Connection, OptionalExtension};
use serde::{Deserialize, Serialize};
use std::path::Path;
use std::sync::{Arc, Mutex};
use anyhow::Result;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Artist { pub id: i64, pub name: String }

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Album { 
    pub id: i64, pub artist_id: i64, pub title: String, 
    pub is_singles: bool, pub cover_path: Option<String>, pub year: Option<i32> 
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Track {
    pub id: i64, pub album_id: i64, pub title: String,
    pub track_number: Option<i32>, pub disc_number: Option<i32>,
    pub duration_secs: Option<f64>, pub file_path: String,
    pub lyrics_path: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TrackWithInfo {
    #[serde(flatten)]
    pub track: Track,
    pub artist_name: String,
    pub album_title: String,
    pub is_singles: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AlbumWithTracks {
    pub album: Album,
    pub tracks: Vec<Track>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArtistWithAlbums {
    pub artist: Artist,
    pub albums: Vec<AlbumWithTracks>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct LibraryStats {
    pub total_artists: i64,
    pub total_albums: i64,
    pub total_tracks: i64,
    pub total_duration_secs: f64,
}

pub struct Database {
    conn: Arc<Mutex<Connection>>,
    session_albums: Arc<Mutex<std::collections::HashSet<i64>>>,
}

impl Database {
    pub fn new(path: &Path) -> Result<Self> {
        let conn = Connection::open(path)?;
        
        conn.execute_batch(
            "CREATE TABLE IF NOT EXISTS artists (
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
            );"
        )?;
        
        Ok(Self { 
            conn: Arc::new(Mutex::new(conn)),
            session_albums: Arc::new(Mutex::new(std::collections::HashSet::new())),
        })
    }

    pub fn get_or_create_artist(&self, name: &str) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id FROM artists WHERE name = ?1")?;
        if let Some(id) = stmt.query_row(params![name], |row| row.get::<_, i64>(0)).optional()? {
            return Ok(id);
        }
        conn.execute("INSERT INTO artists (name) VALUES (?1)", params![name])?;
        Ok(conn.last_insert_rowid())
    }

    pub fn get_or_create_album(&self, artist_id: i64, title: &str, is_singles: bool, year: Option<i32>) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, year FROM albums WHERE artist_id = ?1 AND title = ?2")?;
        
        if let Some((id, existing_year)) = stmt.query_row(params![artist_id, title], |row| {
            Ok((row.get::<_, i64>(0)?, row.get::<_, Option<i32>>(1)?))
        }).optional()? {
            if year.is_some() && existing_year.is_none() {
                conn.execute("UPDATE albums SET year = ?1 WHERE id = ?2", params![year, id])?;
            }
            return Ok(id);
        }
        
        conn.execute(
            "INSERT INTO albums (artist_id, title, is_singles, year) VALUES (?1, ?2, ?3, ?4)",
            params![artist_id, title, is_singles as i32, year]
        )?;
        let id = conn.last_insert_rowid();
        self.session_albums.lock().unwrap().insert(id);
        Ok(id)
    }

    pub fn upsert_track(
        &self,
        album_id: i64,
        title: &str,
        track_number: Option<i32>,
        disc_number: Option<i32>,
        duration_secs: Option<f64>,
        file_path: &str,
        lyrics_path: Option<&str>,
    ) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        
        let mut stmt = conn.prepare("SELECT id FROM tracks WHERE file_path = ?1")?;
        if let Some(id) = stmt.query_row(params![file_path], |row| row.get::<_, i64>(0)).optional()? {
            conn.execute(
                "UPDATE tracks SET album_id = ?1, title = ?2, track_number = ?3, disc_number = ?4, duration_secs = ?5, lyrics_path = ?6 WHERE id = ?7",
                params![album_id, title, track_number, disc_number, duration_secs, lyrics_path, id]
            )?;
            return Ok(id);
        }
        
        conn.execute(
            "INSERT INTO tracks (album_id, title, track_number, disc_number, duration_secs, file_path, lyrics_path) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)",
            params![album_id, title, track_number, disc_number.unwrap_or(1), duration_secs, file_path, lyrics_path]
        )?;
        Ok(conn.last_insert_rowid())
    }

    pub fn update_album_cover(&self, album_id: i64, cover_path: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute("UPDATE albums SET cover_path = ?1 WHERE id = ?2", params![cover_path, album_id])?;
        Ok(())
    }

    pub fn get_all_artists(&self) -> Result<Vec<Artist>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, name FROM artists ORDER BY name")?;
        let rows = stmt.query_map([], |row| {
            Ok(Artist {
                id: row.get(0)?,
                name: row.get(1)?,
            })
        })?;
        let mut artists = Vec::new();
        for r in rows { artists.push(r?); }
        Ok(artists)
    }

    pub fn get_artist(&self, id: i64) -> Result<Artist> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, name FROM artists WHERE id = ?1")?;
        let artist = stmt.query_row(params![id], |row| {
            Ok(Artist { id: row.get(0)?, name: row.get(1)? })
        })?;
        Ok(artist)
    }

    pub fn get_albums_by_artist(&self, artist_id: i64) -> Result<Vec<Album>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, artist_id, title, is_singles, cover_path, year FROM albums WHERE artist_id = ?1 ORDER BY year DESC, title")?;
        let rows = stmt.query_map(params![artist_id], |row| {
            Ok(Album {
                id: row.get(0)?,
                artist_id: row.get(1)?,
                title: row.get(2)?,
                is_singles: row.get::<_, i32>(3)? != 0,
                cover_path: row.get(4)?,
                year: row.get(5)?,
            })
        })?;
        let mut albums = Vec::new();
        for r in rows { albums.push(r?); }
        Ok(albums)
    }

    pub fn get_session_albums(&self) -> Result<Vec<Album>> {
        let session_ids = self.session_albums.lock().unwrap().clone();
        if session_ids.is_empty() {
            return Ok(Vec::new());
        }
        
        let conn = self.conn.lock().unwrap();
        let mut albums = Vec::new();
        
        for id in session_ids {
            let mut stmt = conn.prepare("SELECT id, artist_id, title, is_singles, cover_path, year FROM albums WHERE id = ?1")?;
            if let Ok(album) = stmt.query_row(params![id], |row| {
                Ok(Album {
                    id: row.get(0)?,
                    artist_id: row.get(1)?,
                    title: row.get(2)?,
                    is_singles: row.get::<_, i32>(3)? != 0,
                    cover_path: row.get(4)?,
                    year: row.get(5)?,
                })
            }) {
                albums.push(album);
            }
        }
        
        albums.sort_by(|a, b| b.id.cmp(&a.id));
        Ok(albums)
    }

    pub fn get_album(&self, id: i64) -> Result<Album> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, artist_id, title, is_singles, cover_path, year FROM albums WHERE id = ?1")?;
        let album = stmt.query_row(params![id], |row| {
            Ok(Album {
                id: row.get(0)?,
                artist_id: row.get(1)?,
                title: row.get(2)?,
                is_singles: row.get::<_, i32>(3)? != 0,
                cover_path: row.get(4)?,
                year: row.get(5)?,
            })
        })?;
        Ok(album)
    }

    pub fn get_tracks_by_album(&self, album_id: i64) -> Result<Vec<Track>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, album_id, title, track_number, disc_number, duration_secs, file_path, lyrics_path FROM tracks WHERE album_id = ?1 ORDER BY disc_number, track_number")?;
        let rows = stmt.query_map(params![album_id], |row| {
            Ok(Track {
                id: row.get(0)?,
                album_id: row.get(1)?,
                title: row.get(2)?,
                track_number: row.get(3)?,
                disc_number: row.get(4)?,
                duration_secs: row.get(5)?,
                file_path: row.get(6)?,
                lyrics_path: row.get(7)?,
            })
        })?;
        let mut tracks = Vec::new();
        for r in rows { tracks.push(r?); }
        Ok(tracks)
    }

    pub fn get_track(&self, id: i64) -> Result<Track> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare("SELECT id, album_id, title, track_number, disc_number, duration_secs, file_path, lyrics_path FROM tracks WHERE id = ?1")?;
        let track = stmt.query_row(params![id], |row| {
            Ok(Track {
                id: row.get(0)?,
                album_id: row.get(1)?,
                title: row.get(2)?,
                track_number: row.get(3)?,
                disc_number: row.get(4)?,
                duration_secs: row.get(5)?,
                file_path: row.get(6)?,
                lyrics_path: row.get(7)?,
            })
        })?;
        Ok(track)
    }

    pub fn get_track_with_info(&self, id: i64) -> Result<TrackWithInfo> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT t.id, t.album_id, t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path,
                    a.name, al.title, al.is_singles
             FROM tracks t
             JOIN albums al ON t.album_id = al.id
             JOIN artists a ON al.artist_id = a.id
             WHERE t.id = ?1"
        )?;
        let row = stmt.query_row(params![id], |row| {
            let track = Track {
                id: row.get(0)?,
                album_id: row.get(1)?,
                title: row.get(2)?,
                track_number: row.get(3)?,
                disc_number: row.get(4)?,
                duration_secs: row.get(5)?,
                file_path: row.get(6)?,
                lyrics_path: row.get(7)?,
            };
            Ok(TrackWithInfo {
                track,
                artist_name: row.get(8)?,
                album_title: row.get(9)?,
                is_singles: row.get::<_, i32>(10)? != 0,
            })
        })?;
        Ok(row)
    }

    pub fn get_single_tracks(&self) -> Result<Vec<Track>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT t.id, t.album_id, t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path 
             FROM tracks t 
             JOIN albums a ON t.album_id = a.id 
             WHERE a.is_singles = 1"
        )?;
        let rows = stmt.query_map([], |row| {
            Ok(Track {
                id: row.get(0)?,
                album_id: row.get(1)?,
                title: row.get(2)?,
                track_number: row.get(3)?,
                disc_number: row.get(4)?,
                duration_secs: row.get(5)?,
                file_path: row.get(6)?,
                lyrics_path: row.get(7)?,
            })
        })?;
        let mut tracks = Vec::new();
        for r in rows { tracks.push(r?); }
        Ok(tracks)
    }

    pub fn get_max_track_number_for_album(&self, album_id: i64) -> Result<i32> {
        let conn = self.conn.lock().unwrap();
        let max: Option<i32> = conn.query_row(
            "SELECT MAX(track_number) FROM tracks WHERE album_id = ?1",
            params![album_id],
            |row| row.get(0),
        )?;
        Ok(max.unwrap_or(0))
    }

    pub fn update_track_metadata(&self, id: i64, title: Option<&str>, track_number: Option<i32>) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        if let Some(t) = title {
            conn.execute("UPDATE tracks SET title = ?1 WHERE id = ?2", params![t, id])?;
        }
        if let Some(tn) = track_number {
            conn.execute("UPDATE tracks SET track_number = ?1 WHERE id = ?2", params![tn, id])?;
        }
        Ok(())
    }

    pub fn update_track_details(
        &self,
        id: i64,
        title: &str,
        track_number: Option<i32>,
        disc_number: Option<i32>,
        file_path: &str,
        lyrics_path: Option<&str>,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE tracks SET title = ?1, track_number = ?2, disc_number = ?3, file_path = ?4, lyrics_path = ?5 WHERE id = ?6",
            params![title, track_number, disc_number, file_path, lyrics_path, id],
        )?;
        Ok(())
    }

    pub fn update_album_metadata(&self, id: i64, title: Option<&str>, year: Option<i32>) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        if let Some(t) = title {
            conn.execute("UPDATE albums SET title = ?1 WHERE id = ?2", params![t, id])?;
        }
        if let Some(y) = year {
            conn.execute("UPDATE albums SET year = ?1 WHERE id = ?2", params![y, id])?;
        }
        Ok(())
    }

    pub fn update_track_lyrics_path(&self, id: i64, lyrics_path: Option<&str>) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute("UPDATE tracks SET lyrics_path = ?1 WHERE id = ?2", params![lyrics_path, id])?;
        Ok(())
    }

    pub fn delete_track(&self, id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute("DELETE FROM tracks WHERE id = ?1", params![id])?;
        Ok(())
    }

    pub fn delete_album(&self, id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute("DELETE FROM tracks WHERE album_id = ?1", params![id])?;
        conn.execute("DELETE FROM albums WHERE id = ?1", params![id])?;
        Ok(())
    }

    pub fn delete_artist(&self, id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let albums = {
            let mut stmt = conn.prepare("SELECT id FROM albums WHERE artist_id = ?1")?;
            let rows = stmt.query_map(params![id], |row| row.get::<_, i64>(0))?;
            let mut res = Vec::new();
            for r in rows { res.push(r?); }
            res
        };
        for album_id in albums {
            conn.execute("DELETE FROM tracks WHERE album_id = ?1", params![album_id])?;
        }
        conn.execute("DELETE FROM albums WHERE artist_id = ?1", params![id])?;
        conn.execute("DELETE FROM artists WHERE id = ?1", params![id])?;
        Ok(())
    }

    pub fn search_tracks(&self, query: &str) -> Result<Vec<TrackWithInfo>> {
        let conn = self.conn.lock().unwrap();
        let search = format!("%{}%", query);
        let mut stmt = conn.prepare(
            "SELECT t.id, t.album_id, t.title, t.track_number, t.disc_number, t.duration_secs, t.file_path, t.lyrics_path, 
                    a.name, al.title, al.is_singles 
             FROM tracks t 
             JOIN albums al ON t.album_id = al.id 
             JOIN artists a ON al.artist_id = a.id 
             WHERE t.title LIKE ?1 OR a.name LIKE ?1 OR al.title LIKE ?1
             ORDER BY a.name, al.title, t.disc_number, t.track_number
             LIMIT 50"
        )?;
        
        let rows = stmt.query_map(params![search], |row| {
            let track = Track {
                id: row.get(0)?,
                album_id: row.get(1)?,
                title: row.get(2)?,
                track_number: row.get(3)?,
                disc_number: row.get(4)?,
                duration_secs: row.get(5)?,
                file_path: row.get(6)?,
                lyrics_path: row.get(7)?,
            };
            Ok(TrackWithInfo {
                track,
                artist_name: row.get(8)?,
                album_title: row.get(9)?,
                is_singles: row.get::<_, i32>(10)? != 0,
            })
        })?;
        
        let mut tracks = Vec::new();
        for r in rows { tracks.push(r?); }
        Ok(tracks)
    }

    pub fn get_library_stats(&self) -> Result<LibraryStats> {
        let conn = self.conn.lock().unwrap();
        let total_artists = conn.query_row("SELECT COUNT(*) FROM artists", [], |r| r.get(0))?;
        let total_albums = conn.query_row("SELECT COUNT(*) FROM albums", [], |r| r.get(0))?;
        let total_tracks = conn.query_row("SELECT COUNT(*) FROM tracks", [], |r| r.get(0))?;
        let total_duration_secs = conn.query_row("SELECT SUM(duration_secs) FROM tracks", [], |r| r.get::<_, Option<f64>>(0))?.unwrap_or(0.0);
        
        Ok(LibraryStats {
            total_artists,
            total_albums,
            total_tracks,
            total_duration_secs,
        })
    }

    pub fn get_full_library(&self) -> Result<Vec<ArtistWithAlbums>> {
        let artists = self.get_all_artists()?;
        let mut res = Vec::new();
        for artist in artists {
            let albums = self.get_albums_by_artist(artist.id)?;
            let mut albums_with_tracks = Vec::new();
            for album in albums {
                let tracks = self.get_tracks_by_album(album.id)?;
                albums_with_tracks.push(AlbumWithTracks { album, tracks });
            }
            res.push(ArtistWithAlbums { artist, albums: albums_with_tracks });
        }
        Ok(res)
    }

    pub fn verify_files(&self, library_dir: &Path) -> Result<()> {
        let tracks: Vec<(i64, String)> = {
            let conn = self.conn.lock().unwrap();
            let mut stmt = conn.prepare("SELECT id, file_path FROM tracks")?;
            let rows = stmt.query_map([], |row| {
                Ok((row.get(0)?, row.get(1)?))
            })?;
            let mut res = Vec::new();
            for r in rows {
                res.push(r?);
            }
            res
        };

        let mut deleted_any = false;
        for (id, file_path) in tracks {
            if !library_dir.join(&file_path).exists() {
                self.delete_track(id)?;
                deleted_any = true;
            }
        }
        
        if deleted_any {
            let conn = self.conn.lock().unwrap();
            conn.execute("DELETE FROM albums WHERE id NOT IN (SELECT album_id FROM tracks)", [])?;
            conn.execute("DELETE FROM artists WHERE id NOT IN (SELECT artist_id FROM albums)", [])?;
        }
        
        Ok(())
    }
}
