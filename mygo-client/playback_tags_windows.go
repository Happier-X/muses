package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type playbackTags struct {
	Title, Artist, Album, Lyrics, Quality string
	DurationMS                            int64
	Cover                                 []byte
}

// loadPlaybackTags 读取本地及 WebDAV 文件标签，并在曲目未发生变化时回写。
func loadPlaybackTags(ctx context.Context, id string, stream *davStream) (*song, error) {
	var row songRow
	var found bool
	if err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		row, found, err = loadSongRow(ctx, tx, id)
		return err
	}); err != nil {
		return nil, err
	}
	if !found || row.Missing {
		return nil, nil
	}
	if row.SourceType == "LOCAL" {
		return refreshPlaybackTags(ctx, id, row, row.Path, false), nil
	}
	if row.SourceType == "WEBDAV" && stream != nil && stream.cache.file == cacheForDAV(row.Path).file {
		path, remove := stream.tagFile(ctx)
		defer remove()
		if path != "" {
			return refreshPlaybackTags(ctx, id, row, path, stream.cached == ""), nil
		}
	}
	return nil, nil
}
func refreshPlaybackTags(ctx context.Context, id string, initial songRow, path string, partial bool) *song {
	tags, ok := probePlaybackTags(ctx, path)
	if partial {
		tags.DurationMS = 0
		// 文件开头不包含全部标签，保留尚未读到的字段。
		if strings.TrimSpace(tags.Title) == "" {
			tags.Title = initial.Title
		}
		if strings.TrimSpace(tags.Artist) == "" {
			tags.Artist = nullText(initial.Artist)
		}
		if strings.TrimSpace(tags.Album) == "" {
			tags.Album = nullText(initial.AlbumTitle)
		}
	}
	if !ok {
		return nil
	}
	coverURI := ""
	if len(tags.Cover) > 0 && !initial.MetaCover.Valid {
		if stored, ok := storePlaybackCover(tags.Cover); ok {
			coverURI = stored
		}
	}
	refreshed := applyPlaybackTags(initial, tags, coverURI)
	if partial && refreshed != nil && strings.TrimSpace(tags.Lyrics) == "" {
		refreshed.Lyrics, refreshed.LyricsSource, refreshed.LyricsFormat = initial.Lyrics, initial.LyricsSource, initial.LyricsFormat
	}
	if refreshed == nil || *refreshed == initial {
		return nil
	}
	var result *song
	err := withLibrary(ctx, true, func(tx *sql.Tx) error {
		current, found, err := loadSongRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if !found || current != initial {
			return nil
		}
		if err := upsertSong(ctx, tx, *refreshed); err != nil {
			return err
		}
		if err := rebuildDerivedIndexes(ctx, tx); err != nil {
			return err
		}
		track := songFromRow(*refreshed)
		result = &track
		return nil
	})
	if err != nil {
		return nil
	}
	return result
}

func probePlaybackTags(ctx context.Context, path string) (playbackTags, bool) {
	probe, err := decoderTool("ffprobe.exe")
	if err != nil {
		return playbackTags{}, false
	}
	decoder, _ := decoderTool("ffmpeg.exe")
	const fields = "format=duration:format_tags:stream=codec_name,codec_type,bit_rate,sample_rate,bits_per_sample,bits_per_raw_sample,duration:stream_tags:stream_disposition=attached_pic"
	data, err := scanOutput(ctx, probe, 2<<20, "-v", "error", "-protocol_whitelist", "file", "-show_entries", fields, "-of", "json", "-i", path)
	if err != nil {
		return playbackTags{}, false
	}
	var metadata struct {
		Format struct {
			Duration string
			Tags     map[string]string
		}
		Streams []probeStream
	}
	if json.Unmarshal(data, &metadata) != nil {
		return playbackTags{}, false
	}
	var audio *probeStream
	cover := -1
	for i, stream := range metadata.Streams {
		if audio == nil && stream.CodecType == "audio" {
			audio = &metadata.Streams[i]
		}
		if cover < 0 && stream.CodecType == "video" && stream.Disposition.Attached == 1 {
			cover = i
		}
	}
	if audio == nil {
		return playbackTags{}, false
	}
	var tags playbackTags
	tags.Quality = audio.quality()
	for _, duration := range []string{metadata.Format.Duration, audio.Duration} {
		if seconds, err := strconv.ParseFloat(duration, 64); err == nil && seconds > 0 && seconds < 9e15 {
			tags.DurationMS = int64(seconds*1000 + 0.5)
			break
		}
	}
	for _, group := range []map[string]string{audio.Tags, metadata.Format.Tags} {
		for key, value := range group {
			if strings.TrimSpace(value) == "" {
				continue
			}
			switch lower := strings.ToLower(key); lower {
			case "title":
				if tags.Title == "" {
					tags.Title = value
				}
			case "artist":
				if tags.Artist == "" {
					tags.Artist = value
				}
			case "album":
				if tags.Album == "" {
					tags.Album = value
				}
			case "lyrics", "unsyncedlyrics", "unsynced lyrics":
				if tags.Lyrics == "" {
					tags.Lyrics = value
				}
			default:
				if strings.HasPrefix(lower, "lyrics-") && tags.Lyrics == "" {
					tags.Lyrics = value
				}
			}
		}
	}
	if cover >= 0 && decoder != "" {
		if image, err := scanOutput(ctx, decoder, 8<<20, "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-i", path,
			"-map", fmt.Sprintf("0:%d", cover), "-frames:v", "1", "-c:v", "copy", "-f", "image2pipe", "pipe:1"); err == nil {
			tags.Cover = image
		}
	}
	return tags, true
}

