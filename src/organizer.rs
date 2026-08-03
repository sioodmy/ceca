use std::path::{Path, PathBuf};
use serde::{Deserialize, Serialize};
use anyhow::Result;
use crate::db::Database;
use crate::transcoder::Transcoder;
use crate::metadata::{read_metadata, is_audio_file};
use crate::cover::{extract_cover, save_cover, find_cover_in_dir};
use crate::lyrics::{fetch_lyrics, save_lyrics};
use futures::stream::{self, StreamExt};

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct ProcessResult {
    pub processed: u32,
    pub failed: u32,
    pub total: u32,
    pub errors: Vec<String>,
}

pub struct Organizer {
    pub library_dir: PathBuf,
    pub transcoder: Transcoder,
    pub db: Database,
}

impl Organizer {
    pub fn new(library_dir: PathBuf, bitrate: u32) -> Result<Self> {
        std::fs::create_dir_all(&library_dir)?;
        let db_path = library_dir.join("ceca.db");
        let db_exists = db_path.exists();
        let db = Database::new(&db_path)?;
        let transcoder = Transcoder::new(bitrate);
        
        let org = Self {
            library_dir,
            transcoder,
            db,
        };
        
        if !db_exists || org.db.get_library_stats().map(|s| s.total_tracks == 0).unwrap_or(false) {
            tracing::info!("Database missing or empty. Rebuilding from directory...");
            org.rebuild_database()?;
        } else {
            tracing::info!("Verifying database correctness against filesystem...");
            org.db.verify_files(&org.library_dir)?;
        }
        
        Ok(org)
    }

    pub async fn process_file(&self, path: &Path) -> Result<()> {
        let meta = read_metadata(path)?;
        let full_artist_name = meta.artist.as_deref().or(meta.album_artist.as_deref()).unwrap_or("Unknown Artist");
        let artist_name = full_artist_name.split(',').next().unwrap_or("Unknown Artist").trim();
        
        let track_title = meta.title.as_deref().unwrap_or_else(|| {
            path.file_stem().and_then(|s| s.to_str()).unwrap_or("Unknown Title")
        });
        
        let album_name = meta.album.as_deref();
        let is_single = album_name.is_none() || album_name.map_or(true, |a| a.trim().is_empty()) || album_name.map_or(false, |a| a.ends_with(" - Single"));
        
        let album_title_string = if is_single {
            format!("{} Singles", artist_name)
        } else {
            album_name.unwrap().to_string()
        };
        let album_title = &album_title_string;
        
        let artist_dir = self.library_dir.join(self.sanitize_filename(artist_name));
        let dest_dir = artist_dir.join(self.sanitize_filename(album_title));
        
        std::fs::create_dir_all(&dest_dir)?;
        
        let track_filename = if is_single {
            format!("{}.opus", self.sanitize_filename(track_title))
        } else {
            format!("{:02} - {}.opus", meta.track_number.unwrap_or(0), self.sanitize_filename(track_title))
        };
        
        let dest_path = dest_dir.join(&track_filename);
        
        // Skip if already exists (idempotent)
        if dest_path.exists() {
            tracing::info!("Skipping already processed: {}", dest_path.display());
            return Ok(());
        }
        
        let rel_path = dest_path.strip_prefix(&self.library_dir)?.to_str().unwrap().to_string();
        
        // Transcode to opus
        self.transcoder.transcode_to_opus(path, &dest_path).await?;
        
        // Verify transcoded file exists
        if !dest_path.exists() {
            anyhow::bail!("Transcoded file not found after transcoding: {}", dest_path.display());
        }
        
        let artist_id = self.db.get_or_create_artist(artist_name)?;
        let album_id = self.db.get_or_create_album(artist_id, album_title, is_single, meta.year)?;
        
        // Handle cover art: try embedded first, then look for external in source dir
        let cover_path = dest_dir.join("cover.jpg");
        if !cover_path.exists() {
            let mut cover_saved = false;
            
            // Try embedded cover
            if let Ok(Some(cover_data)) = extract_cover(path) {
                if save_cover(&cover_data, &cover_path).is_ok() {
                    cover_saved = true;
                }
            }
            
            // Try external cover from source directory
            if !cover_saved {
                if let Some(parent) = path.parent() {
                    if let Some(external_cover) = find_cover_in_dir(parent) {
                        if let Ok(data) = std::fs::read(&external_cover) {
                            if save_cover(&data, &cover_path).is_ok() {
                                cover_saved = true;
                            }
                        }
                    }
                }
            }
            
            if cover_saved {
                let rel_cover_path = cover_path.strip_prefix(&self.library_dir)?.to_str().unwrap().to_string();
                let _ = self.db.update_album_cover(album_id, &rel_cover_path);
            }
        }
        
        // Fetch lyrics
        let mut lyrics_rel_path = None;
        let lyrics_filename = format!("{}.yaml", self.sanitize_filename(track_title));
        let lyrics_path = dest_dir.join(&lyrics_filename);
        
        if !lyrics_path.exists() {
            let album_query = if is_single { None } else { Some(album_title.as_str()) };
            if let Ok(Some(lyrics)) = fetch_lyrics(artist_name, track_title, album_query, meta.duration_secs.unwrap_or(0.0)).await {
                if save_lyrics(&lyrics, &lyrics_path).is_ok() {
                    lyrics_rel_path = Some(lyrics_path.strip_prefix(&self.library_dir)?.to_str().unwrap().to_string());
                }
            }
        } else {
            lyrics_rel_path = Some(lyrics_path.strip_prefix(&self.library_dir)?.to_str().unwrap().to_string());
        }
        
        // Read duration from transcoded file for accuracy
        let duration = crate::metadata::get_duration_ffprobe(&dest_path)
            .ok()
            .or(meta.duration_secs);
        
        self.db.upsert_track(
            album_id,
            track_title,
            meta.track_number.map(|n| n as i32),
            meta.disc_number.map(|n| n as i32),
            duration,
            &rel_path,
            lyrics_rel_path.as_deref(),
        )?;
        
        tracing::info!("Processed: {} -> {}", path.display(), rel_path);
        Ok(())
    }

