use std::path::{Path, PathBuf};
use lofty::prelude::*;
use lofty::probe::Probe;
use lofty::picture::PictureType;
use anyhow::Result;
use std::fs;

pub fn extract_cover(audio_path: &Path) -> Result<Option<Vec<u8>>> {
    let tagged_file = Probe::open(audio_path)?
        .read()
        .map_err(|e| anyhow::anyhow!("Failed to read metadata: {}", e))?;
    
    if let Some(tag) = tagged_file.primary_tag().or_else(|| tagged_file.first_tag()) {
        for pic in tag.pictures() {
            if pic.pic_type() == PictureType::CoverFront {
                return Ok(Some(pic.data().to_vec()));
            }
        }
    }
    Ok(None)
}

pub fn save_cover(image_data: &[u8], output_path: &Path) -> Result<()> {
    if let Some(parent) = output_path.parent() {
        fs::create_dir_all(parent)?;
    }
    let img = image::load_from_memory(image_data)?;
    let rgb = img.to_rgb8();
    let mut out = fs::File::create(output_path)?;
    let encoder = image::codecs::jpeg::JpegEncoder::new_with_quality(&mut out, 90);
    rgb.write_with_encoder(encoder)?;
    Ok(())
}

pub fn find_cover_in_dir(dir: &Path) -> Option<PathBuf> {
    let names = ["cover.jpg", "cover.png", "folder.jpg", "folder.png", "front.jpg", "front.png"];
    if let Ok(entries) = fs::read_dir(dir) {
        for entry in entries.flatten() {
            let path = entry.path();
            if let Some(name) = path.file_name().and_then(|n| n.to_str()) {
                if names.contains(&name.to_lowercase().as_str()) {
                    return Some(path);
                }
            }
        }
    }
    None
}
