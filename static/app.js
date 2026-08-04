// State Management
const state = {
    currentView: 'library',
    library: [],
    artists: [],
    albums: [],
    currentAlbum: null,
    currentTrack: null,
    processing: { is_processing: false },
    searchResults: [],
    lyricsLines: []
};

// API Base
const API = {
    base: '/api',
    async get(endpoint) {
        const res = await fetch(`${this.base}${endpoint}`);
        if (!res.ok) throw new Error('API Error');
        return res.json();
    },
    async post(endpoint, data) {
        const res = await fetch(`${this.base}${endpoint}`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data)
        });
        if (!res.ok) throw new Error('API Error');
        const text = await res.text();
        return text ? JSON.parse(text) : null;
    },
    async put(endpoint, data) {
        const res = await fetch(`${this.base}${endpoint}`, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data)
        });
        if (!res.ok) throw new Error('API Error');
        const text = await res.text();
        return text ? JSON.parse(text) : null;
    },
    async delete(endpoint) {
        const res = await fetch(`${this.base}${endpoint}`, { method: 'DELETE' });
        if (!res.ok) throw new Error('API Error');
        const text = await res.text();
        return text ? JSON.parse(text) : null;
    }
};

// Utility
function showToast(message) {
    const snackbar = document.getElementById('snackbar');
    snackbar.textContent = message;
    snackbar.classList.add('show');
    setTimeout(() => snackbar.classList.remove('show'), 3000);
}

function formatTime(seconds) {
    if (!seconds) return '00:00';
    const m = Math.floor(seconds / 60);
    const s = Math.floor(seconds % 60);
    return `${m.toString().padStart(2, '0')}:${s.toString().padStart(2, '0')}`;
}

function parseTime(timeStr) {
    const parts = timeStr.split(':');
    if (parts.length === 2) {
        return parseFloat(parts[0]) * 60 + parseFloat(parts[1]);
    }
    return parseFloat(timeStr);
}

// Routing
function handleRoute() {
    const hash = window.location.hash.slice(1) || 'library';
    const [view, id] = hash.split('/');
    
    // Update nav active state
    document.querySelectorAll('.nav-item').forEach(el => {
        if (el.dataset.view) {
            el.classList.toggle('active', el.dataset.view === view);
        }
    });

    // Update views
    document.querySelectorAll('.view').forEach(el => {
        el.classList.remove('active');
    });

    const targetView = document.getElementById(`view-${view}`);
    if (targetView) {
        targetView.classList.add('active');
        loadViewData(view, id);
    }
}

async function loadViewData(view, id) {
    if (view === 'library') {
        loadLibrary();
        loadStats();
    } else if (view === 'album' && id) {
        loadAlbumDetails(id);
    } else if (view === 'import') {
        loadReviewFiles();
    }
}

window.addEventListener('hashchange', handleRoute);
window.addEventListener('DOMContentLoaded', handleRoute);

// Library View
async function loadLibrary() {
    try {
        const artists = await API.get('/artists');
        const container = document.getElementById('library-content');
        container.innerHTML = '';
        
        for (const artist of artists) {
            const artistData = await API.get(`/artists/${artist.id}`);
            
            for (const albumObj of artistData.albums) {
                const album = albumObj.album;
                const card = document.createElement('div');
                card.className = 'card';
                card.onclick = () => window.location.hash = `album/${album.id}`;
                
                const coverUrl = album.cover_path ? `/api/cover/${album.cover_path}?t=${Date.now()}` : 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 24 24" fill="%23ccc"><path d="M12 3v10.55c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4V7h4V3h-6z"/></svg>';
                
                card.innerHTML = `
                    <div class="card-img-container">
                        <img src="${coverUrl}" alt="${album.title}" onerror="this.src='data:image/svg+xml;utf8,<svg xmlns=\\'http://www.w3.org/2000/svg\\' viewBox=\\'0 0 24 24\\' fill=\\'%23ccc\\'><path d=\\'M12 3v10.55c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4V7h4V3h-6z\\'/></svg>'">
                    </div>
                    <div class="card-content">
                        <h3 class="title-medium" style="white-space: nowrap; overflow: hidden; text-overflow: ellipsis;">${album.title}</h3>
                        <p class="body-medium text-variant">${artist.name}</p>
                    </div>
                `;
                container.appendChild(card);
            }
        }
        
        try {
            const recentAlbums = await API.get('/recent');
            const recentContainer = document.getElementById('recent-albums-content');
            const recentSection = document.getElementById('recent-albums-section');
            if (recentAlbums && recentAlbums.length > 0) {
                recentContainer.innerHTML = '';
                recentSection.style.display = 'block';
                for (const album of recentAlbums) {
                    const artist = artists.find(a => a.id === album.artist_id);
                    const artistName = artist ? artist.name : 'Unknown Artist';
                    
                    const card = document.createElement('div');
                    card.className = 'card';
                    card.onclick = () => window.location.hash = `album/${album.id}`;
                    
                    const coverUrl = album.cover_path ? `/api/cover/${album.cover_path}?t=${Date.now()}` : 'data:image/svg+xml;utf8,<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 24 24" fill="%23ccc"><path d="M12 3v10.55c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4V7h4V3h-6z"/></svg>';
                    
                    card.innerHTML = `
                        <div class="card-img-container">
                            <img src="${coverUrl}" alt="${album.title}" onerror="this.src='data:image/svg+xml;utf8,<svg xmlns=\\'http://www.w3.org/2000/svg\\' viewBox=\\'0 0 24 24\\' fill=\\'%23ccc\\'><path d=\\'M12 3v10.55c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4V7h4V3h-6z\\'/></svg>'">
                        </div>
                        <div class="card-content">
                            <h3 class="title-medium" style="white-space: nowrap; overflow: hidden; text-overflow: ellipsis;">${album.title}</h3>
                            <p class="body-medium text-variant">${artistName}</p>
                        </div>
                    `;
                    recentContainer.appendChild(card);
                }
            } else {
                recentSection.style.display = 'none';
            }
        } catch (e) {
            console.error('Failed to load recent albums', e);
        }

    } catch (e) {
        console.error(e);
        showToast('Failed to load library');
    }
}