    pub async fn process_directory(&self, path: &Path, status: Option<std::sync::Arc<tokio::sync::RwLock<crate::web::ProcessingStatus>>>) -> Result<ProcessResult> {
        let mut result = ProcessResult::default();
        let entries: Vec<_> = walkdir::WalkDir::new(path)
            .into_iter()
            .filter_map(|e| e.ok())
            .filter(|e| e.file_type().is_file() && is_audio_file(e.path()))
            .map(|e| e.path().to_owned())
            .collect();
        
        result.total = entries.len() as u32;
        
        if let Some(s) = &status {
            s.write().await.total += result.total;
        }
        
        let mut stream = stream::iter(entries)
            .map(|path| {
                let status_clone = status.clone();
                async move {
                    if let Some(s) = &status_clone {
                        let mut l = s.write().await;
                        l.current_file = path.file_name().map(|n| n.to_string_lossy().to_string());
                    }
                    let res = self.process_file(&path).await;
                    if let Some(s) = &status_clone {
                        let mut l = s.write().await;
                        if res.is_ok() { l.processed += 1; } else { l.failed += 1; }
                    }
                    (path, res)
                }
            })
            .buffer_unordered(3);
            
        while let Some((path, res)) = stream.next().await {
            if let Err(e) = res {
                result.failed += 1;
                result.errors.push(format!("Failed {}: {}", path.display(), e));
                tracing::error!("Failed to process {}: {}", path.display(), e);
            } else {
                result.processed += 1;
            }
        }
        Ok(result)
    }

    pub async fn process_archive(&self, path: &Path, status: Option<std::sync::Arc<tokio::sync::RwLock<crate::web::ProcessingStatus>>>) -> Result<ProcessResult> {
        let temp_dir = tempfile::tempdir()?;
        let file = std::fs::File::open(path)?;
        let mut archive = zip::ZipArchive::new(file)?;
        archive.extract(temp_dir.path())?;
        self.process_directory(temp_dir.path(), status).await
    }

    pub async fn process_new_dir(&self, status: Option<std::sync::Arc<tokio::sync::RwLock<crate::web::ProcessingStatus>>>) -> Result<ProcessResult> {
        let new_dir = self.library_dir.join("new");
        if !new_dir.exists() {
            return Ok(ProcessResult::default());
        }
        
        let mut result = ProcessResult::default();
        
        let entries: Vec<_> = std::fs::read_dir(&new_dir)?
            .filter_map(|e| e.ok())
            .collect();
        
        let mut standalone_files = Vec::new();
        
        for entry in entries {
            let path = entry.path();
            if path.is_dir() {
                let res = self.process_directory(&path, status.clone()).await?;
                result.processed += res.processed;
                result.failed += res.failed;
                result.total += res.total;
                result.errors.extend(res.errors);
                if res.failed == 0 {
                    let _ = std::fs::remove_dir_all(&path);
                }
            } else if path.extension().and_then(|e| e.to_str()).map(|e| e.to_lowercase()) == Some("zip".to_string()) {
                let res = self.process_archive(&path, status.clone()).await?;
                result.processed += res.processed;
                result.failed += res.failed;
                result.total += res.total;
                result.errors.extend(res.errors);
                if res.failed == 0 {
                    let _ = std::fs::remove_file(&path);
                }
            } else if is_audio_file(&path) {
                standalone_files.push(path);
            }
        }
        
        if let Some(s) = &status {
            s.write().await.total += standalone_files.len() as u32;
        }
        
        result.total += standalone_files.len() as u32;
        let mut stream = stream::iter(standalone_files)
            .map(|path| {
                let status_clone = status.clone();
                async move {
                    if let Some(s) = &status_clone {
                        let mut l = s.write().await;
                        l.current_file = path.file_name().map(|n| n.to_string_lossy().to_string());
                    }
                    let res = self.process_file(&path).await;
                    if let Some(s) = &status_clone {
                        let mut l = s.write().await;
                        if res.is_ok() { l.processed += 1; } else { l.failed += 1; }
                    }
                    (path, res)
                }
            })
            .buffer_unordered(3);
            
        while let Some((path, res)) = stream.next().await {
            if let Err(e) = res {
                result.failed += 1;
                result.errors.push(format!("Failed {}: {}", path.display(), e));
                tracing::error!("Failed to process {}: {}", path.display(), e);
            } else {
                result.processed += 1;
                let _ = std::fs::remove_file(&path);
            }
        }
        
        Ok(result)
    }

