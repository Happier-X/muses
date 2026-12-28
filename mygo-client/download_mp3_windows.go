package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"unicode/utf16"

	"muses/mygo-client/internal/contract"
)

func appendID3Size(dst []byte, n int) []byte {
	return append(dst, byte(n>>21)&127, byte(n>>14)&127, byte(n>>7)&127, byte(n)&127)
}

// 保留原有 ID3v2.3 或 v2.4 版本。压缩、加密和扩展头交给宿主兼容处理。
func downloadMP3Header(r *bufio.Reader, plan contract.TagPlan, cover []byte) []byte {
	version := byte(4)
	var data []byte
	magic, err := r.Peek(3)
	if err != nil {
		return nil
	}
	if string(magic) == "ID3" {
		var head [10]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return nil
		}
		version = head[3]
		size := id3Size(head[6:])
		if version != 3 && version != 4 || head[4] != 0 || head[5] != 0 || size < 0 || size > maxLocalHeader {
			return nil
		}
		data = make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return nil
		}
	}
	frame, err := r.Peek(4)
	if err != nil || frame[0] != 255 || frame[1]&0xe6 != 0xe2 || frame[1]>>3&3 == 1 || frame[2]&12 == 12 || frame[2]>>4 == 15 {
		return nil
	}
	keys := map[string]string{"TIT2": "TITLE", "TPE1": "ARTIST", "TALB": "ALBUM", "USLT": "LYRICS"}
	var body []byte
	for count := 0; len(data) > 0; count++ {
		if data[0] == 0 {
			if len(bytes.Trim(data, "\x00")) != 0 {
				return nil
			}
			break
		}
		if count >= 4096 || len(data) < 10 || data[8] != 0 || data[9] != 0 {
			return nil
		}
		n := int(binary.BigEndian.Uint32(data[4:8]))
		if version == 4 {
			n = id3Size(data[4:8])
		}
		if n <= 0 || n > len(data)-10 {
			return nil
		}
		key := string(data[:4])
		if key == "CHAP" || key == "CTOC" || key == "SEEK" {
			return nil
		}
		_, replace := plan.Edits[keys[key]]
		if key == "APIC" {
			replace = plan.Remove
		}
		if key == "TXXX" {
			h := localHeader{scanMetadata: scanMetadata{Fields: map[string]string{}}}
			if !h.id3Frame(key, data[10:10+n]) {
				return nil
			}
			for name := range h.Fields {
				if name == "unsyncedlyrics" || name == "uslt" {
					name = "lyrics"
				}
				if _, ok := plan.Edits[strings.ToUpper(name)]; ok {
					replace = true
				}
			}
		}
		if !replace {
			body = append(body, data[:10+n]...)
		}
		data = data[10+n:]
	}
	add := func(key string, payload []byte) {
		body = append(body, key...)
		if version == 4 {
			body = appendID3Size(body, len(payload))
		} else {
			body = binary.BigEndian.AppendUint32(body, uint32(len(payload)))
		}
		body = append(body, 0, 0)
		body = append(body, payload...)
	}
	for _, key := range []string{"TIT2", "TPE1", "TALB", "USLT"} {
		value := plan.Edits[keys[key]]
		if value == "" {
			continue
		}
		text := []byte{3}
		if version == 3 {
			text[0] = 1
		}
		if key == "USLT" {
			text = append(text, "eng"...)
			if version == 3 {
				text = append(text, 255, 254, 0, 0)
			} else {
				text = append(text, 0)
			}
		}
		if version == 3 {
			text = append(text, 255, 254)
			for _, u := range utf16.Encode([]rune(value)) {
				text = binary.LittleEndian.AppendUint16(text, u)
			}
		} else {
			text = append(text, value...)
		}
		add(key, text)
	}
	if plan.Mime != nil {
		pic := append([]byte{0}, *plan.Mime...)
		pic = append(pic, 0, 3, 0)
		add("APIC", append(pic, cover...))
	}
	head := appendID3Size([]byte{'I', 'D', '3', version, 0, 0}, len(body))
	return append(head, body...)
}
