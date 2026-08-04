use axum::{
    extract::{Path as AxumPath, State, Query, Multipart},
    http::StatusCode,
    response::{IntoResponse, Response},
    Json,
};
use serde::Deserialize;
use std::sync::Arc;
use crate::web::AppState;
use crate::lyrics::{SyncedLyrics, load_lyrics, save_lyrics};
use tower_http::services::ServeFile;

// Library
pub async fn get_library(State(state): State<Arc<AppState>>) -> Result<Json<Vec<crate::db::ArtistWithAlbums>>, StatusCode> {
    let org = state.organizer.lock().await;
    match org.db.get_full_library() {
        Ok(lib) => Ok(Json(lib)),
        Err(_) => Err(StatusCode::INTERNAL_SERVER_ERROR),
    }
}

pub async fn get_stats(State(state): State<Arc<AppState>>) -> Result<Json<crate::db::LibraryStats>, StatusCode> {
    let org = state.organizer.lock().await;
    match org.db.get_library_stats() {
        Ok(stats) => Ok(Json(stats)),
        Err(_) => Err(StatusCode::INTERNAL_SERVER_ERROR),
    }
}

pub async fn get_recent_albums(State(state): State<Arc<AppState>>) -> Result<Json<Vec<crate::db::Album>>, StatusCode> {
    let org = state.organizer.lock().await;
    match org.db.get_session_albums() {
        Ok(albums) => Ok(Json(albums)),
        Err(_) => Err(StatusCode::INTERNAL_SERVER_ERROR),
    }
}

// Artists
pub async fn list_artists(State(state): State<Arc<AppState>>) -> Result<Json<Vec<crate::db::Artist>>, StatusCode> {
    let org = state.organizer.lock().await;
    match org.db.get_all_artists() {
        Ok(artists) => Ok(Json(artists)),
        Err(_) => Err(StatusCode::INTERNAL_SERVER_ERROR),
    }
}

pub async fn get_artist(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<Json<crate::db::ArtistWithAlbums>, StatusCode> {
    let org = state.organizer.lock().await;
    let artist = org.db.get_artist(id).map_err(|_| StatusCode::NOT_FOUND)?;
    let albums = org.db.get_albums_by_artist(id).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    
    let mut albums_with_tracks = Vec::new();
    for album in albums {
        let tracks = org.db.get_tracks_by_album(album.id).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
        albums_with_tracks.push(crate::db::AlbumWithTracks { album, tracks });
    }
    
    Ok(Json(crate::db::ArtistWithAlbums { artist, albums: albums_with_tracks }))
}

#[derive(Deserialize)]
pub struct UpdateArtist { _name: String }

pub async fn update_artist(State(_state): State<Arc<AppState>>, AxumPath(_id): AxumPath<i64>, Json(_payload): Json<UpdateArtist>) -> Result<StatusCode, StatusCode> {
    Err(StatusCode::NOT_IMPLEMENTED)
}

pub async fn delete_artist(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    org.db.delete_artist(id).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    Ok(StatusCode::OK)
}

// Albums
pub async fn get_album(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<Json<crate::db::AlbumWithTracks>, StatusCode> {
    let org = state.organizer.lock().await;
    let album = org.db.get_album(id).map_err(|_| StatusCode::NOT_FOUND)?;
    let tracks = org.db.get_tracks_by_album(id).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    Ok(Json(crate::db::AlbumWithTracks { album, tracks }))
}

#[derive(Deserialize)]
pub struct UpdateAlbum { title: Option<String>, year: Option<i32> }

pub async fn update_album(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>, Json(payload): Json<UpdateAlbum>) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    org.db.update_album_metadata(id, payload.title.as_deref(), payload.year).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    Ok(StatusCode::OK)
}

pub async fn upload_cover(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>, mut multipart: Multipart) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    
    if let Ok(Some(field)) = multipart.next_field().await {
        let data = field.bytes().await.map_err(|_| StatusCode::BAD_REQUEST)?;
        
        if let Ok(tracks) = org.db.get_tracks_by_album(id) {
            if let Some(track) = tracks.first() {
                let track_path = org.library_dir.join(&track.file_path);
                if let Some(album_dir) = track_path.parent() {
                    let cover_path = album_dir.join("cover.jpg");
                    if crate::cover::save_cover(&data, &cover_path).is_ok() {
                        if let Ok(rel_path) = cover_path.strip_prefix(&org.library_dir) {
                            let _ = org.db.update_album_cover(id, rel_path.to_str().unwrap());
                            return Ok(StatusCode::OK);
                        }
                    }
                }
            }
        }
    }
    Err(StatusCode::BAD_REQUEST)
}