async function loadStats() {
    try {
        const stats = await API.get('/stats');
        document.getElementById('library-stats').textContent = 
            `${stats.total_artists} Artists • ${stats.total_albums} Albums • ${stats.total_tracks} Tracks`;
    } catch (e) {
        console.error(e);
    }
}

// Album Detail View
async function loadAlbumDetails(id) {
    try {
        const data = await API.get(`/albums/${id}`);
        state.currentAlbum = data;
        const container = document.getElementById('album-detail-content');
        
        const album = data.album;
        const tracks = data.tracks;
        
        const coverUrl = album.cover_path ? `/api/cover/${album.cover_path}?t=${Date.now()}` : '';
        
        let html = `
            <div class="album-header">
                <img src="${coverUrl}" class="album-cover-large" alt="Cover" onerror="this.src='data:image/svg+xml;utf8,<svg xmlns=\\'http://www.w3.org/2000/svg\\' viewBox=\\'0 0 24 24\\' fill=\\'%23ccc\\'><path d=\\'M12 3v10.55c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4V7h4V3h-6z\\'/></svg>'">
                <div class="album-info">
                    <h1 class="display-medium">${album.title}</h1>
                    <p class="title-large text-variant">Year: ${album.year || 'Unknown'}</p>
                    <div style="margin-top: 16px; display: flex; gap: 8px; flex-wrap: wrap;">
                        <button class="button-filled" id="save-track-order-btn" style="display: none;" onclick="saveTrackOrder('${id}')">
                            <span class="material-symbols-outlined">save</span> Save Track Order
                        </button>
                        <button class="button-outlined" onclick="openMetadataEditor('album', '${id}')">
                            <span class="material-symbols-outlined">edit</span> Edit Album
                        </button>
                        <button class="button-outlined" style="color: var(--md-sys-color-error); border-color: var(--md-sys-color-error);" onclick="deleteAlbum('${id}')">
                            <span class="material-symbols-outlined">delete</span> Delete Album
                        </button>
                    </div>
                </div>
            </div>
            <div class="track-list">
        `;
        
        tracks.forEach(track => {
            html += `
                <div class="track-item" draggable="true" data-id="${track.id}">
                    <span class="material-symbols-outlined drag-handle" style="cursor: grab; color: var(--md-sys-color-on-surface-variant); margin-right: 8px;">drag_indicator</span>
                    <div class="track-number">${track.track_number || ''}</div>
                    <div class="track-title title-medium">${track.title}</div>
                    <div class="track-duration body-medium text-variant">${formatTime(track.duration_secs)}</div>
                    <div class="track-actions">
                        <button class="icon-button" title="Play/Lyrics" onclick="openLyricsEditor('${track.id}')">
                            <span class="material-symbols-outlined">lyrics</span>
                        </button>
                        <button class="icon-button" title="Edit" onclick="openMetadataEditor('track', '${track.id}')">
                            <span class="material-symbols-outlined">edit</span>
                        </button>
                        <button class="icon-button" title="Delete" style="color: var(--md-sys-color-error);" onclick="deleteTrack('${track.id}')">
                            <span class="material-symbols-outlined">delete</span>
                        </button>
                    </div>
                </div>
            `;
        });
        
        html += `</div>`;
        container.innerHTML = html;
        
        // Setup drag and drop for tracks
        const trackList = container.querySelector('.track-list');
        const trackItems = trackList.querySelectorAll('.track-item');
        
        let draggedItem = null;
        
        trackItems.forEach(item => {
            item.addEventListener('dragstart', function(e) {
                draggedItem = this;
                e.dataTransfer.effectAllowed = 'move';
                e.dataTransfer.setData('text/plain', this.dataset.id);
                setTimeout(() => this.style.opacity = '0.5', 0);
            });
            
            item.addEventListener('dragend', function() {
                this.style.opacity = '1';
                trackItems.forEach(i => {
                    i.style.borderTop = 'none';
                    i.style.borderBottom = 'none';
                });
            });
            
            item.addEventListener('dragover', function(e) {
                e.preventDefault();
                e.dataTransfer.dropEffect = 'move';
                
                const bounding = this.getBoundingClientRect();
                const offset = bounding.y + (bounding.height / 2);
                
                if (e.clientY - offset > 0) {
                    this.style.borderTop = 'none';
                    this.style.borderBottom = '2px solid var(--md-sys-color-primary)';
                } else {
                    this.style.borderTop = '2px solid var(--md-sys-color-primary)';
                    this.style.borderBottom = 'none';
                }
            });
            
            item.addEventListener('dragleave', function() {
                this.style.borderTop = 'none';
                this.style.borderBottom = 'none';
            });
            
            item.addEventListener('drop', function(e) {
                e.preventDefault();
                this.style.borderTop = 'none';
                this.style.borderBottom = 'none';
                
                if (this === draggedItem) return;
                
                const bounding = this.getBoundingClientRect();
                const offset = bounding.y + (bounding.height / 2);
                
                if (e.clientY - offset > 0) {
                    this.after(draggedItem);
                } else {
                    this.before(draggedItem);
                }
                
                // Update track numbers visually in UI
                const newItems = trackList.querySelectorAll('.track-item');
                newItems.forEach((node, index) => {
                    const newTrackNum = index + 1;
                    const numElement = node.querySelector('.track-number');
                    if (numElement) {
                        numElement.textContent = newTrackNum;
                    }
                });

                // Show save button
                const saveBtn = document.getElementById('save-track-order-btn');
                if (saveBtn) {
                    saveBtn.style.display = 'inline-flex';
                }
            });
        });
        
    } catch (e) {
        console.error(e);
        showToast('Failed to load album');
    }
}

