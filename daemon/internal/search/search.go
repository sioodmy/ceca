package search

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/ceca/daemon/internal/db"
	"golang.org/x/text/unicode/norm"
)

type Results struct {
	Query  string               `json:"query"`
	Albums []db.AlbumWithTracks `json:"albums"`
	Tracks []db.Track           `json:"tracks"`
}

// Normalize folds text for diacritic-insensitive Polish, Latin, and Cyrillic search
// matching Android's SearchMatcher.kt.
func Normalize(text string) string {
	lower := strings.ToLower(text)
	lower = strings.ReplaceAll(lower, "ł", "l")
	lower = strings.ReplaceAll(lower, "ё", "е")
	decomposed := norm.NFD.String(lower)

	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func Match(query string, albums []db.AlbumWithTracks) Results {
	clean := strings.TrimSpace(query)
	if clean == "" {
		return Results{Query: "", Albums: []db.AlbumWithTracks{}, Tracks: []db.Track{}}
	}
	tokens := strings.Fields(Normalize(clean))
	if len(tokens) == 0 {
		return Results{Query: clean, Albums: []db.AlbumWithTracks{}, Tracks: []db.Track{}}
	}

	type scoredAlbum struct {
		score int
		entry db.AlbumWithTracks
	}
	matchedAlbums := make([]scoredAlbum, 0)
	for _, entry := range albums {
		titleNorm := Normalize(entry.Album.Title)
		artistNorm := Normalize(entry.Album.ArtistName)
		yearStr := ""
		if entry.Album.Year != nil && *entry.Album.Year > 0 {
			yearStr = strconv.Itoa(*entry.Album.Year)
		}
		haystack := titleNorm + " " + artistNorm + " " + yearStr
		if allTokensMatch(haystack, tokens) {
			score := 0
			switch {
			case strings.HasPrefix(titleNorm, tokens[0]):
				score = 3
			case strings.HasPrefix(artistNorm, tokens[0]):
				score = 2
			case strings.Contains(titleNorm, tokens[0]):
				score = 1
			}
			matchedAlbums = append(matchedAlbums, scoredAlbum{score: score, entry: entry})
		}
	}
	sort.SliceStable(matchedAlbums, func(i, j int) bool {
		if matchedAlbums[i].score != matchedAlbums[j].score {
			return matchedAlbums[i].score > matchedAlbums[j].score
		}
		return strings.ToLower(matchedAlbums[i].entry.Album.Title) < strings.ToLower(matchedAlbums[j].entry.Album.Title)
	})

	type scoredTrack struct {
		score int
		track db.Track
	}
	matchedTracks := make([]scoredTrack, 0)
	for _, entry := range albums {
		for _, track := range entry.Tracks {
			titleNorm := Normalize(track.Title)
			artistNorm := Normalize(track.ArtistName)
			albumNorm := Normalize(track.AlbumTitle)
			haystack := titleNorm + " " + artistNorm + " " + albumNorm
			if allTokensMatch(haystack, tokens) {
				score := 1
				switch {
				case strings.HasPrefix(titleNorm, tokens[0]):
					score = 4
				case strings.Contains(titleNorm, tokens[0]):
					score = 3
				case strings.HasPrefix(artistNorm, tokens[0]):
					score = 2
				}
				matchedTracks = append(matchedTracks, scoredTrack{score: score, track: track})
			}
		}
	}
	sort.SliceStable(matchedTracks, func(i, j int) bool {
		if matchedTracks[i].score != matchedTracks[j].score {
			return matchedTracks[i].score > matchedTracks[j].score
		}
		return strings.ToLower(matchedTracks[i].track.Title) < strings.ToLower(matchedTracks[j].track.Title)
	})
	if len(matchedTracks) > 60 {
		matchedTracks = matchedTracks[:60]
	}

	outAlbums := make([]db.AlbumWithTracks, len(matchedAlbums))
	for i, sa := range matchedAlbums {
		outAlbums[i] = sa.entry
	}
	outTracks := make([]db.Track, len(matchedTracks))
	for i, st := range matchedTracks {
		outTracks[i] = st.track
	}

	return Results{
		Query:  clean,
		Albums: outAlbums,
		Tracks: outTracks,
	}
}

func allTokensMatch(haystack string, tokens []string) bool {
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}