    pub fn rebuild_database(&self) -> Result<()> {
        // Walk the library directory (excluding 'new' and the database file)
        for entry in walkdir::WalkDir::new(&self.library_dir)
            .into_iter()
            .filter_map(|e| e.ok())
        {
            let path = entry.path();
            
            // Skip the 'new' directory and database
            if let Ok(rel) = path.strip_prefix(&self.library_dir) {
                let first_component = rel.components().next()
                    .and_then(|c| c.as_os_str().to_str());
                if first_component == Some("new") {
                    continue;
                }
            }
            if path.extension().and_then(|e| e.to_str()) == Some("db") {
                continue;
            }
            
            if entry.file_type().is_file() && path.extension().and_then(|e| e.to_str()) == Some("opus") {
                if let Ok(meta) = read_metadata(path) {
                    let rel_path = path.strip_prefix(&self.library_dir)
                        .unwrap_or(path)
                        .to_str()
                        .unwrap_or("")
                        .to_string();
                    
                    let full_artist_name = meta.artist.as_deref()
                        .or(meta.album_artist.as_deref())
                        .unwrap_or("Unknown Artist");
                    let artist_name = full_artist_name.split(',').next().unwrap_or("Unknown Artist").trim();
                        
                    let track_title = meta.title.as_deref().unwrap_or("Unknown Title");
                    let album_name = meta.album.as_deref();
                    let is_single = album_name.is_none() || album_name.map_or(true, |a| a.trim().is_empty()) || album_name.map_or(false, |a| a.ends_with(" - Single"));
                    
                    let album_title_string = if is_single {
                        format!("{} Singles", artist_name)
                    } else {
                        album_name.unwrap().to_string()
                    };
                    let album_title = &album_title_string;
                    
                    let artist_id = self.db.get_or_create_artist(artist_name).unwrap_or(0);
                    if artist_id == 0 { continue; }
                    
                    let album_id = self.db.get_or_create_album(artist_id, album_title, is_single, meta.year).unwrap_or(0);
                    if album_id == 0 { continue; }
                    
                    // Check for cover
                    if let Some(parent) = path.parent() {
                        let cover_path = parent.join("cover.jpg");
                        if cover_path.exists() {
                            let rel_cover = cover_path.strip_prefix(&self.library_dir)
                                .unwrap_or(&cover_path)
                                .to_str()
                                .unwrap_or("")
                                .to_string();
                            let _ = self.db.update_album_cover(album_id, &rel_cover);
                        }
                    }
                    
                    // Check for lyrics
                    let lyrics_yaml = path.with_extension("yaml");
                    let lyrics_rel = if lyrics_yaml.exists() {
                        lyrics_yaml.strip_prefix(&self.library_dir)
                            .ok()
                            .and_then(|p| p.to_str())
                            .map(|s| s.to_string())
                    } else {
                        // Also check for {title}.yaml in same dir
                        let dir = path.parent().unwrap_or(path);
                        let lyrics_file = dir.join(format!("{}.yaml", self.sanitize_filename(track_title)));
                        if lyrics_file.exists() {
                            lyrics_file.strip_prefix(&self.library_dir)
                                .ok()
                                .and_then(|p| p.to_str())
                                .map(|s| s.to_string())
                        } else {
                            None
                        }
                    };
                    
                    let _ = self.db.upsert_track(
                        album_id,
                        track_title,
                        meta.track_number.map(|n| n as i32),
                        meta.disc_number.map(|n| n as i32),
                        meta.duration_secs,
                        &rel_path,
                        lyrics_rel.as_deref(),
                    );
                }
            }
        }
        
        tracing::info!("Database rebuild complete");
        Ok(())
    }

    pub fn sanitize_filename(&self, name: &str) -> String {
        sanitize_filename::sanitize(name)
    }
}
