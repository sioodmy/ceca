pub mod api;

use axum::Router;
use axum::routing::{get, post, put};
use std::sync::Arc;
use crate::organizer::Organizer;
use crate::config::Config;
use tower_http::cors::CorsLayer;
use serde::{Serialize, Deserialize};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ProcessingStatus {
    pub is_processing: bool,
    pub current_file: Option<String>,
    pub processed: u32,
    pub failed: u32,
    pub total: u32,
    pub errors: Vec<String>,
}

impl Default for ProcessingStatus {
    fn default() -> Self {
        Self {
            is_processing: false,
            current_file: None,
            processed: 0,
            failed: 0,
            total: 0,
            errors: Vec::new(),
        }
    }
}

pub struct AppState {
    pub organizer: Arc<tokio::sync::Mutex<Organizer>>,
    pub config: Config,
    pub processing: Arc<tokio::sync::RwLock<ProcessingStatus>>,
}

use rust_embed::RustEmbed;
use axum::response::IntoResponse;
use axum::http::{header, StatusCode, Uri};

#[derive(RustEmbed)]
#[folder = "static/"]
struct StaticAssets;

async fn static_handler(uri: Uri) -> impl IntoResponse {
    let path = uri.path().trim_start_matches('/');
    let path = if path.is_empty() { "index.html" } else { path };

    match StaticAssets::get(path) {
        Some(content) => {
            let mime = mime_guess::from_path(path).first_or_octet_stream();
            ([(header::CONTENT_TYPE, mime.as_ref())], content.data).into_response()
        }
        None => {
            if let Some(index) = StaticAssets::get("index.html") {
                ([(header::CONTENT_TYPE, "text/html")], index.data).into_response()
            } else {
                (StatusCode::NOT_FOUND, "404 Not Found").into_response()
            }
        }
    }
}

pub fn create_router(state: Arc<AppState>) -> Router {
    let api_routes = Router::new()
        // Library
        .route("/library", get(api::get_library))
        .route("/stats", get(api::get_stats))
        .route("/recent", get(api::get_recent_albums))
        
        // Artists
        .route("/artists", get(api::list_artists))
        .route("/artists/{id}", get(api::get_artist)
            .put(api::update_artist)
            .delete(api::delete_artist))
            
        // Albums
        .route("/albums/{id}", get(api::get_album)
            .put(api::update_album)
            .delete(api::delete_album))
        .route("/albums/{id}/cover", put(api::upload_cover))
        .route("/albums/{id}/reorder", post(api::reorder_album_tracks))
        
        // Tracks
        .route("/tracks/{id}", get(api::get_track)
            .put(api::update_track)
            .delete(api::delete_track))
        .route("/tracks/{id}/stream", get(api::stream_track))
        
        // Lyrics
        .route("/tracks/{id}/lyrics", get(api::get_lyrics)
            .put(api::update_lyrics)
            .delete(api::delete_lyrics))
        .route("/tracks/{id}/lyrics/refetch", post(api::refetch_lyrics))
            
        // Covers
        .route("/cover/{*path}", get(api::serve_cover))
        
        // Import/Process
        .route("/import", post(api::import_files))
        .route("/import/youtube", post(api::import_youtube))
        .route("/new_files", get(api::list_new_files))
        .route("/new_files/{*filename}", put(api::update_new_file).delete(api::delete_new_file))
        .route("/process", post(api::process_new))
        .route("/process/status", get(api::get_process_status))
        
        // Search
        .route("/search", get(api::search));

    Router::new()
        .nest("/api", api_routes)
        .fallback(static_handler)
        .with_state(state)
        .layer(CorsLayer::permissive())
        .layer(axum::extract::DefaultBodyLimit::disable())
}
