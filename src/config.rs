use std::path::PathBuf;
use clap::Parser;

#[derive(Parser, Debug, Clone)]
#[command(name = "ceca", about = "Music library organizer")]
pub struct Config {
    /// Path to the music library directory
    #[arg(short, long, default_value = ".")]
    pub library_dir: PathBuf,

    /// Opus encoding bitrate in kbps
    #[arg(short, long, default_value = "128")]
    pub bitrate: u32,

    /// Web server port
    #[arg(short, long, default_value = "3000")]
    pub port: u16,
}