pub async fn delete_album(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    let album = org.db.get_album(id).map_err(|_| StatusCode::NOT_FOUND)?;
    
    // First, safely gather all tracks to delete their files
    if let Ok(tracks) = org.db.get_tracks_by_album(id) {
        let mut album_dir = None;
        for track in tracks {
            let path = org.library_dir.join(&track.file_path);
            if album_dir.is_none() {
                album_dir = path.parent().map(|p| p.to_path_buf());
            }
            let _ = std::fs::remove_file(&path);
            if let Some(lyrics_path) = track.lyrics_path {
                let l_path = org.library_dir.join(&lyrics_path);
                let _ = std::fs::remove_file(&l_path);
            }
        }
        
        if let Some(cover_path) = album.cover_path {
            let c_path = org.library_dir.join(&cover_path);
            let _ = std::fs::remove_file(&c_path);
        }
        
        if let Some(dir) = album_dir {
            let _ = std::fs::remove_dir(dir);
        }
    }
    
    org.db.delete_album(id).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    Ok(StatusCode::OK)
}

// Tracks
pub async fn get_track(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<Json<crate::db::TrackWithInfo>, StatusCode> {
    let org = state.organizer.lock().await;
    org.db.get_track_with_info(id).map_err(|_| StatusCode::NOT_FOUND).map(Json)
}

#[derive(Deserialize)]
pub struct UpdateTrack {
    pub title: Option<String>,
    pub artist: Option<String>,
    pub album: Option<String>,
    pub track_number: Option<i32>,
    pub disc_number: Option<i32>,
    pub year: Option<i32>,
}

pub async fn update_track(
    State(state): State<Arc<AppState>>,
    AxumPath(id): AxumPath<i64>,
    Json(payload): Json<UpdateTrack>,
) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    let meta = crate::metadata::AudioMeta {
        title: payload.title,
        artist: payload.artist,
        album: payload.album,
        album_artist: None,
        track_number: payload.track_number.map(|n| n as u32),
        disc_number: payload.disc_number.map(|n| n as u32),
        year: payload.year,
        duration_secs: None,
    };
    org.update_track_full_metadata(id, meta).map_err(|e| {
        tracing::error!("Failed to update track metadata: {}", e);
        StatusCode::INTERNAL_SERVER_ERROR
    })?;
    Ok(StatusCode::OK)
}

#[derive(Deserialize)]
pub struct TrackOrderItem {
    pub id: i64,
    pub track_number: i32,
}

#[derive(Deserialize)]
pub struct ReorderTracksReq {
    pub tracks: Vec<TrackOrderItem>,
}

pub async fn reorder_album_tracks(
    State(state): State<Arc<AppState>>,
    AxumPath(id): AxumPath<i64>,
    Json(payload): Json<ReorderTracksReq>,
) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    let orders: Vec<(i64, i32)> = payload.tracks.into_iter().map(|t| (t.id, t.track_number)).collect();
    org.reorder_album_tracks(id, &orders).map_err(|e| {
        tracing::error!("Failed to reorder album tracks: {}", e);
        StatusCode::INTERNAL_SERVER_ERROR
    })?;
    Ok(StatusCode::OK)
}

pub async fn delete_track(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    let track = org.db.get_track(id).map_err(|_| StatusCode::NOT_FOUND)?;
    
    // delete file
    let path = org.library_dir.join(&track.file_path);
    let _ = std::fs::remove_file(&path);
    
    // delete lyrics
    if let Some(lyrics_path) = track.lyrics_path {
        let l_path = org.library_dir.join(&lyrics_path);
        let _ = std::fs::remove_file(&l_path);
    }
    
    org.db.delete_track(id).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    Ok(StatusCode::OK)
}

// Audio Stream
pub async fn stream_track(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>, req: axum::extract::Request) -> Response {
    let track = {
        let org = state.organizer.lock().await;
        match org.db.get_track(id) {
            Ok(t) => t,
            Err(_) => return StatusCode::NOT_FOUND.into_response(),
        }
    };
    
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    
    let path = library_dir.join(track.file_path);
    
    match ServeFile::new(path).try_call(req).await {
        Ok(res) => res.into_response(),
        Err(_) => StatusCode::INTERNAL_SERVER_ERROR.into_response(),
    }
}

