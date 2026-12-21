package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

func (p state) currentQueueIndex() int {
	if p.SongID == "" {
		return -1
	}
	if p.QueueIndex != nil {
		index := *p.QueueIndex
		if index >= 0 && index < len(p.Queue) && p.Queue[index] == p.SongID {
			return index
		}
	}
	return slices.Index(p.Queue, p.SongID)
}

type song struct {
	ID, Title, Artist, Album       string
	PerformanceLabel, QualityLabel string
	DurationMs                     int64
	HasCover                       bool
}

type library struct{ Songs []song }

type state struct {
	SongID                 string
	Song                   *song
	Queue                  []string
	QueueIndex             *int
	ShuffleEnabled         bool
	RepeatMode             string
	IsPlaying              bool
	IsBuffering            bool
	PositionMs, DurationMs int64
	PlaybackError          string
	SourceNotice           string
	HistoryRevision        int64
	TagsRevision           int64
	SampledAt              time.Time `json:"-"`
}

func (p state) positionAt(now time.Time) int64 {
	if !p.IsPlaying || p.SampledAt.IsZero() {
		return p.PositionMs
	}
	position := p.PositionMs + min(1500, max(0, now.Sub(p.SampledAt).Milliseconds()))
	if p.DurationMs > 0 {
		return min(position, p.DurationMs)
	}
	return position
}

func filter(songs []song, q string) []song {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return songs
	}
	var result []song
	for _, s := range songs {
		if strings.Contains(strings.ToLower(s.Title), q) || strings.Contains(strings.ToLower(s.Artist), q) || strings.Contains(strings.ToLower(s.Album), q) {
			result = append(result, s)
		}
	}
	return result
}

func clock(ms int64) string {
	sec := max(0, ms) / 1000
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func (s song) label() string {
	title := s.Title
	if title == "" {
		title = s.ID
	}
	if s.Artist != "" {
		title += " · " + s.Artist
	}
	return title
}

func (s song) subtitle() string {
	if s.Artist == "" {
		return s.Album
	}
	if s.Album == "" {
		return s.Artist
	}
	return s.Artist + " - " + s.Album
}

type command struct {
	path   string
	body   any
	before func() bool
}

type filteredLibraryPlay struct {
	SongID  string   `json:"songId"`
	SongIDs []string `json:"songIds"`
}

func play(id string) command {
	return command{path: "/player/play", body: map[string]string{"songId": id}}
}
func control(action string) command { return command{path: "/player/" + action, body: struct{}{}} }
