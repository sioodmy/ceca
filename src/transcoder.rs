use std::path::Path;
use tokio::process::Command;
use anyhow::{Result, Context};

pub struct Transcoder {
    pub bitrate: u32,
}

impl Transcoder {
    pub fn new(bitrate: u32) -> Self {
        Self { bitrate }
    }

    pub async fn transcode_to_opus(&self, input: &Path, output: &Path) -> Result<()> {
        if let Some(parent) = output.parent() {
            tokio::fs::create_dir_all(parent).await?;
        }
        
        let status = Command::new("ffmpeg")
            .args(["-y", "-i"])
            .arg(input)
            .args(["-c:a", "libopus", "-b:a", &format!("{}k", self.bitrate), "-vn"])
            .arg(output)
            .status()
            .await
            .context("Failed to run ffmpeg")?;
            
        if !status.success() {
            anyhow::bail!("ffmpeg failed with status: {}", status);
        }
        
        Ok(())
    }
}
