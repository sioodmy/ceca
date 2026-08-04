use std::path::Path;
use lofty::prelude::*;
use lofty::probe::Probe;
use lofty::tag::ItemKey;
use std::process::Command;
use anyhow::Result;

use serde::{Serialize, Deserialize};

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct AudioMeta {
    pub title: Option<String>,
    pub artist: Option<String>,
    pub album: Option<String>,
    pub album_artist: Option<String>,
    pub track_number: Option<u32>,
    pub disc_number: Option<u32>,
    pub year: Option<i32>,
    pub duration_secs: Option<f64>,
}

pub fn read_metadata(path: &Path) -> Result<AudioMeta> {
    let tagged_file = Probe::open(path)?
        .read()
        .map_err(|e| anyhow::anyhow!("Failed to read metadata: {}", e))?;
    
    let mut meta = AudioMeta::default();
    
    if let Some(tag) = tagged_file.primary_tag().or_else(|| tagged_file.first_tag()) {
        meta.title = tag.title().map(|s| s.into_owned());
        meta.artist = tag.artist().map(|s| s.into_owned());
        meta.album = tag.album().map(|s| s.into_owned());
        meta.album_artist = tag.get_string(&ItemKey::AlbumArtist).map(|s| s.to_string());
        meta.track_number = tag.track();
        meta.disc_number = tag.disk();
        meta.year = tag.year().map(|y| y as i32);
    }
    
    meta.duration_secs = tagged_file.properties().duration().as_secs_f64().into();
    if meta.duration_secs.unwrap_or(0.0) == 0.0 {
        if let Ok(dur) = get_duration_ffprobe(path) {
            meta.duration_secs = Some(dur);
        }
    }
    
    Ok(meta)
}

pub fn get_duration_ffprobe(path: &Path) -> Result<f64> {
    let output = Command::new("ffprobe")
        .args(["-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1"])
        .arg(path)
        .output()?;
        
    let output_str = String::from_utf8_lossy(&output.stdout);
    output_str.trim().parse::<f64>().map_err(|e| anyhow::anyhow!("Failed to parse duration: {}", e))
}

pub fn is_audio_file(path: &Path) -> bool {
    let exts = ["mp3", "flac", "ogg", "opus", "m4a", "wav", "wma", "aac", "aiff", "alac", "wv", "ape"];
    path.extension()
        .and_then(|e| e.to_str())
        .map(|e| exts.contains(&e.to_lowercase().as_str()))
        .unwrap_or(false)
}

pub fn write_metadata(path: &Path, meta: &AudioMeta) -> Result<()> {
    let mut tagged_file = Probe::open(path)?
        .read()
        .map_err(|e| anyhow::anyhow!("Failed to read file for writing metadata: {}", e))?;

    if tagged_file.primary_tag_mut().is_none() && tagged_file.first_tag_mut().is_none() {
        let tag_type = tagged_file.primary_tag_type();
        tagged_file.insert_tag(lofty::tag::Tag::new(tag_type));
    }

    let tag = if let Some(t) = tagged_file.primary_tag_mut() {
        t
    } else if let Some(t) = tagged_file.first_tag_mut() {
        t
    } else {
        return Ok(());
    };

    if let Some(ref title) = meta.title {
        tag.set_title(title.clone());
    }
    if let Some(ref artist) = meta.artist {
        tag.set_artist(artist.clone());
    }
    if let Some(ref album) = meta.album {
        tag.set_album(album.clone());
    }
    if let Some(track_number) = meta.track_number {
        tag.set_track(track_number);
    }
    if let Some(disc_number) = meta.disc_number {
        tag.set_disk(disc_number);
    }
    if let Some(year) = meta.year {
        tag.set_year(year as u32);
    }
    tag.save_to_path(path, lofty::config::WriteOptions::new())
        .map_err(|e| anyhow::anyhow!("Failed to write metadata: {}", e))?;

    Ok(())
}