async function saveTrackOrder(albumId) {
    const saveBtn = document.getElementById('save-track-order-btn');
    if (saveBtn) saveBtn.disabled = true;
    try {
        const items = document.querySelectorAll('.track-list .track-item');
        const tracks = Array.from(items).map((node, index) => ({
            id: parseInt(node.dataset.id),
            track_number: index + 1
        }));

        await API.post(`/albums/${albumId}/reorder`, { tracks });
        showToast('Track order updated successfully');
        loadAlbumDetails(albumId);
    } catch (e) {
        console.error(e);
        showToast('Failed to save track order');
        if (saveBtn) saveBtn.disabled = false;
    }
}

async function deleteAlbum(id) {
    if (!confirm('Are you sure you want to permanently delete this album and all its tracks? This action cannot be undone.')) {
        return;
    }
    try {
        await API.delete(`/albums/${id}`);
        showToast('Album deleted successfully');
        window.location.hash = 'library';
    } catch (e) {
        console.error(e);
        showToast('Failed to delete album');
    }
}

async function deleteTrack(id) {
    if (!confirm('Are you sure you want to permanently delete this track? This action cannot be undone.')) {
        return;
    }
    try {
        await API.delete(`/tracks/${id}`);
        showToast('Track deleted successfully');
        if (state.currentAlbum) {
            loadAlbumDetails(state.currentAlbum.album.id);
        }
    } catch (e) {
        console.error(e);
        showToast('Failed to delete track');
    }
}

// Metadata Editor
const dialog = document.getElementById('metadata-dialog');
const metaForm = document.getElementById('metadata-form');

async function openMetadataEditor(type, id) {
    document.getElementById('meta-type').value = type;
    document.getElementById('meta-id').value = id;
    
    // reset fields
    document.getElementById('meta-title').value = '';
    document.getElementById('meta-artist').value = '';
    document.getElementById('meta-album').value = '';
    document.getElementById('meta-track').value = '';
    document.getElementById('meta-disc').value = '';
    document.getElementById('meta-year').value = '';
    document.getElementById('meta-cover-preview').src = '';
    
    document.getElementById('field-artist').style.display = 'none';
    document.getElementById('field-album').style.display = 'none';
    document.getElementById('field-track').style.display = 'none';
    document.getElementById('field-disc').style.display = 'none';
    document.getElementById('field-year').style.display = 'none';
    
    if (type === 'album') {
        const data = await API.get(`/albums/${id}`);
        document.getElementById('meta-title').value = data.album.title || '';
        document.getElementById('meta-year').value = data.album.year || '';
        document.getElementById('meta-cover-preview').src = data.album.cover_path ? `/api/cover/${data.album.cover_path}?t=${Date.now()}` : '';
        document.getElementById('meta-single').checked = !!data.album.is_singles;
        toggleMetaSingleRelease();
        document.getElementById('field-album').style.display = 'block';
        document.getElementById('field-year').style.display = 'block';
        document.getElementById('cover-editor').style.display = 'block';
    } else if (type === 'track') {
        const track = await API.get(`/tracks/${id}`);
        document.getElementById('meta-title').value = track.title || '';
        document.getElementById('meta-artist').value = track.artist_name || '';
        document.getElementById('meta-album').value = track.album_title || '';
        document.getElementById('meta-track').value = track.track_number || '';
        document.getElementById('meta-disc').value = track.disc_number || 1;

        const isSingle = track.is_singles || (track.album_title && (track.album_title.endsWith('Singles') || track.album_title === 'Singles' || track.album_title.endsWith(' - Single')));
        document.getElementById('meta-single').checked = !!isSingle;
        toggleMetaSingleRelease();

        document.getElementById('field-artist').style.display = 'block';
        document.getElementById('field-album').style.display = 'block';
        document.getElementById('field-track').style.display = 'block';
        document.getElementById('field-disc').style.display = 'block';
        document.getElementById('field-year').style.display = 'block';
        document.getElementById('cover-editor').style.display = 'none';
    }
    
    dialog.showModal();
}

