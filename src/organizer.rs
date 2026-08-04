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

        tracing::info!("Checking and fixing metadata tags for single tracks...");
        if let Err(e) = org.fix_single_tracks_tags() {
            tracing::warn!("Failed to fix single tracks tags: {}", e);
        }

        Ok(org)
    }

    pub async fn process_file(&self, path: &Path) -> Result<()> {
        let meta = read_metadata(path)?;
        let full_artist_name = meta.artist.as_deref().or(meta.album_artist.as_deref()).unwrap_or("Unknown Artist");
        let artist_name = parse_primary_artist(full_artist_name);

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

        let artist_id = self.db.get_or_create_artist(artist_name)?;
        let album_id = self.db.get_or_create_album(artist_id, album_title, is_single, meta.year)?;

        let track_num = if is_single {
            let max_tn = self.db.get_max_track_number_for_album(album_id).unwrap_or(0);
            max_tn + 1
        } else {
            meta.track_number.unwrap_or(0) as i32
        };

        let track_filename = format!("{:02} - {}.opus", track_num, self.sanitize_filename(track_title));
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

        // Write metadata tags to transcoded opus file (override album tag with "Singles" if single, and track_number)
        let mut dest_meta = meta.clone();
        dest_meta.track_number = Some(track_num as u32);
        if is_single {
            dest_meta.album = Some("Singles".to_string());
        }
        if let Err(e) = crate::metadata::write_metadata(&dest_path, &dest_meta) {
            tracing::warn!("Failed to write metadata for {}: {}", dest_path.display(), e);
        }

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
        let lyrics_filename = format!("{:02} - {}.yaml", track_num, self.sanitize_filename(track_title));
        let lyrics_path = dest_dir.join(&lyrics_filename);

        if !lyrics_path.exists() {
            let album_query = if is_single { None } else { Some(album_title.as_str()) };
            if let Ok(Some(lyrics)) = fetch_lyrics(artist_name, track_title, album_query, meta.duration_secs).await {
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
            Some(track_num),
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
            .buffer_unordered(5);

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
                    let artist_name = parse_primary_artist(full_artist_name);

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

    pub fn fix_single_tracks_tags(&self) -> Result<()> {
        let tracks = self.db.get_single_tracks()?;
        for track in tracks {
            let full_path = self.library_dir.join(&track.file_path);
            if full_path.exists() {
                if let Ok(mut meta) = read_metadata(&full_path) {
                    let mut needs_write = false;
                    if meta.album.as_deref() != Some("Singles") {
                        meta.album = Some("Singles".to_string());
                        needs_write = true;
                    }
                    if meta.track_number != track.track_number.map(|n| n as u32) {
                        meta.track_number = track.track_number.map(|n| n as u32);
                        needs_write = true;
                    }
                    if needs_write {
                        tracing::info!("Updating metadata tags for single track {}", track.file_path);
                        if let Err(e) = crate::metadata::write_metadata(&full_path, &meta) {
                            tracing::error!("Failed to update metadata tags for {}: {}", track.file_path, e);
                        }
                    }
                }
            }
        }
        Ok(())
    }

    pub fn reorder_album_tracks(&self, album_id: i64, orders: &[(i64, i32)]) -> Result<()> {
        let _album = self.db.get_album(album_id)?;
        let existing_tracks = self.db.get_tracks_by_album(album_id)?;

        let mut renames = Vec::new();

        for &(track_id, new_tn) in orders {
            if let Some(track) = existing_tracks.iter().find(|t| t.id == track_id) {
                let old_abs_path = self.library_dir.join(&track.file_path);
                let album_dir = old_abs_path.parent().unwrap_or(&self.library_dir).to_path_buf();

                if old_abs_path.exists() {
                    if let Ok(mut meta) = read_metadata(&old_abs_path) {
                        meta.track_number = Some(new_tn as u32);
                        let _ = crate::metadata::write_metadata(&old_abs_path, &meta);
                    }
                }

                let new_filename = format!("{:02} - {}.opus", new_tn, self.sanitize_filename(&track.title));

                let target_abs_path = album_dir.join(&new_filename);
                let rel_target_path = target_abs_path.strip_prefix(&self.library_dir)
                    .unwrap_or(&target_abs_path)
                    .to_str()
                    .unwrap_or("")
                    .to_string();

                let mut target_rel_lyrics = track.lyrics_path.clone();
                let mut old_lyrics_abs = None;
                let mut target_lyrics_abs = None;

                if let Some(ref l_path) = track.lyrics_path {
                    let old_l = self.library_dir.join(l_path);
                    if old_l.exists() {
                        old_lyrics_abs = Some(old_l);
                        let new_lyr_filename = format!("{:02} - {}.yaml", new_tn, self.sanitize_filename(&track.title));
                        let t_l = album_dir.join(&new_lyr_filename);
                        target_rel_lyrics = t_l.strip_prefix(&self.library_dir)
                            .ok()
                            .and_then(|p| p.to_str())
                            .map(|s| s.to_string());
                        target_lyrics_abs = Some(t_l);
                    }
                }

                renames.push((
                    track_id,
                    old_abs_path,
                    target_abs_path,
                    rel_target_path,
                    old_lyrics_abs,
                    target_lyrics_abs,
                    target_rel_lyrics,
                    new_tn,
                    track.disc_number,
                    track.title.clone(),
                ));
            }
        }

        // Phase 2: Batch rename via temporary files to avoid file collisions
        let mut temp_renames = Vec::new();
        for (track_id, old_audio, target_audio, rel_target_audio, old_lyr, target_lyr, rel_lyr, new_tn, disc_num, title) in renames {
            let album_dir = old_audio.parent().unwrap_or(&self.library_dir);
            let temp_audio = album_dir.join(format!(".tmp_reorder_{}_{}.opus", track_id, uuid::Uuid::new_v4()));
            if old_audio.exists() {
                std::fs::rename(&old_audio, &temp_audio)?;
            }

            let temp_lyr = if let Some(ref old_l) = old_lyr {
                let t_l = album_dir.join(format!(".tmp_reorder_lyr_{}_{}.yaml", track_id, uuid::Uuid::new_v4()));
                std::fs::rename(old_l, &t_l)?;
                Some(t_l)
            } else {
                None
            };

            temp_renames.push((track_id, temp_audio, target_audio, rel_target_audio, temp_lyr, target_lyr, rel_lyr, new_tn, disc_num, title));
        }

        for (track_id, temp_audio, target_audio, rel_target_audio, temp_lyr, target_lyr, rel_lyr, new_tn, disc_num, title) in temp_renames {
            if temp_audio.exists() {
                std::fs::rename(&temp_audio, &target_audio)?;
            }
            if let (Some(temp_l), Some(target_l)) = (temp_lyr, target_lyr) {
                if temp_l.exists() {
                    std::fs::rename(&temp_l, &target_l)?;
                }
            }

            self.db.update_track_details(
                track_id,
                &title,
                Some(new_tn),
                disc_num,
                &rel_target_audio,
                rel_lyr.as_deref(),
            )?;
        }

        Ok(())
    }

    pub fn update_track_full_metadata(&self, track_id: i64, meta: crate::metadata::AudioMeta) -> Result<()> {
        let track = self.db.get_track(track_id)?;
        let album = self.db.get_album(track.album_id)?;
        let old_abs_path = self.library_dir.join(&track.file_path);

        let mut current_meta = read_metadata(&old_abs_path).unwrap_or_default();
        if let Some(ref title) = meta.title { current_meta.title = Some(title.clone()); }
        if let Some(ref artist) = meta.artist { current_meta.artist = Some(artist.clone()); }
        if let Some(ref album_name) = meta.album { current_meta.album = Some(album_name.clone()); }
        if let Some(tn) = meta.track_number { current_meta.track_number = Some(tn); }
        if let Some(dn) = meta.disc_number { current_meta.disc_number = Some(dn); }
        if let Some(year) = meta.year { current_meta.year = Some(year); }

        if album.is_singles {
            current_meta.album = Some("Singles".to_string());
        }

        if old_abs_path.exists() {
            if let Err(e) = crate::metadata::write_metadata(&old_abs_path, &current_meta) {
                tracing::warn!("Failed to write metadata tags for {}: {}", old_abs_path.display(), e);
            }
        }

        let new_title = current_meta.title.as_deref().unwrap_or(&track.title);
        let new_track_num = current_meta.track_number.map(|n| n as i32).or(track.track_number);
        let new_disc_num = current_meta.disc_number.map(|n| n as i32).or(track.disc_number);

        let new_filename = if album.is_singles {
            format!("{}.opus", self.sanitize_filename(new_title))
        } else {
            format!("{:02} - {}.opus", new_track_num.unwrap_or(0), self.sanitize_filename(new_title))
        };

        let album_dir = old_abs_path.parent().unwrap_or(&self.library_dir);
        let target_abs_path = album_dir.join(&new_filename);

        let rel_target_path = if target_abs_path != old_abs_path {
            if old_abs_path.exists() {
                std::fs::rename(&old_abs_path, &target_abs_path)?;
            }
            target_abs_path.strip_prefix(&self.library_dir)
                .unwrap_or(&target_abs_path)
                .to_str()
                .unwrap_or("")
                .to_string()
        } else {
            track.file_path.clone()
        };

        let mut rel_lyrics_path = track.lyrics_path.clone();
        if let Some(ref l_path) = track.lyrics_path {
            let old_lyrics_abs = self.library_dir.join(l_path);
            let new_lyr_filename = if album.is_singles {
                format!("{}.yaml", self.sanitize_filename(new_title))
            } else {
                format!("{:02} - {}.yaml", new_track_num.unwrap_or(0), self.sanitize_filename(new_title))
            };
            let target_lyrics_abs = album_dir.join(&new_lyr_filename);
            if old_lyrics_abs != target_lyrics_abs && old_lyrics_abs.exists() {
                std::fs::rename(&old_lyrics_abs, &target_lyrics_abs)?;
                rel_lyrics_path = target_lyrics_abs.strip_prefix(&self.library_dir)
                    .ok()
                    .and_then(|p| p.to_str())
                    .map(|s| s.to_string());
            }
        }

        self.db.update_track_details(
            track_id,
            new_title,
            new_track_num,
            new_disc_num,
            &rel_target_path,
            rel_lyrics_path.as_deref(),
        )?;

        Ok(())
    }
}

pub fn parse_primary_artist(full_artist: &str) -> &str {
    full_artist
        .split(|c| c == ',' || c == ';')
        .next()
        .map(|s| s.trim())
        .filter(|s| !s.is_empty())
        .unwrap_or("Unknown Artist")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_fix_single_tracks_tags() {
        let temp_dir = tempfile::tempdir().unwrap();
        let lib_dir = temp_dir.path().to_path_buf();
        let db_path = lib_dir.join("ceca.db");
        let db = Database::new(&db_path).unwrap();
        let transcoder = Transcoder::new(128);
        let org = Organizer {
            library_dir: lib_dir.clone(),
            transcoder,
            db,
        };

        let artist_id = org.db.get_or_create_artist("Test Artist").unwrap();
        let album_id = org.db.get_or_create_album(artist_id, "Test Artist Singles", true, None).unwrap();
        let track_id = org.db.upsert_track(album_id, "Test Single", Some(1), Some(1), Some(10.0), "Test Single.opus", None).unwrap();
        assert!(track_id > 0);

        let res = org.fix_single_tracks_tags();
        assert!(res.is_ok());
    }

    #[test]
    fn test_reorder_album_tracks() {
        let temp_dir = tempfile::tempdir().unwrap();
        let lib_dir = temp_dir.path().to_path_buf();
        let db_path = lib_dir.join("ceca.db");
        let db = Database::new(&db_path).unwrap();
        let transcoder = Transcoder::new(128);
        let org = Organizer {
            library_dir: lib_dir.clone(),
            transcoder,
            db,
        };

        let artist_id = org.db.get_or_create_artist("Artist").unwrap();
        let album_id = org.db.get_or_create_album(artist_id, "Album", false, Some(2024)).unwrap();

        let track1_path = lib_dir.join("01 - Song A.opus");
        let track2_path = lib_dir.join("02 - Song B.opus");
        std::fs::write(&track1_path, b"dummy audio 1").unwrap();
        std::fs::write(&track2_path, b"dummy audio 2").unwrap();

        let id1 = org.db.upsert_track(album_id, "Song A", Some(1), Some(1), Some(180.0), "01 - Song A.opus", None).unwrap();
        let id2 = org.db.upsert_track(album_id, "Song B", Some(2), Some(1), Some(200.0), "02 - Song B.opus", None).unwrap();

        // Reorder: swap track 1 and track 2
        let orders = vec![(id1, 2), (id2, 1)];
        let res = org.reorder_album_tracks(album_id, &orders);
        assert!(res.is_ok());

        let t1 = org.db.get_track(id1).unwrap();
        let t2 = org.db.get_track(id2).unwrap();

        assert_eq!(t1.track_number, Some(2));
        assert_eq!(t1.file_path, "02 - Song A.opus");
        assert_eq!(t2.track_number, Some(1));
        assert_eq!(t2.file_path, "01 - Song B.opus");

        assert!(lib_dir.join("02 - Song A.opus").exists());
        assert!(lib_dir.join("01 - Song B.opus").exists());
    }

    #[test]
    fn test_update_track_full_metadata() {
        let temp_dir = tempfile::tempdir().unwrap();
        let lib_dir = temp_dir.path().to_path_buf();
        let db_path = lib_dir.join("ceca.db");
        let db = Database::new(&db_path).unwrap();
        let transcoder = Transcoder::new(128);
        let org = Organizer {
            library_dir: lib_dir.clone(),
            transcoder,
            db,
        };

        let artist_id = org.db.get_or_create_artist("Artist").unwrap();
        let album_id = org.db.get_or_create_album(artist_id, "Album", false, Some(2024)).unwrap();

        let track_path = lib_dir.join("01 - Old Title.opus");
        std::fs::write(&track_path, b"dummy audio").unwrap();

        let id = org.db.upsert_track(album_id, "Old Title", Some(1), Some(1), Some(180.0), "01 - Old Title.opus", None).unwrap();

        let meta = crate::metadata::AudioMeta {
            title: Some("New Title".to_string()),
            artist: Some("Artist".to_string()),
            album: Some("Album".to_string()),
            album_artist: None,
            track_number: Some(5),
            disc_number: Some(1),
            year: Some(2024),
            duration_secs: None,
        };

        let res = org.update_track_full_metadata(id, meta);
        assert!(res.is_ok());

        let t = org.db.get_track(id).unwrap();
        assert_eq!(t.title, "New Title");
        assert_eq!(t.track_number, Some(5));
        assert_eq!(t.file_path, "05 - New Title.opus");
        assert!(lib_dir.join("05 - New Title.opus").exists());
    }

    #[test]
    fn test_parse_primary_artist() {
        assert_eq!(parse_primary_artist("Artist 1, Artist 2"), "Artist 1");
        assert_eq!(parse_primary_artist("Artist 1; Artist 2"), "Artist 1");
        assert_eq!(parse_primary_artist("Artist 1;Artist 2"), "Artist 1");
        assert_eq!(parse_primary_artist("Solo Artist"), "Solo Artist");
    }

    #[test]
    fn test_single_track_indexing() {
        let temp_dir = tempfile::tempdir().unwrap();
        let lib_dir = temp_dir.path().to_path_buf();
        let db_path = lib_dir.join("ceca.db");
        let db = Database::new(&db_path).unwrap();
        
        let artist_id = db.get_or_create_artist("Single Artist").unwrap();
        let album_id = db.get_or_create_album(artist_id, "Single Artist Singles", true, None).unwrap();

        assert_eq!(db.get_max_track_number_for_album(album_id).unwrap(), 0);

        let id1 = db.upsert_track(album_id, "Single 1", Some(1), None, Some(180.0), "01 - Single 1.opus", None).unwrap();
        assert_eq!(db.get_max_track_number_for_album(album_id).unwrap(), 1);

        let id2 = db.upsert_track(album_id, "Single 2", Some(2), None, Some(200.0), "02 - Single 2.opus", None).unwrap();
        assert_eq!(db.get_max_track_number_for_album(album_id).unwrap(), 2);

        let t1 = db.get_track(id1).unwrap();
        let t2 = db.get_track(id2).unwrap();
        assert_eq!(t1.track_number, Some(1));
        assert_eq!(t2.track_number, Some(2));
    }
}
