package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestSelectionPrecedence(t *testing.T) {
	fixed := newFavoriteIndex()
	target := song{ID: "target", Title: "回声", Artist: "甲（Artist）／乙"}
	saved := indexSelections([]savedFavorite{
		{ID: "old", Title: "回声", Artist: "乙 feat. Artist", Liked: true},
		{ID: "live", Title: "回声 (Live)", Artist: "乙 / 甲", Liked: true},
		{ID: "target", Title: "旧标题", Liked: false},
	})
	state, positions := saved.decision(fixed, target)
	if state.Liked || state.Fixed || !slices.Equal(positions, []int{0, 2}) {
		t.Fatal(state, positions)
	}
	fixed.add(song{ID: "local", Title: "回声", Artist: "乙、甲"})
	state, positions = saved.decision(fixed, target)
	if !state.Liked || !state.Fixed || positions != nil {
		t.Fatal(state, positions)
	}
	_, empty := saved.decision(fixed, song{ID: "new", Title: "未收藏"})
	if empty == nil || len(empty) != 0 {
		t.Fatal("新增收藏必须发送空数组")
	}
}

func TestFavoriteSelectionConflict(t *testing.T) {
	db, _ := testRoomLibrary(t)
	if _, err := db.Exec("UPDATE songs SET artist='甲' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	delegate := local.Transport
	reads, writes := 0, 0
	local.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var response any
		switch r.URL.Path {
		case "/explore/favorite-candidates":
			response = favoriteSnapshot{Targets: []song{{ID: "fixed", Title: "ALPHA", Artist: "甲"}, {ID: "x2", Title: "回声", Artist: "Artist"}, {ID: "missing", Title: "失效", Artist: "甲"}}, Saved: []savedFavorite{{ID: "x", Title: "回声", Artist: "甲（Artist）", Liked: true}}}
		case favoriteSelectionPath:
			var req struct {
				SongID, Revision string
				Liked            *bool
				Replace          []int
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				return nil, err
			}
			if req.Liked == nil {
				reads++
				saved := []savedFavorite{{ID: "x", Title: "回声", Artist: "甲（Artist）", Liked: true}}
				if reads > 1 {
					saved = append([]savedFavorite{{ID: "other", Title: "新增", Liked: true}}, saved...)
				}
				response = favoriteSnapshot{Revision: fmt.Sprint(reads), Targets: []song{{ID: req.SongID, Title: "回声", Artist: "Artist"}}, Saved: saved}
			} else {
				writes++
				if *req.Liked || req.Revision != fmt.Sprint(reads) || !slices.Equal(req.Replace, []int{reads - 1}) {
					t.Fatalf("过期的收藏位置 %v", req)
				}
				response = map[string]bool{"committed": writes == 2}
			}
		default:
			return delegate.RoundTrip(r)
		}
		raw, err := json.Marshal(response)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, err
	})
	ids, err := pageFavorites(t.Context(), []string{"page"})
	if err != nil || len(ids) != 2 || !ids["fixed"] || !ids["x2"] {
		t.Fatal(ids, err)
	}
	liked := false
	state, err := requestFavorite(t.Context(), "x2", &liked)
	if err != nil || state.Liked || reads != 2 || writes != 2 {
		t.Fatal(state, err, reads, writes)
	}
	state, err = requestFavorite(t.Context(), "a", &liked)
	if err != nil || !state.Fixed || !state.Liked || writes != 2 {
		t.Fatal(state, err, writes)
	}
}