document.getElementById('meta-cancel').onclick = () => dialog.close();

metaForm.onsubmit = async (e) => {
    e.preventDefault();
    const type = document.getElementById('meta-type').value;
    const id = document.getElementById('meta-id').value;
    
    try {
        if (type === 'album') {
            await API.put(`/albums/${id}`, {
                title: document.getElementById('meta-title').value,
                year: parseInt(document.getElementById('meta-year').value) || 0
            });
            // Handle cover upload if changed
            const fileInput = document.getElementById('cover-input');
            if (fileInput.files.length > 0) {
                const formData = new FormData();
                formData.append('file', fileInput.files[0]);
                await fetch(`/api/albums/${id}/cover`, {
                    method: 'PUT',
                    body: formData
                });
            }
            loadAlbumDetails(id);
        } else if (type === 'track') {
            const trackNum = parseInt(document.getElementById('meta-track').value);
            const discNum = parseInt(document.getElementById('meta-disc').value);
            const yearVal = parseInt(document.getElementById('meta-year').value);
            const isSingleChecked = document.getElementById('meta-single').checked;
            const albumVal = isSingleChecked ? 'Singles' : document.getElementById('meta-album').value;

            await API.put(`/tracks/${id}`, {
                title: document.getElementById('meta-title').value || null,
                artist: document.getElementById('meta-artist').value || null,
                album: albumVal || null,
                track_number: isNaN(trackNum) ? null : trackNum,
                disc_number: isNaN(discNum) ? null : discNum,
                year: isNaN(yearVal) ? null : yearVal
            });
            if (state.currentAlbum) {
                loadAlbumDetails(state.currentAlbum.album.id);
            }
        }
        showToast('Metadata updated successfully');
        dialog.close();
    } catch (e) {
        console.error(e);
        showToast('Failed to update metadata');
    }
};

// Cover upload preview
const coverEditor = document.getElementById('cover-editor');
const coverInput = document.getElementById('cover-input');

coverEditor.onclick = () => coverInput.click();

coverEditor.addEventListener('dragover', (e) => {
    e.preventDefault();
    coverEditor.style.border = '2px dashed var(--md-sys-color-primary)';
});

coverEditor.addEventListener('dragleave', (e) => {
    e.preventDefault();
    coverEditor.style.border = 'none';
});

coverEditor.addEventListener('drop', (e) => {
    e.preventDefault();
    coverEditor.style.border = 'none';
    if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
        coverInput.files = e.dataTransfer.files;
        const reader = new FileReader();
        reader.onload = (ev) => document.getElementById('meta-cover-preview').src = ev.target.result;
        reader.readAsDataURL(e.dataTransfer.files[0]);
    }
});

coverInput.onchange = (e) => {
    if (e.target.files && e.target.files[0]) {
        const reader = new FileReader();
        reader.onload = (ev) => document.getElementById('meta-cover-preview').src = ev.target.result;
        reader.readAsDataURL(e.target.files[0]);
    }
};

// Import / Drag & Drop
const dropZone = document.getElementById('drop-zone');
const fileInput = document.getElementById('file-input');
const folderInput = document.getElementById('folder-input');
const importStatus = document.getElementById('import-status');

if (document.getElementById('btn-browse-files')) {
    document.getElementById('btn-browse-files').onclick = (e) => { e.stopPropagation(); fileInput.click(); };
}
if (document.getElementById('btn-browse-folders')) {
    document.getElementById('btn-browse-folders').onclick = (e) => { e.stopPropagation(); folderInput.click(); };
}

const ytUrlInput = document.getElementById('youtube-url');
const ytDownloadBtn = document.getElementById('btn-youtube-download');
const ytZone = document.getElementById('youtube-zone');

if (ytDownloadBtn) {
    ytDownloadBtn.onclick = async () => {
        const url = ytUrlInput.value.trim();
        if (!url) return;
        
        try {
            ytDownloadBtn.disabled = true;
            ytDownloadBtn.innerHTML = '<span class="material-symbols-outlined">sync</span> Downloading...';
            showToast('Downloading from YouTube...');
            
            const res = await fetch('/api/import/youtube', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ url })
            });
            
            if (res.ok) {
                showToast('Downloaded successfully. Please review metadata.');
                ytUrlInput.value = '';
                loadReviewFiles();
            } else {
                showToast('Failed to download from YouTube');
            }
        } catch(e) {
            console.error(e);
            showToast('Failed to download from YouTube');
        } finally {
            ytDownloadBtn.disabled = false;
            ytDownloadBtn.innerHTML = '<span class="material-symbols-outlined">download</span> Download';
        }
    };
}

