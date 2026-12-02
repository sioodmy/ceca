package search

import (
	"testing"

	"github.com/ceca/daemon/internal/db"
)

func TestDiacriticInsensitivePolishAndCyrillicSearch(t *testing.T) {
	y := 2026
	albums := []db.AlbumWithTracks{
		{
			Album: db.Album{ID: 1, ArtistName: "Fagata", Title: "DEKADENTKA", Year: &y},
			Tracks: []db.Track{
				{ID: 10, AlbumID: 1, ArtistName: "Fagata", AlbumTitle: "DEKADENTKA", Title: "Życie jest za krótkie"},
				{ID: 11, AlbumID: 1, ArtistName: "Fagata", AlbumTitle: "DEKADENTKA", Title: "Gocław"},
			},
		},
		{
			Album: db.Album{ID: 2, ArtistName: "Głos ludu", Title: "Radio Ludowe"},
			Tracks: []db.Track{
				{ID: 20, AlbumID: 2, ArtistName: "Głos ludu", AlbumTitle: "Radio Ludowe", Title: "Pieśń"},
			},
		},
	}

	res := Match("zycie krotkie", albums)
	if len(res.Tracks) != 1 || res.Tracks[0].ID != 10 {
		t.Fatalf("expected track 10 for Polish diacritic query, got %+v", res.Tracks)
	}

	res2 := Match("goclaw", albums)
	if len(res2.Tracks) != 1 || res2.Tracks[0].ID != 11 {
		t.Fatalf("expected track 11 for ł->l query, got %+v", res2.Tracks)
	}

	res3 := Match("glos ludu", albums)
	if len(res3.Albums) != 1 || res3.Albums[0].Album.ID != 2 {
		t.Fatalf("expected album 2 for glos ludu, got %+v", res3.Albums)
	}
}
