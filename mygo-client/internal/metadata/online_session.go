package metadata

import (
	"sync"

	"muses/mygo-client/internal/contract"
)

// 会话不落盘。登记、跨源替换与清空共用一把锁，避免曲目和解析引用出现两个版本。
type onlineSession struct {
	mu     sync.Mutex
	tracks map[string]contract.Song
	refs   map[string]contract.OnlineTrackRef
}

var playingOnline onlineSession

func refKey(ref contract.OnlineTrackRef) string {
	quality := ""
	if ref.Quality != nil {
		quality = *ref.Quality
	}
	return TrackURI(ref.Platform, ref.MusicInfoJson, ref.SourceId, quality)
}

func (s *onlineSession) saved(ids []string) []contract.SavedOnlineSong {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.savedLocked(ids)
}

func (s *onlineSession) savedLocked(ids []string) []contract.SavedOnlineSong {
	songs := []contract.SavedOnlineSong{}
	for _, id := range ids {
		song, ok := s.tracks[id]
		if !ok || parseURI(song.Path) == nil {
			continue
		}
		duration := song.DurationMs
		if duration <= 0 {
			duration = song.DurationSec * 1000
		}
		songs = append(songs, contract.SavedOnlineSong{Id: song.Id, SourceId: song.SourceId, Path: song.Path, Title: song.Title, Artist: song.Artist, Album: song.Album, CoverUri: song.CoverUri, DurationMs: duration})
	}
	return songs
}

func (s *onlineSession) call(m object) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tracks == nil {
		s.tracks = make(map[string]contract.Song)
		s.refs = make(map[string]contract.OnlineTrackRef)
	}
	switch m["cmd"] {
	case "clear":
		clear(s.tracks)
		clear(s.refs)
	case "size":
		return len(s.tracks)
	case "exchange":
		for _, raw := range list(m, "restore") {
			if song, ok := restoreOnlineTrack(raw); ok {
				s.remember(song)
			}
		}
		return object{"songs": s.savedLocked(decodedStrings(m["songIds"]))}
	case "decode":
		songs := []contract.Song{}
		for _, row := range list(m, "saved") {
			if song, ok := restoreOnlineTrack(row); ok {
				songs = append(songs, song)
			}
		}
		return songs
	case "remember":
		for _, song := range as[[]contract.Song](m["songs"]) {
			s.remember(song)
		}
	case "find":
		out := map[string]contract.Song{}
		for _, id := range decodedStrings(m["ids"]) {
			if song, ok := s.tracks[id]; ok {
				out[id] = song
			}
		}
		return out
	case "resolve":
		original := as[contract.OnlineTrackRef](m["original"])
		if ref, ok := s.refs[refKey(original)]; ok {
			return ref
		}
		return original
	case "replace":
		from, to := as[contract.OnlineTrackRef](m["original"]), as[contract.OnlineTrackRef](m["resolved"])
		key, path := refKey(from), refKey(to)
		for k, ref := range s.refs {
			if refKey(ref) == key {
				s.refs[k] = to
			}
		}
		s.refs[key] = to
		if from.Platform != to.Platform || from.MusicInfoJson != to.MusicInfoJson {
			for id, song := range s.tracks {
				if ref := parseURI(song.Path); ref != nil && refKey(as[contract.OnlineTrackRef](ref)) == key {
					song.Path = path
					song.Lyrics = nil
					s.tracks[id] = song
				}
			}
		}
	default:
		return false
	}
	return true
}

func (s *onlineSession) remember(song contract.Song) {
	if song.SourceType != contract.SourceTypeOnline {
		return
	}
	s.tracks[song.Id] = song
	if ref := parseURI(song.Path); ref != nil {
		delete(s.refs, refKey(as[contract.OnlineTrackRef](ref)))
	}
}

// 恢复时只接受持久化字段，旧歌词和临时播放地址不能跟随快照复活。
func restoreOnlineTrack(raw any) (contract.Song, bool) {
	ref := as[contract.SavedOnlineSong](raw)
	if ref.Id == "" || parseURI(ref.Path) == nil {
		return contract.Song{}, false
	}
	return contract.Song{Id: ref.Id, SourceId: ref.SourceId, SourceType: contract.SourceTypeOnline, Title: ref.Title, Path: ref.Path, Artist: ref.Artist, Album: ref.Album, CoverUri: ref.CoverUri, DurationMs: ref.DurationMs, DurationSec: ref.DurationMs / 1000}, true
}