['dragenter', 'dragover', 'dragleave', 'drop'].forEach(eventName => {
    dropZone.addEventListener(eventName, preventDefaults, false);
    document.body.addEventListener(eventName, preventDefaults, false);
});

function preventDefaults(e) {
    e.preventDefault();
    e.stopPropagation();
}

['dragenter', 'dragover'].forEach(eventName => {
    dropZone.addEventListener(eventName, () => dropZone.classList.add('dragover'), false);
});

['dragleave', 'drop'].forEach(eventName => {
    dropZone.addEventListener(eventName, () => dropZone.classList.remove('dragover'), false);
});

dropZone.addEventListener('drop', handleDrop, false);
fileInput.addEventListener('change', (e) => window.handleFiles(e.target.files), false);
folderInput.addEventListener('change', (e) => window.handleFiles(e.target.files), false);

window.getFilesFromDataTransfer = async function(dt) {
    if (!dt.items) return Array.from(dt.files);
    
    const files = [];
    const entries = [];
    
    for (let i = 0; i < dt.items.length; i++) {
        const item = dt.items[i];
        if (item.kind === 'file') {
            const entry = item.webkitGetAsEntry();
            if (entry) entries.push(entry);
        }
    }
    
    async function readEntry(entry, path = '') {
        if (entry.isFile) {
            return new Promise(resolve => {
                entry.file(file => {
                    const fullPath = path ? `${path}/${file.name}` : file.name;
                    try {
                        Object.defineProperty(file, 'webkitRelativePath', {
                            value: fullPath,
                            writable: false,
                            configurable: true
                        });
                    } catch(e) {}
                    files.push(file);
                    resolve();
                });
            });
        } else if (entry.isDirectory) {
            const reader = entry.createReader();
            let allEntries = [];
            
            let readBatch = async () => {
                const batch = await new Promise(resolve => reader.readEntries(resolve));
                if (batch.length > 0) {
                    allEntries = allEntries.concat(batch);
                    await readBatch();
                }
            };
            
            await readBatch();
            
            const dirPath = path ? `${path}/${entry.name}` : entry.name;
            for (const child of allEntries) {
                await readEntry(child, dirPath);
            }
        }
    }
    
    for (const entry of entries) {
        await readEntry(entry, '');
    }
    
    return files.length > 0 ? files : Array.from(dt.files);
};

async function handleDrop(e) {
    const dt = e.dataTransfer;
    const files = await window.getFilesFromDataTransfer(dt);
    window.handleFiles(files);
}

window.handleFiles = async function(files) {
    if (files.length === 0) return;
    
    const formData = new FormData();
    for (let i = 0; i < files.length; i++) {
        const file = files[i];
        const relPath = file.webkitRelativePath || file.name;
        formData.append('files', file, relPath);
    }
    
    try {
        showToast('Uploading files...');
        const res = await fetch('/api/import', {
            method: 'POST',
            body: formData
        });
        
        if (res.ok) {
            showToast('Files uploaded. Please review metadata.');
            loadReviewFiles();
        } else {
            showToast('Upload failed');
        }
    } catch (e) {
        console.error(e);
        showToast('Upload failed');
    }
}

window.toggleSingleRelease = function(idx) {
    const albumInput = document.getElementById(`rev-album-${idx}`);
    const isSingleChecked = document.getElementById(`rev-single-${idx}`).checked;
    albumInput.disabled = isSingleChecked;
    albumInput.style.opacity = isSingleChecked ? '0.5' : '1.0';
};

window.toggleMetaSingleRelease = function() {
    const albumInput = document.getElementById('meta-album');
    const isSingleChecked = document.getElementById('meta-single').checked;
    albumInput.disabled = isSingleChecked;
    albumInput.style.opacity = isSingleChecked ? '0.5' : '1.0';
};

