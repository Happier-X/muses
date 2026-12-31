package main

import (
	"bufio"
	"encoding/binary"
	"io"
	"strings"

	"muses/mygo-client/internal/contract"
)

// 只改写注释和封面块，保留流信息、定位表及其余元数据，音频帧不经过解码。
func downloadFLACHeader(r *bufio.Reader, plan contract.TagPlan, cover []byte) []byte {
	var block [4]byte
	if _, err := io.ReadFull(r, block[:]); err != nil || string(block[:]) != "fLaC" {
		return nil
	}
	header := []byte("fLaC")
	lastBlock := -1
	addBlockHeader := func(kind byte, size int) {
		lastBlock = len(header)
		header = binary.BigEndian.AppendUint32(header, uint32(kind)<<24|uint32(size))
	}
	var comments []byte
	remaining := maxLocalHeader
	for count := 0; ; count++ {
		if _, err := io.ReadFull(r, block[:]); err != nil || count >= 128 {
			return nil
		}
		kind := block[0] & 127
		n := int(binary.BigEndian.Uint32(block[:]) & 0xffffff)
		remaining -= n + 4
		if remaining < 0 || kind > 6 || (count == 0) != (kind == 0) || kind == 0 && n != 34 {
			return nil
		}
		switch {
		case kind == 4:
			if comments != nil || n < 8 {
				return nil
			}
			comments = make([]byte, n)
			if _, err := io.ReadFull(r, comments); err != nil {
				return nil
			}
		case kind == 1 || kind == 6 && plan.Remove:
			// 跳过填充和待替换的旧封面，避免为整块数据分配内存。
			if _, err := r.Discard(n); err != nil {
				return nil
			}
		default:
			addBlockHeader(kind, n)
			header = append(header, make([]byte, n)...)
			if _, err := io.ReadFull(r, header[len(header)-n:]); err != nil {
				return nil
			}
		}
		if block[0]&128 != 0 {
			break
		}
	}
	frame, err := r.Peek(2)
	if err != nil || frame[0] != 255 || frame[1]&254 != 248 {
		return nil
	}
	comments = downloadComments(comments, plan.Edits)
	if comments == nil {
		return nil
	}
	addBlockHeader(4, len(comments))
	header = append(header, comments...)
	if plan.Mime != nil {
		// 图片块包含八个四字节整数、媒体类型和图片内容。
		addBlockHeader(6, 8*4+len(*plan.Mime)+len(cover))
		header = binary.BigEndian.AppendUint32(header, 3)
		header = binary.BigEndian.AppendUint32(header, uint32(len(*plan.Mime)))
		header = append(header, *plan.Mime...)
		for _, v := range []int{0, int(plan.Width), int(plan.Height), 0, 0, len(cover)} {
			header = binary.BigEndian.AppendUint32(header, uint32(v))
		}
		header = append(header, cover...)
	}
	header[lastBlock] |= 128
	return header
}

func downloadComments(data []byte, edits map[string]string) []byte {
	le := binary.LittleEndian
	vendor := []byte("Muses")
	var kept [][]byte
	if data != nil {
		var ok bool
		vendor, ok = readVorbisComments(data, true, func(field []byte, equal int) bool {
			name := strings.ToUpper(string(field[:equal]))
			if name == "UNSYNCEDLYRICS" || name == "UNSYNCED LYRICS" || strings.HasPrefix(name, "LYRICS-") {
				name = "LYRICS"
			}
			if _, replace := edits[name]; !replace {
				kept = append(kept, field)
			}
			return true
		})
		if !ok {
			return nil
		}
	}
	for _, key := range contract.TagFields {
		name := strings.ToUpper(key)
		if text := edits[name]; text != "" {
			kept = append(kept, []byte(name+"="+text))
		}
	}
	out := le.AppendUint32(nil, uint32(len(vendor)))
	out = append(out, vendor...)
	out = le.AppendUint32(out, uint32(len(kept)))
	for _, v := range kept {
		out = le.AppendUint32(out, uint32(len(v)))
		out = append(out, v...)
	}
	return out
}