// Lyrics
pub async fn get_lyrics(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<Json<SyncedLyrics>, StatusCode> {
    let org = state.organizer.lock().await;
    let track = org.db.get_track(id).map_err(|_| StatusCode::NOT_FOUND)?;
    
    if let Some(lyrics_path) = track.lyrics_path {
        let path = org.library_dir.join(lyrics_path);
        match load_lyrics(&path) {
            Ok(lyrics) => Ok(Json(lyrics)),
            Err(_) => Err(StatusCode::NOT_FOUND),
        }
    } else {
        Err(StatusCode::NOT_FOUND)
    }
}

pub async fn update_lyrics(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>, Json(lyrics): Json<SyncedLyrics>) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    let track = org.db.get_track(id).map_err(|_| StatusCode::NOT_FOUND)?;
    
    let lyrics_path = if let Some(path) = track.lyrics_path {
        org.library_dir.join(path)
    } else {
        let track_path = org.library_dir.join(&track.file_path);
        let path = track_path.with_extension("yaml");
        let rel = path.strip_prefix(&org.library_dir).unwrap().to_str().unwrap().to_string();
        org.db.update_track_lyrics_path(id, Some(&rel)).unwrap();
        path
    };
    
    save_lyrics(&lyrics, &lyrics_path).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    Ok(StatusCode::OK)
}

pub async fn delete_lyrics(State(state): State<Arc<AppState>>, AxumPath(id): AxumPath<i64>) -> Result<StatusCode, StatusCode> {
    let org = state.organizer.lock().await;
    let track = org.db.get_track(id).map_err(|_| StatusCode::NOT_FOUND)?;
    
    if let Some(path) = track.lyrics_path {
        let full_path = org.library_dir.join(path);
        let _ = std::fs::remove_file(full_path);
        org.db.update_track_lyrics_path(id, None).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    }
    
    Ok(StatusCode::OK)
}

#[derive(Deserialize, Default)]
pub struct RefetchLyricsQuery {
    pub title: Option<String>,
    pub artist: Option<String>,
    pub album: Option<String>,
    pub duration: Option<f64>,
}

pub async fn refetch_lyrics(
    State(state): State<Arc<AppState>>,
    AxumPath(id): AxumPath<i64>,
    payload: Option<Json<RefetchLyricsQuery>>,
) -> Result<Json<SyncedLyrics>, StatusCode> {
    let org = state.organizer.lock().await;
    let track = org.db.get_track(id).map_err(|_| StatusCode::NOT_FOUND)?;
    let album = org.db.get_album(track.album_id).map_err(|_| StatusCode::NOT_FOUND)?;
    let artist = org.db.get_artist(album.artist_id).map_err(|_| StatusCode::NOT_FOUND)?;

    let payload = payload.map(|Json(p)| p).unwrap_or_default();

    let title_query = payload
        .title
        .as_deref()
        .filter(|s| !s.trim().is_empty())
        .unwrap_or(&track.title);

    let artist_query = payload
        .artist
        .as_deref()
        .filter(|s| !s.trim().is_empty())
        .unwrap_or(&artist.name);

    let album_str = payload
        .album
        .as_deref()
        .filter(|s| !s.trim().is_empty());

    let album_query = match album_str {
        Some(a) => Some(a),
        None if album.is_singles => None,
        None => Some(album.title.as_str()),
    };

    let duration_query = payload.duration.or(track.duration_secs);
    
    let lyrics = crate::lyrics::fetch_lyrics(artist_query, title_query, album_query, duration_query)
        .await
        .map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?
        .ok_or(StatusCode::NOT_FOUND)?;
        
    let lyrics_path = if let Some(path) = track.lyrics_path {
        org.library_dir.join(path)
    } else {
        let track_path = org.library_dir.join(&track.file_path);
        let path = track_path.with_extension("yaml");
        let rel = path.strip_prefix(&org.library_dir).unwrap().to_str().unwrap().to_string();
        org.db.update_track_lyrics_path(id, Some(&rel)).unwrap();
        path
    };
    
    save_lyrics(&lyrics, &lyrics_path).map_err(|_| StatusCode::INTERNAL_SERVER_ERROR)?;
    
    Ok(Json(lyrics))
}

// Covers
pub async fn serve_cover(State(state): State<Arc<AppState>>, AxumPath(path): AxumPath<String>, req: axum::extract::Request) -> Response {
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    
    let full_path = library_dir.join(path);
    
    match ServeFile::new(full_path).try_call(req).await {
        Ok(res) => res.into_response(),
        Err(_) => StatusCode::INTERNAL_SERVER_ERROR.into_response(),
    }
}