async function loadReviewFiles() {
    const reviewContainer = document.getElementById('review-container');
    
    try {
        const files = await API.get('/new_files');
        const list = document.getElementById('review-list');
        list.innerHTML = '';
        
        if (!files || files.length === 0) {
            reviewContainer.classList.add('hidden');
            return;
        }
        
        reviewContainer.classList.remove('hidden');
        
        files.forEach((f, idx) => {
            const m = f.meta;
            const isSingle = !m.album || m.album.trim() === '' || m.album.endsWith(' - Single');
            const el = document.createElement('div');
            el.className = 'review-item card';
            el.style.padding = '20px 24px';
            el.innerHTML = `
                <div style="display: flex; align-items: center; gap: 8px; margin-bottom: 16px;">
                    <span class="material-symbols-outlined text-variant" style="font-size: 24px;">audio_file</span>
                    <h3 class="title-medium" style="word-break: break-all; margin: 0; flex: 1;">${f.filename}</h3>
                </div>
                <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 16px; align-items: end;">
                    <label style="display: flex; flex-direction: column; gap: 6px;">
                        <span class="body-small text-variant">Title</span>
                        <input type="text" class="text-field" id="rev-title-${idx}" placeholder="Title" value="${m.title || ''}">
                    </label>
                    <label style="display: flex; flex-direction: column; gap: 6px;">
                        <span class="body-small text-variant">Artist</span>
                        <input type="text" class="text-field" id="rev-artist-${idx}" placeholder="Artist" value="${m.artist || ''}">
                    </label>
                    <div style="display: flex; flex-direction: column; gap: 6px;">
                        <span class="body-small text-variant">Album</span>
                        <div style="display: flex; align-items: center; gap: 8px;">
                            <input type="text" class="text-field" id="rev-album-${idx}" placeholder="Album" value="${m.album || ''}" ${isSingle ? 'disabled style="opacity: 0.5; flex: 1;"' : 'style="flex: 1;"'}>
                            <label class="m3-checkbox" style="white-space: nowrap;">
                                <input type="checkbox" id="rev-single-${idx}" ${isSingle ? 'checked' : ''} onchange="toggleSingleRelease(${idx})">
                                <span>Single release</span>
                            </label>
                        </div>
                    </div>
                    <div style="display: flex; gap: 8px; align-items: center;">
                        <button class="button-filled" style="height: 40px;" onclick="saveReviewFile('${f.filename.replace(/'/g, "\\'")}', ${idx})">
                            <span class="material-symbols-outlined" style="font-size: 18px;">save</span> Save
                        </button>
                        <button class="button-outlined" style="color: var(--md-sys-color-error); border-color: var(--md-sys-color-error); height: 40px;" onclick="deleteReviewFile('${f.filename.replace(/'/g, "\\'")}')" title="Delete file">
                            <span class="material-symbols-outlined" style="font-size: 18px;">delete</span> Delete
                        </button>
                    </div>
                </div>
            `;
            list.appendChild(el);
        });
    } catch(e) {
        console.error(e);
        showToast('Failed to load review files');
    }
}

window.saveReviewFile = async function(filename, idx) {
    const isSingle = document.getElementById(`rev-single-${idx}`).checked;
    const meta = {
        title: document.getElementById(`rev-title-${idx}`).value || null,
        artist: document.getElementById(`rev-artist-${idx}`).value || null,
        album: isSingle ? null : (document.getElementById(`rev-album-${idx}`).value || null),
        album_artist: null,
        track_number: null,
        disc_number: null,
        year: null,
        duration_secs: null
    };
    try {
        await API.put(`/new_files/${encodeURIComponent(filename)}`, meta);
        showToast('Saved metadata');
    } catch(e) {
        console.error(e);
        showToast('Failed to save metadata');
    }
};

window.deleteReviewFile = async function(filename) {
    if (!confirm(`Are you sure you want to delete ${filename}?`)) return;
    try {
        await API.delete(`/new_files/${encodeURIComponent(filename)}`);
        showToast('File deleted');
        loadReviewFiles();
    } catch(e) {
        console.error(e);
        showToast('Failed to delete file');
    }
};

document.getElementById('start-processing-btn').onclick = async () => {
    document.getElementById('review-container').classList.add('hidden');
    await fetch('/api/process', { method: 'POST' });
    startStatusPolling();
};

let pollInterval = null;
function startStatusPolling() {
    if (pollInterval) clearInterval(pollInterval);
    importStatus.classList.remove('hidden');
    
    pollInterval = setInterval(async () => {
        try {
            const status = await API.get('/process/status');
            const progress = status.total > 0 ? (status.processed + status.failed) / status.total * 100 : 0;
            
            document.getElementById('import-progress').style.width = `${progress}%`;
            const currentFile = status.current_file ? `\n Current: ${status.current_file}` : '';
            document.getElementById('import-details').textContent = 
                `Processed: ${status.processed} | Failed: ${status.failed} | Total: ${status.total} ${currentFile}`;
                
            if (!status.is_processing) {
                if (pollInterval) { clearInterval(pollInterval); pollInterval = null; }
                showToast('Import completed!');
                setTimeout(() => {
                    importStatus.classList.add('hidden');
                    loadReviewFiles();
                }, 3000);
            }
        } catch (e) {
            console.error(e);
        }
    }, 1000);
}

// Search
const searchInput = document.getElementById('search-input');
let searchTimeout = null;

searchInput.addEventListener('input', (e) => {
    clearTimeout(searchTimeout);
    searchTimeout = setTimeout(() => performSearch(e.target.value), 300);
});

async function performSearch(query) {
    const container = document.getElementById('search-results');
    if (!query.trim()) {
        container.innerHTML = '<div class="empty-state body-large text-variant">Type to start searching...</div>';
        return;
    }
    
    try {
        const results = await API.get(`/search?q=${encodeURIComponent(query)}`);
        container.innerHTML = '';
        
        if (results.length === 0) {
            container.innerHTML = '<div class="empty-state body-large text-variant">No results found</div>';
            return;
        }
        
        results.forEach(track => {
            const el = document.createElement('div');
            el.className = 'track-item';
            el.style.cursor = 'pointer';
            el.onclick = () => {
                window.location.hash = `album/${track.album_id}`;
            };
            
            el.innerHTML = `
                <span class="material-symbols-outlined">music_note</span>
                <div class="track-title" style="flex:1">
                    <div class="title-medium">${track.title}</div>
                    <div class="body-medium text-variant">${track.artist_name} - ${track.album_title}</div>
                </div>
                <div class="track-duration body-medium text-variant">${formatTime(track.duration_secs)}</div>
            `;
            container.appendChild(el);
        });
    } catch (e) {
        console.error(e);
    }
}

