package main

import (
	"bufio"
	"bytes"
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
	add := func(kind byte, data []byte) {
		lastBlock = len(header)
		header = binary.BigEndian.AppendUint32(header, uint32(kind)<<24|uint32(len(data)))
		header = append(header, data...)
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
		data := make([]byte, n)
		if _, err := io.ReadFull(r, data); err != nil {
			return nil
		}
		switch {
		case kind == 4:
			if comments != nil || n < 8 {
				return nil
			}
			comments = data
		case kind == 6 && plan.Remove:
			// 新封面在注释后统一写入。
		case kind == 1:
			// 重新生成文件时不复制旧的填充块。
		default:
			add(kind, data)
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
	add(4, comments)
	if plan.Mime != nil {
		be := binary.BigEndian
		pic := be.AppendUint32(nil, 3)
		pic = be.AppendUint32(pic, uint32(len(*plan.Mime)))
		pic = append(pic, *plan.Mime...)
		for _, v := range []int{0, int(plan.Width), int(plan.Height), 0, 0, len(cover)} {
			pic = be.AppendUint32(pic, uint32(v))
		}
		add(6, append(pic, cover...))
	}
	header[lastBlock] |= 128
	return header
}

func downloadComments(data []byte, edits map[string]string) []byte {
	le := binary.LittleEndian
	vendor := []byte("Muses")
	var kept [][]byte
	read := func() ([]byte, bool) {
		if len(data) < 4 {
			return nil, false
		}
		n := int(le.Uint32(data))
		if n > len(data)-4 {
			return nil, false
		}
		value := data[4 : 4+n]
		data = data[4+n:]
		return value, true
	}
	if data != nil {
		var ok bool
		vendor, ok = read()
		if !ok || len(data) < 4 {
			return nil
		}
		count := le.Uint32(data)
		if count > 4096 {
			return nil
		}
		data = data[4:]
		for range count {
			field, ok := read()
			key, _, found := bytes.Cut(field, []byte("="))
			if !ok || !found {
				return nil
			}
			name := strings.ToUpper(string(key))
			if name == "UNSYNCEDLYRICS" || name == "UNSYNCED LYRICS" || strings.HasPrefix(name, "LYRICS-") {
				name = "LYRICS"
			}
			if _, replace := edits[name]; !replace {
				kept = append(kept, field)
			}
		}
		if len(data) != 0 {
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
