package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/unicode"
)

// 仅读常见的文件头。元数据不完整、超限或编码不支持时交给原有探测器，
// 解析完成之前不写入扫描结果和封面缓存。
type localHeader struct {
	scanMetadata
	duration int64
	cover    []byte
}

const maxLocalHeader = 10 << 20

func readLocalHeader(target scanTarget, track *scannedFile) bool {
	ext := strings.ToLower(filepath.Ext(track.Path))
	if ext != ".flac" && ext != ".mp3" {
		return false
	}
	f, err := os.Open(track.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := localHeader{scanMetadata: scanMetadata{Fields: make(map[string]string)}}
	if ext == ".flac" {
		if !h.flac(f) {
			return false
		}
	} else if !h.mp3(f) {
		return false
	}
	track.Title, track.Artist, track.Album, track.Lyrics = h.tags(true)
	track.Tagged, track.Quality, track.DurationMS = true, h.quality(), h.duration
	if len(h.cover) > 0 {
		saveLocalCover(target, track, h.cover)
	}
	return true
}

func (h *localHeader) field(key, value string) bool {
	key = strings.ToLower(key)
	if strings.HasPrefix(key, "lyrics-") {
		key = "uslt"
	}
	key = scanTagKey.Replace(key)
	if key == "metadatablockpicture" || key == "coverart" {
		return false
	}
	if slices.Contains(scanFieldNames, key) {
		if _, duplicate := h.Fields[key]; duplicate || !utf8.ValidString(value) {
			return false
		}
		h.Fields[key] = strings.TrimRight(value, "\x00")
	}
	return true
}

func (h *localHeader) picture(data []byte) bool {
	if len(data) == 0 || len(data) > 8<<20 || h.cover != nil {
		return false
	}
	if !bytes.HasPrefix(data, []byte("\xff\xd8\xff")) && !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return false
	}
	h.cover = data
	return true
}

func (h *localHeader) flac(f *os.File) bool {
	var info [42]byte
	if _, err := io.ReadFull(f, info[:]); err != nil || string(info[:4]) != "fLaC" {
		return false
	}
	h.duration = audioHeaderDuration(info[:])
	if h.duration <= 0 {
		return false
	}
	stream := binary.BigEndian.Uint64(info[18:])
	h.Lossless, h.SampleRate, h.Bits = true, int(stream>>44), int(stream>>36&31)+1
	last := info[4]&128 != 0
	left := maxLocalHeader
	for blocks := 0; !last; blocks++ {
		var head [4]byte
		if _, err := io.ReadFull(f, head[:]); err != nil || blocks >= 128 {
			return false
		}
		last = head[0]&128 != 0
		size := int(binary.BigEndian.Uint32(head[:]) & 0xffffff)
		left -= size
		if left < 0 {
			return false
		}
		switch head[0] & 127 {
		case 1, 2, 3, 5:
			if _, err := f.Seek(int64(size), io.SeekCurrent); err != nil {
				return false
			}
		case 4, 6:
			data := make([]byte, size)
			if _, err := io.ReadFull(f, data); err != nil {
				return false
			}
			if head[0]&127 == 4 {
				if !h.comments(data) {
					return false
				}
			} else if !h.flacPicture(data) {
				return false
			}
		default:
			return false
		}
	}
	var frame [2]byte
	_, err := io.ReadFull(f, frame[:])
	return err == nil && frame[0] == 255 && frame[1]&254 == 248
}

func (h *localHeader) comments(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	n := int(binary.LittleEndian.Uint32(data))
	if n < 0 || n > len(data)-8 {
		return false
	}
	count := binary.LittleEndian.Uint32(data[4+n:])
	data = data[8+n:]
	if count > 4096 {
		return false
	}
	for range count {
		if len(data) < 4 {
			return false
		}
		size := int(binary.LittleEndian.Uint32(data))
		if size < 0 || size > len(data)-4 {
			return false
		}
		key, value, ok := strings.Cut(string(data[4:4+size]), "=")
		if !ok || !h.field(key, value) {
			return false
		}
		data = data[4+size:]
	}
	return true
}