func storePlaybackCover(data []byte) (string, bool) {
	if len(data) == 0 {
		return "", false
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	dir := filepath.Join(localCacheDirectory(), "covers")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false
	}
	target := filepath.Join(dir, digest+".jpg")
	if _, err := os.Stat(target); err != nil {
		tmp, err := os.CreateTemp(dir, "playback-cover-*.partial")
		if err != nil {
			return "", false
		}
		_, writeErr := tmp.Write(data)
		closeErr := tmp.Close()
		if writeErr != nil || closeErr != nil {
			os.Remove(tmp.Name())
			return "", false
		}
		if err := os.Rename(tmp.Name(), target); err != nil {
			os.Remove(tmp.Name())
			return "", false
		}
	}
	return "file:///" + filepath.ToSlash(target), true
}

func playbackFilenameTitle(path, fallback string) string {
	if strings.HasPrefix(path, "content://") {
		return fallback
	}
	clean := strings.SplitN(path, "?", 2)[0]
	if i := strings.LastIndexAny(clean, "/\\"); i >= 0 {
		clean = clean[i+1:]
	}
	if i := strings.LastIndexByte(clean, '.'); i >= 0 {
		clean = clean[:i]
	}
	if strings.TrimSpace(clean) == "" {
		return fallback
	}
	if decoded, err := url.PathUnescape(strings.ReplaceAll(clean, "+", "%2B")); err == nil {
		return decoded
	}
	return clean
}

// applyPlaybackTags 对齐 PlaybackLazyScan.merge / coverBackfill 与 MusicEngine.refreshPlaybackTags 的字段保护。
func applyPlaybackTags(old songRow, tags playbackTags, coverURI string) *songRow {
	title := tags.Title
	if strings.TrimSpace(title) == "" {
		title = playbackFilenameTitle(old.Path, old.Title)
	}
	artist := optionalText(tags.Artist)
	album := optionalText(tags.Album)
	lyrics := optionalText(tags.Lyrics)
	lyricsFormat := old.LyricsFormat
	if !(old.Lyrics.Valid && old.Lyrics.String == tags.Lyrics) {
		lyricsFormat = sql.NullString{}
	}
	lyricsSource := sql.NullString{}
	if lyrics.Valid {
		lyricsSource = sql.NullString{String: "embedded", Valid: true}
	}
	cover := sql.NullString{}
	if coverURI != "" {
		cover = sql.NullString{String: coverURI, Valid: true}
	}
	durationMs, durationSec := old.DurationMs, old.DurationSec
	if tags.DurationMS > 0 {
		durationMs, durationSec = tags.DurationMS, tags.DurationMS/1000
	}
	audioQuality := old.AudioQuality
	if strings.TrimSpace(tags.Quality) != "" {
		audioQuality = sql.NullString{String: tags.Quality, Valid: true}
	}
	merged := old
	merged.Title, merged.Artist, merged.AlbumTitle = title, artist, album
	merged.Lyrics, merged.LyricsFormat, merged.LyricsSource = lyrics, lyricsFormat, lyricsSource
	merged.MetaTitle, merged.MetaArtist, merged.MetaAlbum, merged.MetaCover =
		sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}
	merged.CoverURI = cover
	merged.DurationMs, merged.DurationSec = durationMs, durationSec
	merged.TagsVersion = songTagsVersion
	merged.AudioQuality = audioQuality

	var candidate songRow
	if merged != old {
		candidate = merged
	} else {
		if old.MetaCover.Valid || (old.CoverURI.Valid && strings.TrimSpace(old.CoverURI.String) != "") || strings.TrimSpace(coverURI) == "" {
			return nil
		}
		candidate = old
		candidate.CoverURI = sql.NullString{String: coverURI, Valid: true}
	}

	refreshed := candidate
	if old.MetaTitle.Valid {
		refreshed.Title = old.Title
	}
	if old.MetaArtist.Valid {
		refreshed.Artist = old.Artist
	}
	if old.MetaAlbum.Valid {
		refreshed.AlbumTitle = old.AlbumTitle
	}
	if old.MetaCover.Valid {
		refreshed.CoverURI = old.CoverURI
	} else if coverURI != "" {
		refreshed.CoverURI = sql.NullString{String: coverURI, Valid: true}
	} else {
		refreshed.CoverURI = old.CoverURI
	}
	keepLyrics := strings.TrimSpace(tags.Lyrics) == "" && !(old.LyricsSource.Valid && old.LyricsSource.String == "embedded")
	if keepLyrics {
		refreshed.Lyrics = old.Lyrics
		refreshed.LyricsFormat = old.LyricsFormat
		refreshed.LyricsSource = old.LyricsSource
	}
	refreshed.MetaTitle, refreshed.MetaArtist, refreshed.MetaAlbum, refreshed.MetaCover =
		old.MetaTitle, old.MetaArtist, old.MetaAlbum, old.MetaCover
	if refreshed == old {
		return nil
	}
	return &refreshed
}

func nullText(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return ""
}

func songFromRow(row songRow) song {
	track := song{ID: row.ID, Title: row.Title, Artist: nullText(row.Artist), Album: nullText(row.AlbumTitle), DurationMs: row.DurationMs}
	track.HasCover = row.CoverURI.Valid && strings.TrimSpace(row.CoverURI.String) != ""
	if row.SourceType != "ONLINE" {
		if row.AudioQuality.Valid {
			track.QualityLabel = row.AudioQuality.String
		} else {
			track.QualityLabel = audioFormat(row.Path)
		}
	}
	return track
}