// Import & Process
pub async fn import_files(State(state): State<Arc<AppState>>, mut multipart: Multipart) -> Result<StatusCode, StatusCode> {
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    
    let new_dir = library_dir.join("new");
    let _ = tokio::fs::create_dir_all(&new_dir).await;
    
    while let Ok(Some(mut field)) = multipart.next_field().await {
        if let Some(filename) = field.file_name() {
            let filename = filename.to_string();
            if filename.contains("..") {
                continue;
            }
            let file_path = new_dir.join(&filename);
            if !file_path.starts_with(&new_dir) {
                continue;
            }
            if let Some(parent) = file_path.parent() {
                let _ = tokio::fs::create_dir_all(parent).await;
            }
            let write_success = {
                if let Ok(mut f) = tokio::fs::File::create(&file_path).await {
                    use tokio::io::AsyncWriteExt;
                    let mut ok = true;
                    while let Ok(Some(chunk)) = field.chunk().await {
                        if f.write_all(&chunk).await.is_err() {
                            ok = false;
                            break;
                        }
                    }
                    if ok && f.flush().await.is_ok() {
                        drop(f);
                        true
                    } else {
                        false
                    }
                } else {
                    false
                }
            };
            
            if write_success && file_path.extension().and_then(|s| s.to_str()).map(|s| s.to_lowercase()) == Some("zip".to_string()) {
                if let Err(e) = extract_zip(&file_path, &new_dir).await {
                    tracing::error!("Failed to extract zip {}: {}", file_path.display(), e);
                }
                let _ = tokio::fs::remove_file(&file_path).await;
            }
        }
    }
    
    Ok(StatusCode::ACCEPTED)
}

pub async fn process_new(State(state): State<Arc<AppState>>) -> Result<StatusCode, StatusCode> {
    let state_clone = state.clone();
    tokio::spawn(async move {
        let mut status = state_clone.processing.write().await;
        if status.is_processing { return; }
        status.is_processing = true;
        status.total = 0;
        status.processed = 0;
        status.failed = 0;
        status.errors.clear();
        drop(status);
        
        let org = state_clone.organizer.lock().await;
        let res = org.process_new_dir(Some(state_clone.processing.clone())).await;
        
        let mut status = state_clone.processing.write().await;
        status.is_processing = false;
        if let Ok(res) = res {
            status.processed = res.processed;
            status.failed = res.failed;
            status.errors = res.errors;
        }
    });
    
    Ok(StatusCode::ACCEPTED)
}

#[derive(Deserialize)]
pub struct YouTubeImportReq {
    pub url: String,
}

pub async fn import_youtube(
    State(state): State<Arc<AppState>>,
    Json(req): Json<YouTubeImportReq>,
) -> Result<StatusCode, StatusCode> {
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    let new_dir = library_dir.join("new");
    if let Err(_) = tokio::fs::create_dir_all(&new_dir).await {
        return Err(StatusCode::INTERNAL_SERVER_ERROR);
    }

    let output_template = new_dir.join("%(title)s.%(ext)s");

    let status = tokio::process::Command::new("yt-dlp")
        .args([
            "-x",
            "--audio-format", "flac",
            "--audio-quality", "0",
            "--embed-metadata",
            "--embed-thumbnail",
            "--parse-metadata", "title:%(artist)s - %(title)s",
            "--parse-metadata", "title:%(title)s",
            "-o",
            output_template.to_str().unwrap(),
            &req.url,
        ])
        .status()
        .await;

    match status {
        Ok(s) if s.success() => Ok(StatusCode::OK),
        _ => Err(StatusCode::INTERNAL_SERVER_ERROR),
    }
}



pub async fn get_process_status(State(state): State<Arc<AppState>>) -> Result<Json<crate::web::ProcessingStatus>, StatusCode> {
    let status = state.processing.read().await;
    Ok(Json(status.clone()))
}

#[derive(Deserialize)]
pub struct SearchQuery { q: String }

pub async fn search(State(state): State<Arc<AppState>>, Query(query): Query<SearchQuery>) -> Result<Json<Vec<crate::db::TrackWithInfo>>, StatusCode> {
    let org = state.organizer.lock().await;
    match org.db.search_tracks(&query.q) {
        Ok(results) => Ok(Json(results)),
        Err(_) => Err(StatusCode::INTERNAL_SERVER_ERROR),
    }
}

