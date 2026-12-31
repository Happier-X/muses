package main

import (
	"bufio"
	"encoding/binary"
	"strings"
	"unicode/utf16"

	"muses/mygo-client/internal/contract"
)

// ID3 的同步安全整数每字节只使用低七位。
func encodeID3Size(n uint32) uint32 {
	return n&0x7f | n<<1&0x7f00 | n<<2&0x7f0000 | n<<3&0x7f000000
}

// 保留原有 ID3v2.3 或 v2.4 版本。压缩、加密和扩展头交给宿主兼容处理。
func downloadMP3Header(r *bufio.Reader, plan contract.TagPlan, cover []byte) []byte {
	magic, err := r.Peek(3)
	if err != nil {
		return nil
	}
	version := byte(4)
	fields := [...]struct{ id, name string }{{"TIT2", "TITLE"}, {"TPE1", "ARTIST"}, {"TALB", "ALBUM"}, {"USLT", "LYRICS"}}
	// 预留标签头，写完所有帧后回填版本和长度，避免再复制一次封面。
	body := []byte{'I', 'D', '3', 0, 0, 0, 0, 0, 0, 0}
	if string(magic) == "ID3" {
		version, _ = readID3(r, true, func(frame []byte) bool {
			key := string(frame[:4])
			if key == "CHAP" || key == "CTOC" || key == "SEEK" {
				return false
			}
			replace := false
			for _, field := range fields {
				if key == field.id {
					_, replace = plan.Edits[field.name]
					break
				}
			}
			if key == "APIC" {
				replace = plan.Remove
			}
			if key == "TXXX" {
				h := localHeader{scanMetadata: scanMetadata{Fields: map[string]string{}}}
				if !h.id3Frame(frame) {
					return false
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
				body = append(body, frame...)
			}
			return true
		})
		if version == 0 {
			return nil
		}
	}
	frame, err := r.Peek(4)
	if err != nil || frame[0] != 255 || frame[1]&0xe6 != 0xe2 || frame[1]>>3&3 == 1 || frame[2]&12 == 12 || frame[2]>>4 == 15 {
		return nil
	}
	addFrameHeader := func(key string, size uint32) {
		body = append(body, key...)
		if version == 4 {
			size = encodeID3Size(size)
		}
		body = binary.BigEndian.AppendUint32(body, size)
		body = append(body, 0, 0)
	}
	for _, field := range fields {
		value := plan.Edits[field.name]
		if value == "" {
			continue
		}
		text := []byte{3}
		if version == 3 {
			text[0] = 1
		}
		if field.id == "USLT" {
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
		addFrameHeader(field.id, uint32(len(text)))
		body = append(body, text...)
	}
	if plan.Mime != nil {
		addFrameHeader("APIC", uint32(1+len(*plan.Mime)+3+len(cover)))
		body = append(body, 0)
		body = append(body, *plan.Mime...)
		body = append(body, 0, 3, 0)
		body = append(body, cover...)
	}
	body[3] = version
	binary.BigEndian.PutUint32(body[6:], encodeID3Size(uint32(len(body)-10)))
	return body
}
