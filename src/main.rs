use clap::Parser;
use ceca::config::Config;
use ceca::organizer::Organizer;
use ceca::web::{create_router, AppState, ProcessingStatus};
use std::sync::Arc;
use tokio::sync::{Mutex, RwLock};

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    // Initialize tracing
    tracing_subscriber::fmt::init();
    
    // Parse CLI args
    let config = Config::parse();
    
    // Resolve library dir to absolute path
    let library_dir = std::fs::canonicalize(&config.library_dir)
        .or_else(|_| {
            std::fs::create_dir_all(&config.library_dir)?;
            std::fs::canonicalize(&config.library_dir)
        })?;
    
    // Create new/ directory if it doesn't exist
    std::fs::create_dir_all(library_dir.join("new"))?;
    
    // Initialize organizer (which creates the database)
    let organizer = Organizer::new(library_dir.clone(), config.bitrate)?;
    
    // Create app state
    let state = Arc::new(AppState {
        organizer: Arc::new(Mutex::new(organizer)),
        config: config.clone(),
        processing: Arc::new(RwLock::new(ProcessingStatus::default())),
    });
    
    // Create router
    let app = create_router(state);
    
    // Start server
    let addr = format!("0.0.0.0:{}", config.port);
    println!("🎵 Ceca is running at http://localhost:{}", config.port);
    let listener = tokio::net::TcpListener::bind(&addr).await?;
    axum::serve(listener, app).await?;
    
    Ok(())
}