use crate::metadata::AudioMeta;
use serde::Serialize;

#[derive(Serialize)]
pub struct NewFileMeta {
    pub filename: String,
    pub meta: AudioMeta,
}

fn get_new_file_path(new_dir: &std::path::Path, filename: &str) -> Option<std::path::PathBuf> {
    if filename.contains("..") {
        return None;
    }
    let path = new_dir.join(filename);
    if path.starts_with(new_dir) {
        Some(path)
    } else {
        None
    }
}

pub async fn list_new_files(State(state): State<Arc<AppState>>) -> Result<Json<Vec<NewFileMeta>>, StatusCode> {
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    let new_dir = library_dir.join("new");
    if !new_dir.exists() {
        return Ok(Json(vec![]));
    }
    
    let mut files = Vec::new();
    for entry in walkdir::WalkDir::new(&new_dir).into_iter().filter_map(|e| e.ok()) {
        let path = entry.path();
        if entry.file_type().is_file() && crate::metadata::is_audio_file(path) {
            if let Ok(rel_path) = path.strip_prefix(&new_dir) {
                let filename = rel_path.to_string_lossy().to_string();
                let meta = crate::metadata::read_metadata(path).unwrap_or_default();
                files.push(NewFileMeta { filename, meta });
            }
        }
    }
    Ok(Json(files))
}

pub async fn update_new_file(
    State(state): State<Arc<AppState>>,
    AxumPath(filename): AxumPath<String>,
    Json(meta): Json<AudioMeta>,
) -> Result<StatusCode, StatusCode> {
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    let new_dir = library_dir.join("new");
    let path = get_new_file_path(&new_dir, &filename).ok_or(StatusCode::BAD_REQUEST)?;
    
    if path.exists() && crate::metadata::is_audio_file(&path) {
        if crate::metadata::write_metadata(&path, &meta).is_ok() {
            return Ok(StatusCode::OK);
        }
    }
    Err(StatusCode::BAD_REQUEST)
}

pub async fn delete_new_file(
    State(state): State<Arc<AppState>>,
    AxumPath(filename): AxumPath<String>,
) -> Result<StatusCode, StatusCode> {
    let library_dir = {
        let org = state.organizer.lock().await;
        org.library_dir.clone()
    };
    let new_dir = library_dir.join("new");
    let path = get_new_file_path(&new_dir, &filename).ok_or(StatusCode::BAD_REQUEST)?;
    
    if path.exists() {
        if std::fs::remove_file(&path).is_ok() {
            return Ok(StatusCode::OK);
        }
    }
    Err(StatusCode::BAD_REQUEST)
}

async fn extract_zip(zip_path: &std::path::Path, dest_dir: &std::path::Path) -> anyhow::Result<()> {
    let zip_path = zip_path.to_owned();
    let dest_dir = dest_dir.to_owned();
    tokio::task::spawn_blocking(move || {
        let file = std::fs::File::open(&zip_path)?;
        let mut archive = zip::ZipArchive::new(file)?;
        
        for i in 0..archive.len() {
            let mut file = archive.by_index(i)?;
            let outpath = match file.enclosed_name() {
                Some(path) => dest_dir.join(path.file_name().unwrap_or(path.as_os_str())),
                None => continue,
            };
            
            if file.name().ends_with('/') {
                continue;
            }
            
            if let Some(p) = outpath.parent() {
                std::fs::create_dir_all(p)?;
            }
            
            let mut outfile = std::fs::File::create(&outpath)?;
            std::io::copy(&mut file, &mut outfile)?;
        }
        Ok::<(), anyhow::Error>(())
    }).await??;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn test_extract_zip() {
        let temp_dir = tempfile::tempdir().unwrap();
        let zip_path = temp_dir.path().join("test.zip");
        let dest_dir = temp_dir.path().join("out");

        {
            let file = std::fs::File::create(&zip_path).unwrap();
            let mut zip = zip::ZipWriter::new(file);
            let options = zip::write::SimpleFileOptions::default();
            zip.start_file("sample.txt", options).unwrap();
            use std::io::Write;
            zip.write_all(b"hello zip").unwrap();
            zip.finish().unwrap();
        }

        let res = extract_zip(&zip_path, &dest_dir).await;
        assert!(res.is_ok());
        assert!(dest_dir.join("sample.txt").exists());
        assert_eq!(std::fs::read_to_string(dest_dir.join("sample.txt")).unwrap(), "hello zip");
    }
}
