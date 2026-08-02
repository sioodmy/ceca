use std::path::Path;
use std::fs;
use serde::{Deserialize, Serialize};
use anyhow::Result;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct LyricsLine {
    pub time: f64,
    pub text: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SyncedLyrics {
    pub lines: Vec<LyricsLine>,
}

#[derive(Serialize, Deserialize)]
struct YamlLyricsLine {
    time: String,
    text: String,
}

#[derive(Serialize, Deserialize)]
struct YamlSyncedLyrics {
    lines: Vec<YamlLyricsLine>,
}

#[derive(Deserialize)]
struct LrclibResponse {
    #[serde(rename = "syncedLyrics")]
    synced_lyrics: Option<String>,
}

pub async fn fetch_lyrics(artist: &str, title: &str, album: Option<&str>, duration_secs: f64) -> Result<Option<SyncedLyrics>> {
    let client = reqwest::Client::new();
    let mut req = client.get("https://lrclib.net/api/get")
        .query(&[
            ("artist_name", artist),
            ("track_name", title),
        ]);
        
    if let Some(a) = album {
        if !a.is_empty() {
            req = req.query(&[("album_name", a)]);
        }
    }
    
    let resp = req
        .query(&[("duration", &format!("{:.0}", duration_secs))])
        .header("User-Agent", "ceca/0.1.0 (https://github.com/ceca)")
        .send()
        .await?;

    if !resp.status().is_success() {
        return Ok(None);
    }

    let data: LrclibResponse = resp.json().await?;
    if let Some(lrc) = data.synced_lyrics {
        return Ok(Some(parse_lrc(&lrc)));
    }
    Ok(None)
}

pub fn parse_lrc(lrc_text: &str) -> SyncedLyrics {
    let mut lines = Vec::new();
    for line in lrc_text.lines() {
        if line.starts_with('[') {
            if let Some(end_idx) = line.find(']') {
                let time_str = &line[1..end_idx];
                let text = line[end_idx + 1..].trim().to_string();
                
                let parts: Vec<&str> = time_str.split(':').collect();
                if parts.len() == 2 {
                    if let (Ok(min), Ok(sec)) = (parts[0].parse::<f64>(), parts[1].parse::<f64>()) {
                        lines.push(LyricsLine {
                            time: min * 60.0 + sec,
                            text,
                        });
                    }
                }
            }
        }
    }
    SyncedLyrics { lines }
}

pub fn save_lyrics(lyrics: &SyncedLyrics, path: &Path) -> Result<()> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)?;
    }
    
    let yaml_lyrics = YamlSyncedLyrics {
        lines: lyrics.lines.iter().map(|line| YamlLyricsLine {
            time: format!("{:.2}s", line.time),
            text: line.text.clone(),
        }).collect(),
    };
    
    let yaml = serde_yaml::to_string(&yaml_lyrics)?;
    fs::write(path, yaml)?;
    Ok(())
}

pub fn load_lyrics(path: &Path) -> Result<SyncedLyrics> {
    let yaml = fs::read_to_string(path)?;
    // Try to parse the new format first
    if let Ok(yaml_lyrics) = serde_yaml::from_str::<YamlSyncedLyrics>(&yaml) {
        let lines = yaml_lyrics.lines.into_iter().map(|line| {
            let time_str = line.time.strip_suffix('s').unwrap_or(&line.time);
            let time = time_str.parse::<f64>().unwrap_or(0.0);
            LyricsLine { time, text: line.text }
        }).collect();
        return Ok(SyncedLyrics { lines });
    }
    
    // Fallback to old format
    let lyrics = serde_yaml::from_str(&yaml)?;
    Ok(lyrics)
}

pub fn format_lrc(lyrics: &SyncedLyrics) -> String {
    let mut res = String::new();
    for line in &lyrics.lines {
        let mins = (line.time / 60.0).floor() as u32;
        let secs = line.time % 60.0;
        res.push_str(&format!("[{:02}:{:05.2}] {}\n", mins, secs, line.text));
    }
    res
}
