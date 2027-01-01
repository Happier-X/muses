package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"muses/mygo-client/internal/contract"
)

func TestHostLibraryMigrations(t *testing.T) {
	for v := 2; v <= 8; v++ {
		t.Run(fmt.Sprint(v), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "muses.db")
			buildRoomSchema(t, path, v)
			db, err := sql.Open(libraryDriver, path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,durationMs,durationSec,tagsVersion)
 VALUES('s','l','LOCAL','/a.flac','保留的歌曲',1000,1,1)`); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(`INSERT INTO sources(id,name,type,createdAt,updatedAt) VALUES('l','目录','LOCAL',1,2)`); err != nil {
				t.Fatal(err)
			}
			value, err := (repositoryRequest{Cmd: "playable", ID: "s"}).execute(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			song := value.(contract.Song)
			if song.Title != "保留的歌曲" || song.AudioQuality != nil || song.MetaSources != nil || song.LyricsFormat != nil || song.LyricsSource != nil {
				t.Fatal(song)
			}
			version, hash, tables, cols := roomState(t, path)
			if version != 9 || hash != compiledRoomSchema.Database.IdentityHash || tables["playlists"] || tables["playlist_songs"] || cols["replayGainTrackDb"] {
				t.Fatal(version, hash, tables, cols)
			}
			for _, col := range []string{"missing", "audioQuality", "lyricsFormat", "lyricsSource", "metaTitle", "metaArtist", "metaAlbum", "metaCover"} {
				if !cols[col] {
					t.Error(col)
				}
			}
			src, err := (repositoryRequest{Cmd: "sources"}).execute(t.Context(), path)
			if err != nil || len(src.([]contract.Source)) != 1 || src.([]contract.Source)[0].Username != nil {
				t.Fatal(src, err)
			}
		})
	}
}

func TestHostRepository(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muses.db")
	ctx := t.Context()
	run := func(q repositoryRequest) any {
		t.Helper()
		v, err := q.execute(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if len(run(repositoryRequest{Cmd: "ordered"}).([]string)) != 0 {
		t.Fatal("新库不为空")
	}
	str := func(s string) *string { return &s }
	local := contract.Source{Id: "l", Name: "本地", Type: "LOCAL", Path: str("/music"), CreatedAt: 20}
	dav := contract.Source{Id: "d", Name: "远程", Type: "WEBDAV", Username: str("甲"), Url: str("https://example.org"), CreatedAt: 10}
	for _, s := range []contract.Source{local, dav} {
		run(repositoryRequest{Cmd: "saveSource", Source: &s})
	}
	dav.Name = "已修改"
	run(repositoryRequest{Cmd: "saveSource", Source: &dav})
	if got := run(repositoryRequest{Cmd: "sources"}); !reflect.DeepEqual(got, []contract.Source{dav, local}) {
		t.Fatal(got)
	}
	run(repositoryRequest{Cmd: "deleteSource", ID: "d"})
	if len(run(repositoryRequest{Cmd: "source", ID: "d"}).([]contract.Source)) != 0 {
		t.Fatal("已删除音源仍存在")
	}
	format := contract.LyricsFormat("LRC")
	origin := contract.LyricsSource("ONLINE")
	manual := contract.MetaFieldSource("MANUAL")
	song := contract.Song{Id: "a", SourceId: "l", SourceType: "LOCAL", Path: "/music/a", Title: "beta", Artist: str(""), Album: str("合辑"), LyricsFormat: &format, LyricsSource: &origin, MetaSources: &contract.MetaSources{Title: &manual}, AudioQuality: str("SQ")}
	raw, _ := json.Marshal(repositoryRequest{Cmd: "saveSong", Song: &song})
	if string(repositoryReply(ctx, path, raw)) != `{"value":true}` {
		t.Fatal("写入失败")
	}
	song.Title = "z"
	run(repositoryRequest{Cmd: "saveSong", Song: &song})
	if got := run(repositoryRequest{Cmd: "song", ID: "a"}); !reflect.DeepEqual(got, song) {
		t.Fatalf("曲目重开后字段变化 %+v", got)
	}
	if err := withLibraryFile(ctx, path, true, func(tx *sql.Tx) error {
		for _, stmt := range []string{
			"INSERT INTO albums(id,title,songCount) VALUES('al','合辑',1)",
			"INSERT INTO song_album_cross_ref(songId,albumId) VALUES('a','al')",
			"UPDATE songs SET missing=1 WHERE id='a'",
		} {
			if _, err := tx.Exec(stmt); err != nil {
				return err
			}
		}
		for i := range 905 {
			if err := upsertSong(ctx, tx, songRow{ID: fmt.Sprint(i), SourceType: "LOCAL", SourceID: "other", Title: "A", TagsVersion: 1}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if run(repositoryRequest{Cmd: "playable", ID: "a"}) != nil || run(repositoryRequest{Cmd: "song", ID: "a"}) == nil {
		t.Fatal("丢失歌曲处理错误")
	}
	ids := []string{"a", "404x", "904"}
	for i := 904; i >= 0; i-- {
		ids = append(ids, fmt.Sprint(i))
	}
	labels := run(repositoryRequest{Cmd: "scrapeSongs", IDs: ids}).([]contract.Song)
	if len(labels) != 906 || labels[0].Id != "a" || labels[0].Title != "z" || labels[0].Artist == nil || labels[0].Album != nil || labels[1].Id != "904" || labels[905].Id != "0" {
		t.Fatal("刮削队列的顺序、去重或字段不正确")
	}
	rows := run(repositoryRequest{Cmd: "queue", IDs: ids}).([]contract.Song)
	if len(rows) != 905 || rows[0].Id != "904" || rows[904].Id != "0" {
		t.Fatal(len(rows))
	}
	run(repositoryRequest{Cmd: "saveSong", Song: &song})
	if got := run(repositoryRequest{Cmd: "ordered"}).([]string); len(got) != 906 || got[905] != "a" {
		t.Fatal("重新扫描排序错误")
	}
	if !slices.Equal(run(repositoryRequest{Cmd: "untagged"}).([]string), []string{"a"}) {
		t.Fatal("待匹配列表错误")
	}
	if !slices.Equal(run(repositoryRequest{Cmd: "removeSongs", ID: "l"}).([]string), []string{"a"}) || len(run(repositoryRequest{Cmd: "visible"}).([]string)) != 905 {
		t.Fatal("误删其他音源歌曲")
	}
	if err := withLibraryFile(ctx, path, false, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM song_album_cross_ref").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Error("关联记录未清除")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHostDuplicatePrompt(t *testing.T) {
	ctx := t.Context()
	db, path := testRoomLibrary(t)
	lyrics := strings.Repeat("原歌词", 4096)
	for i := range 9 {
		kind := "LOCAL"
		if i == 1 {
			kind = "WEBDAV"
		} else if i == 7 {
			kind = "ONLINE"
		}
		if _, err := db.Exec(`INSERT INTO songs(id,sourceId,sourceType,path,title,artist,lyrics,durationMs,durationSec,tagsVersion,missing)
            VALUES(?, 'source', ?, ?, '同名', '歌手', ?, 1000, 1, 1, ?)`, fmt.Sprintf("match:%d", i), kind, fmt.Sprintf("/%d.flac", i), lyrics, i == 8); err != nil {
			t.Fatal(err)
		}
	}
	req := repositoryRequest{Cmd: "duplicatePrompt", ID: "online:1", Title: "同名", Artist: "歌手", Quality: "flac"}
	read := func() *contract.DownloadLibraryDuplicate {
		t.Helper()
		data, _ := json.Marshal(req)
		reply := repositoryReply(ctx, path, data)
		var out struct {
			Value *contract.DownloadLibraryDuplicate
		}
		decoder := json.NewDecoder(bytes.NewReader(reply))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&out) != nil || out.Value == nil {
			t.Fatalf("查重响应错误或包含多余字段，长度 %d", len(reply))
		}
		return out.Value
	}
	prompt := read()
	req.Cmd = "matches"
	all, err := req.execute(ctx, path)
	if err != nil || len(all.([]string)) != 7 || prompt.Count != 7 || !slices.Equal(prompt.SongIds, all.([]string)[:5]) {
		t.Fatal(prompt, all, err)
	}
	req.Cmd = "duplicatePrompt"
	retry := read()
	if prompt.Title != req.Title || prompt.Quality != req.Quality || prompt.Id == "" || prompt.Id == retry.Id {
		t.Fatal("提示内容或重试标识错误", prompt)
	}
	answer := make(chan bool, 1)
	queue := desktopQueue{duplicate: downloadDuplicate{ID: retry.Id}, answer: answer}
	respond := func(id string) error {
		return queue.change(ctx, downloadsPath, map[string]string{"action": "confirm", "id": id}, nil)
	}
	if respond(prompt.Id) != staleDownloadQueue || len(answer) != 0 {
		t.Fatal("旧答复不能确认新一轮下载")
	}
	if respond(retry.Id) != nil || len(answer) != 1 || !<-answer || respond(retry.Id) != staleDownloadQueue {
		t.Fatal("重试只能确认一次")
	}
	req.Artist = "其他歌手"
	if got, err := req.execute(ctx, path); err != nil || got != nil {
		t.Fatal("只有同名不应提示重复", got, err)
	}
	req.ID = "match:1"
	if got := read(); got.Count != 1 || !slices.Equal(got.SongIds, []string{"match:1"}) {
		t.Fatal("编号匹配的远程曲目应保留", got)
	}
}

func TestHostRepositoryMatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "muses.db")
	artist := "甲"
	for _, kind := range []contract.SourceType{"LOCAL", "ONLINE", "WEBDAV"} {
		s := contract.Song{Id: string(kind), SourceType: kind, SourceId: "l", Title: "Sample", Artist: &artist, Path: string(kind)}
		if _, err := (repositoryRequest{Cmd: "saveSong", Song: &s}).execute(t.Context(), path); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]int{"甲": 2, "乙": 0} {
		v, err := (repositoryRequest{Cmd: "matches", Title: "sample", Artist: name}).execute(t.Context(), path)
		if err != nil || len(v.([]string)) != want || slices.Contains(v.([]string), "ONLINE") {
			t.Fatal(v, err)
		}
	}
}
