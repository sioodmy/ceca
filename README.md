# **Ceca** 🔮
### Own your music, boycott spotify

<p align="center">
<img width="600" alt="image" src="https://github.com/user-attachments/assets/2e231131-7592-4363-bdbf-81863292a16f" />
<img width="600" alt="image" src="https://github.com/user-attachments/assets/83de52e1-4f74-4c56-b0b9-931950b490e6" />
</p>

# Description and features

**Ceca** is a tool to organize your local music library. Here's what it does:

- Easily transcode all your media to opus at user defined bitrate (doesn't matter if its a flac, mp3, dir, zip, youtube link or torrent - Ceca handles this for you)
- Automatically fetch synced lyrics from lrcdb
- Make your own synced lyrics using Ceca's user friendly editor and contribute to lrcdb database
- Creates `ceca.db` sqlite db which caches entire music library data for faster reads
- Organizes your music library structure in a following format:

```
~/Music
  ├── new/                       # Temporary holding area for newly downloaded/uploaded files awaiting metadata review
  ├── [Artist Name]/
  │   ├── [Artist Name] Singles/ # Virtual album for all single tracks
  │   │   ├── [Track Title].opus
  │   │   ├── [Track Title].yaml # Lyrics file (lrcdb format)
  │   │   └── cover.jpg          # Album cover
  │   ├── [Album Title]/
  │   │   ├── 01 - [Track Title].opus
  │   │   ├── 02 - [Track Title].opus
  │   │   ├── [Track Title].yaml # Lyrics
  │   │   └── cover.jpg          # Album cover 
```
