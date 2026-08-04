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
    time: f64,
    text: String,
}

#[derive(Serialize, Deserialize)]
struct YamlSyncedLyrics {
    lines: Vec<YamlLyricsLine>,
}

#[derive(Deserialize)]
struct YamlLyricsLineHelper {
    time: serde_yaml::Value,
    text: String,
}

#[derive(Deserialize)]
struct YamlSyncedLyricsHelper {
    lines: Vec<YamlLyricsLineHelper>,
}

#[derive(Deserialize)]
struct LrclibResponse {
    #[serde(rename = "syncedLyrics")]
    synced_lyrics: Option<String>,
}

pub async fn fetch_lyrics(artist: &str, title: &str, album: Option<&str>, duration_secs: Option<f64>) -> Result<Option<SyncedLyrics>> {
    let client = reqwest::Client::new();
    let mut req = client.get("https://lrclib.net/api/get")
        .query(&[
            ("artist_name", artist),
            ("track_name", title),
        ]);
        
    if let Some(a) = album {
        if !a.trim().is_empty() {
            req = req.query(&[("album_name", a.trim())]);
        }
    }

    if let Some(d) = duration_secs {
        if d > 0.0 {
            req = req.query(&[("duration", &format!("{:.0}", d))]);
        }
    }
    
    let resp = req
        .header("User-Agent", "ceca/0.1.0 (https://github.com/ceca)")
        .send()
        .await?;

    if resp.status().is_success() {
        if let Ok(data) = resp.json::<LrclibResponse>().await {
            if let Some(lrc) = data.synced_lyrics {
                if !lrc.trim().is_empty() {
                    return Ok(Some(parse_lrc(&lrc)));
                }
            }
        }
    }

    // Fallback: search endpoint if get did not return synced lyrics
    let mut search_req = client.get("https://lrclib.net/api/search")
        .query(&[
            ("artist_name", artist),
            ("track_name", title),
        ]);
    if let Some(a) = album {
        if !a.trim().is_empty() {
            search_req = search_req.query(&[("album_name", a.trim())]);
        }
    }

    if let Ok(search_resp) = search_req
        .header("User-Agent", "ceca/0.1.0 (https://github.com/ceca)")
        .send()
        .await
    {
        if search_resp.status().is_success() {
            if let Ok(results) = search_resp.json::<Vec<LrclibResponse>>().await {
                for item in results {
                    if let Some(lrc) = item.synced_lyrics {
                        if !lrc.trim().is_empty() {
                            return Ok(Some(parse_lrc(&lrc)));
                        }
                    }
                }
            }
        }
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
            time: (line.time * 100.0).round() / 100.0,
            text: line.text.clone(),
        }).collect(),
    };
    
    let yaml = serde_yaml::to_string(&yaml_lyrics)?;
    fs::write(path, yaml)?;
    Ok(())
}

pub fn load_lyrics(path: &Path) -> Result<SyncedLyrics> {
    let yaml = fs::read_to_string(path)?;
    if let Ok(yaml_lyrics) = serde_yaml::from_str::<YamlSyncedLyricsHelper>(&yaml) {
        let lines = yaml_lyrics.lines.into_iter().map(|line| {
            let time = match line.time {
                serde_yaml::Value::Number(n) => n.as_f64().unwrap_or(0.0),
                serde_yaml::Value::String(s) => {
                    let time_str = s.strip_suffix('s').unwrap_or(&s);
                    time_str.parse::<f64>().unwrap_or(0.0)
                }
                _ => 0.0,
            };
            LyricsLine { time, text: line.text }
        }).collect();
        return Ok(SyncedLyrics { lines });
    }
    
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

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::NamedTempFile;

    #[test]
    fn test_save_and_load_lyrics_no_s_suffix() {
        let lyrics = SyncedLyrics {
            lines: vec![
                LyricsLine { time: 0.0, text: "Line 1".to_string() },
                LyricsLine { time: 11.52, text: "Line 2".to_string() },
            ],
        };
        let file = NamedTempFile::new().unwrap();
        let path = file.path();

        save_lyrics(&lyrics, path).unwrap();

        let yaml_str = fs::read_to_string(path).unwrap();
        assert!(!yaml_str.contains("11.52s"), "YAML should not contain 's' suffix in time fields");
        assert!(yaml_str.contains("11.52"), "YAML should contain 11.52");

        let loaded = load_lyrics(path).unwrap();
        assert_eq!(loaded.lines.len(), 2);
        assert!((loaded.lines[1].time - 11.52).abs() < 1e-5);
    }

    #[test]
    fn test_load_lyrics_with_legacy_s_suffix() {
        let legacy_yaml = r#"
lines:
- time: 11.52s
  text: Legacy Line
"#;
        let file = NamedTempFile::new().unwrap();
        fs::write(file.path(), legacy_yaml).unwrap();

        let loaded = load_lyrics(file.path()).unwrap();
        assert_eq!(loaded.lines.len(), 1);
        assert!((loaded.lines[0].time - 11.52).abs() < 1e-5);
    }
}