func (h *localHeader) flacPicture(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	data = data[4:]
	// 跳过带长度的媒体类型、描述，以及宽高、位深和调色板信息。
	for range 2 {
		if len(data) < 4 {
			return false
		}
		n := int(binary.BigEndian.Uint32(data))
		if n < 0 || n > len(data)-4 {
			return false
		}
		data = data[4+n:]
	}
	return len(data) >= 20 && int(binary.BigEndian.Uint32(data[16:])) == len(data)-20 && h.picture(data[20:])
}

func id3Size(b []byte) int {
	n := 0
	for _, v := range b {
		if v >= 128 {
			return -1
		}
		n = n<<7 | int(v)
	}
	return n
}

func (h *localHeader) mp3(f *os.File) bool {
	var head [10]byte
	if _, err := io.ReadFull(f, head[:]); err != nil || string(head[:3]) != "ID3" || (head[3] != 3 && head[3] != 4) || head[5] != 0 {
		return false
	}
	size := id3Size(head[6:])
	if size < 0 || size > maxLocalHeader {
		return false
	}
	tags := make([]byte, size)
	if _, err := io.ReadFull(f, tags); err != nil {
		return false
	}
	for count := 0; len(tags) > 0 && tags[0] != 0; count++ {
		if len(tags) < 10 || count >= 4096 || tags[9] != 0 {
			return false
		}
		n := int(binary.BigEndian.Uint32(tags[4:8]))
		if head[3] == 4 {
			n = id3Size(tags[4:8])
		}
		if n <= 0 || n > len(tags)-10 || !h.id3Frame(string(tags[:4]), tags[10:10+n]) {
			return false
		}
		tags = tags[10+n:]
	}
	// 只接受带帧数索引的音频，不用首帧码率估算变码率文件的时长。
	var frame [128]byte
	if _, err := io.ReadFull(f, frame[:]); err != nil || frame[0] != 255 || frame[1]&0xe6 != 0xe2 {
		return false
	}
	h.duration = audioHeaderDuration(frame[:])
	if h.duration <= 0 {
		return false
	}
	stat, err := f.Stat()
	if err != nil {
		return false
	}
	h.BitrateKbps = int((stat.Size() - int64(size+10)) * 8 / h.duration)
	return h.BitrateKbps > 0 && h.BitrateKbps <= 640
}

func (h *localHeader) id3Frame(key string, data []byte) bool {
	enc, body := data[0], data[1:]
	switch key {
	case "APIC":
		_, rest, ok := bytes.Cut(body, []byte{0})
		if !ok || len(rest) < 2 || enc != 0 && enc != 3 {
			return false
		}
		_, pic, ok := bytes.Cut(rest[1:], []byte{0})
		return ok && h.picture(pic)
	case "USLT":
		if len(body) < 3 {
			return false
		}
		body = body[3:]
	case "TIT2", "TPE1", "TPE2", "TALB", "TXXX":
	case "SYLT", "CHAP":
		return false
	default:
		return true
	}
	switch enc {
	case 0:
		for _, b := range body {
			if b >= 128 {
				return false
			}
		}
	case 1, 2:
		policy := unicode.IgnoreBOM
		if enc == 1 {
			policy = unicode.ExpectBOM
		}
		decoded, err := unicode.UTF16(unicode.BigEndian, policy).NewDecoder().Bytes(body)
		if err != nil {
			return false
		}
		body = decoded
	case 3:
	default:
		return false
	}
	value := string(body)
	if key == "USLT" || key == "TXXX" {
		desc, text, ok := strings.Cut(value, "\x00")
		if !ok {
			return false
		}
		if key == "TXXX" {
			key = desc
		}
		value = strings.TrimPrefix(text, "\ufeff")
	}
	return h.field(key, value)
}