function sanitizeLyricText(text) {
    if (!text) return '';
    return text.replaceAll('"', '”');
}

// Lyrics Editor
const lyricsEditorView = document.getElementById('lyrics-editor');
const audioPlayer = document.getElementById('lyrics-audio');
const lyricsLinesContainer = document.getElementById('lyrics-lines-container');
let currentTrackId = null;
let currentTrackDetails = {
    title: '',
    artist: '',
    album: '',
    duration: null
};

async function openLyricsEditor(trackId) {
    currentTrackId = trackId;
    state.lyricsLines = [];
    currentTrackDetails = { title: '', artist: '', album: '', duration: null };
    
    try {
        const track = await API.get(`/tracks/${trackId}`);
        currentTrackDetails.title = track.title || '';
        currentTrackDetails.duration = track.duration_secs || null;
        document.getElementById('lyrics-track-title').textContent = track.title;
        
        let albumTitle = '';
        let artistName = '';
        
        if (track.album_id) {
            try {
                const albumData = await API.get(`/albums/${track.album_id}`);
                albumTitle = albumData.album.is_singles ? '' : (albumData.album.title || '');
                if (albumData.album.artist_id) {
                    const artistData = await API.get(`/artists/${albumData.album.artist_id}`);
                    artistName = artistData.name || '';
                }
                const coverUrl = albumData.album.cover_path ? `/api/cover/${albumData.album.cover_path}` : '';
                document.getElementById('lyrics-album-art').style.backgroundImage = `url('${coverUrl}')`;
            } catch (e) {
                console.error('Error fetching album/artist info:', e);
            }
        }
        
        currentTrackDetails.artist = artistName;
        currentTrackDetails.album = albumTitle;
        document.getElementById('lyrics-track-artist').textContent = artistName || albumTitle;

        // Set audio stream
        audioPlayer.src = `/api/tracks/${trackId}/stream`;
        
        // Fetch lyrics
        try {
            const lyricsData = await API.get(`/tracks/${trackId}/lyrics`);
            if (lyricsData.lines) {
                state.lyricsLines = lyricsData.lines.map(line => ({
                    ...line,
                    text: sanitizeLyricText(line.text)
                }));
            }
        } catch(e) {
            // No lyrics yet
            state.lyricsLines = [];
        }
        
        renderLyrics();
        lyricsEditorView.classList.remove('hidden');
        
    } catch (e) {
        console.error(e);
        showToast('Failed to open lyrics editor');
    }
}

document.getElementById('close-lyrics').onclick = () => {
    audioPlayer.pause();
    lyricsEditorView.classList.add('hidden');
};

const refetchDialog = document.getElementById('refetch-dialog');
const refetchForm = document.getElementById('refetch-form');

document.getElementById('refetch-lyrics').onclick = () => {
    if (!currentTrackId) return;
    
    document.getElementById('refetch-title').value = currentTrackDetails.title || '';
    document.getElementById('refetch-artist').value = currentTrackDetails.artist || '';
    document.getElementById('refetch-album').value = currentTrackDetails.album || '';
    document.getElementById('refetch-duration').value = currentTrackDetails.duration ? Math.round(currentTrackDetails.duration) : '';
    
    if (refetchDialog) refetchDialog.showModal();
};

document.getElementById('refetch-cancel').onclick = () => {
    if (refetchDialog) refetchDialog.close();
};

refetchForm.onsubmit = async (e) => {
    e.preventDefault();
    if (!currentTrackId) return;
    
    const submitBtn = document.getElementById('refetch-submit');
    const spinner = document.getElementById('refetch-dialog-spinner');
    
    const title = document.getElementById('refetch-title').value.trim();
    const artist = document.getElementById('refetch-artist').value.trim();
    const album = document.getElementById('refetch-album').value.trim();
    const durationVal = document.getElementById('refetch-duration').value.trim();
    const duration = durationVal ? parseFloat(durationVal) : null;
    
    submitBtn.disabled = true;
    if (spinner) spinner.classList.remove('hidden');
    
    try {
        const res = await fetch(`/api/tracks/${currentTrackId}/lyrics/refetch`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ title, artist, album, duration })
        });
        
        if (!res.ok) {
            throw new Error('Not found');
        }
        const lyricsData = await res.json();
        if (lyricsData.lines) {
            state.lyricsLines = lyricsData.lines.map(line => ({
                ...line,
                text: sanitizeLyricText(line.text)
            }));
            renderLyrics();
            showToast('Lyrics refetched successfully');
            if (refetchDialog) refetchDialog.close();
        }
    } catch (e) {
        console.error(e);
        showToast('Failed to refetch lyrics (Not found or error)');
    } finally {
        submitBtn.disabled = false;
        if (spinner) spinner.classList.add('hidden');
    }
};

function renderLyrics() {
    lyricsLinesContainer.innerHTML = '';
    
    state.lyricsLines.sort((a, b) => a.time - b.time);
    
    state.lyricsLines.forEach((line, index) => {
        const el = document.createElement('div');
        el.className = 'lyric-line';
        el.dataset.index = index;
        
        el.innerHTML = `
            <button class="icon-button sync-btn" title="Sync to current time">
                <span class="material-symbols-outlined">timer</span>
            </button>
            <button class="icon-button play-line-btn" title="Play from this line">
                <span class="material-symbols-outlined">play_arrow</span>
            </button>
            <input type="text" class="lyric-time-input" value="${formatTime(line.time)}" data-index="${index}">
            <input type="text" class="lyric-text-input" placeholder="Lyrics text..." data-index="${index}">
            <button class="icon-button delete-btn" title="Delete line" data-index="${index}">
                <span class="material-symbols-outlined">delete</span>
            </button>
        `;
        
        const textInput = el.querySelector('.lyric-text-input');
        textInput.value = sanitizeLyricText(line.text);

        // Sync button
        el.querySelector('.sync-btn').onclick = () => {
            state.lyricsLines[index].time = audioPlayer.currentTime;
            renderLyrics();
        };
        
        // Play from here button
        el.querySelector('.play-line-btn').onclick = () => {
            audioPlayer.currentTime = state.lyricsLines[index].time;
            if (audioPlayer.paused) audioPlayer.play();
        };
        
        // Time input
        el.querySelector('.lyric-time-input').onchange = (e) => {
            state.lyricsLines[index].time = parseTime(e.target.value);
            // sort triggers re-render, might lose focus, let's keep it simple
            state.lyricsLines.sort((a, b) => a.time - b.time);
            renderLyrics();
        };
        
        // Text input
        textInput.oninput = (e) => {
            const sanitized = sanitizeLyricText(e.target.value);
            if (sanitized !== e.target.value) {
                const start = e.target.selectionStart;
                const end = e.target.selectionEnd;
                e.target.value = sanitized;
                if (start !== null && end !== null) {
                    e.target.setSelectionRange(start, end);
                }
            }
            state.lyricsLines[index].text = sanitized;
        };
        
        // Delete button
        el.querySelector('.delete-btn').onclick = () => {
            state.lyricsLines.splice(index, 1);
            renderLyrics();
        };
        
        lyricsLinesContainer.appendChild(el);
    });
}

document.getElementById('add-lyrics-line').onclick = () => {
    state.lyricsLines.push({ time: audioPlayer.currentTime, text: '' });
    renderLyrics();
    // Focus last input
    const inputs = lyricsLinesContainer.querySelectorAll('.lyric-text-input');
    if (inputs.length > 0) {
        inputs[inputs.length - 1].focus();
    }
};

document.getElementById('save-lyrics').onclick = async () => {
    try {
        state.lyricsLines.sort((a, b) => a.time - b.time);
        state.lyricsLines = state.lyricsLines.map(line => ({
            ...line,
            text: sanitizeLyricText(line.text)
        }));
        await API.put(`/tracks/${currentTrackId}/lyrics`, { lines: state.lyricsLines });
        showToast('Lyrics saved');
    } catch (e) {
        console.error(e);
        showToast('Failed to save lyrics');
    }
};

// Keyboard shortcuts for lyrics editor
window.addEventListener('keydown', (e) => {
    if (lyricsEditorView.classList.contains('hidden')) return;
    
    // Space to play/pause (only if not focusing inputs)
    if (e.code === 'Space' && document.activeElement.tagName !== 'INPUT') {
        e.preventDefault();
        if (audioPlayer.paused) audioPlayer.play();
        else audioPlayer.pause();
    }
    
    // Enter to add line
    if (e.code === 'Enter') {
        // Prevent default if in text input to allow natural flow
        e.preventDefault();
        state.lyricsLines.push({ time: audioPlayer.currentTime, text: '' });
        renderLyrics();
        const inputs = lyricsLinesContainer.querySelectorAll('.lyric-text-input');
        if (inputs.length > 0) {
            inputs[inputs.length - 1].focus();
        }
    }
    
    // Ctrl+S to save
    if (e.ctrlKey && e.code === 'KeyS') {
        e.preventDefault();
        document.getElementById('save-lyrics').click();
    }
});

// Audio timeupdate to highlight lyrics
audioPlayer.addEventListener('timeupdate', () => {
    const time = audioPlayer.currentTime;
    const lines = document.querySelectorAll('.lyric-line');
    
    let activeIndex = -1;
    for (let i = 0; i < state.lyricsLines.length; i++) {
        if (time >= state.lyricsLines[i].time) {
            activeIndex = i;
        } else {
            break;
        }
    }
    
    lines.forEach((line, idx) => {
        if (idx === activeIndex) {
            line.classList.add('active');
            // Auto scroll (basic)
            line.scrollIntoView({ behavior: 'smooth', block: 'center' });
        } else {
            line.classList.remove('active');
        }
    });
});
