package main

import (
	"encoding/binary"
	"math"
)

// 仅使用文件中声明的时长，避免把变码率或缺少索引的音频误判为试听片段。
func audioHeaderDuration(data []byte) int64 {
	be := binary.BigEndian
	if len(data) >= 42 && string(data[:4]) == "fLaC" && data[4]&127 == 0 && string(data[5:8]) == "\x00\x00\x22" {
		v := be.Uint64(data[18:])
		if rate := v >> 44; rate > 0 && v&0xfffffffff != 0 {
			return int64(v&0xfffffffff) * 1000 / int64(rate)
		}
	}
	if len(data) >= 8 && string(data[4:8]) == "ftyp" {
		return mp4Duration(data, 0)
	}
	if len(data) >= 10 && string(data[:3]) == "ID3" {
		size := 0
		for _, b := range data[6:10] {
			if b >= 128 {
				return 0
			}
			size = size<<7 | int(b)
		}
		size += 10
		if data[5]&16 != 0 {
			size += 10
		}
		if size > len(data) {
			return 0
		}
		data = data[size:]
	}
	for i := 0; i < 4096 && i+4 <= len(data); i++ {
		frame := data[i:]
		if frame[0] != 255 || frame[1]&0xe6 != 0xe2 {
			continue
		}
		version, rateIndex, bitrate := frame[1]>>3&3, frame[2]>>2&3, frame[2]>>4
		if version == 1 || rateIndex == 3 || bitrate == 0 || bitrate == 15 {
			continue
		}
		rate := []int64{44100, 48000, 32000}[rateIndex] / []int64{4, 1, 2, 1}[version]
		side, samples := 17, int64(576)
		mono := frame[3]>>6 == 3
		if version == 3 {
			side, samples = 32, 1152
			if mono {
				side = 17
			}
		} else if mono {
			side = 9
		}
		offset := 4 + side
		if frame[1]&1 == 0 {
			offset += 2
		}
		var frames uint32
		if len(frame) >= offset+12 && (string(frame[offset:offset+4]) == "Xing" || string(frame[offset:offset+4]) == "Info") && frame[offset+7]&1 != 0 {
			frames = be.Uint32(frame[offset+8:])
		} else if len(frame) >= 54 && string(frame[36:40]) == "VBRI" {
			frames = be.Uint32(frame[50:])
		}
		return int64(frames) * samples * 1000 / rate
	}
	return 0
}

func mp4Duration(data []byte, depth int) int64 {
	if depth > 4 {
		return 0
	}
	be := binary.BigEndian
	for len(data) >= 8 {
		size, header := uint64(be.Uint32(data)), uint64(8)
		if size == 1 {
			if len(data) < 16 {
				return 0
			}
			size, header = be.Uint64(data[8:]), 16
		} else if size == 0 {
			size = uint64(len(data))
		}
		if size < header || size > uint64(len(data)) {
			return 0
		}
		body := data[header:size]
		switch string(data[4:8]) {
		case "moov", "trak", "mdia":
			if ms := mp4Duration(body, depth+1); ms > 0 {
				return ms
			}
		case "mvhd", "mdhd":
			var rate, duration uint64
			if len(body) >= 20 && body[0] == 0 {
				rate, duration = uint64(be.Uint32(body[12:])), uint64(be.Uint32(body[16:]))
				if duration == math.MaxUint32 {
					duration = 0
				}
			} else if len(body) >= 32 && body[0] == 1 {
				rate, duration = uint64(be.Uint32(body[20:])), be.Uint64(body[24:])
			}
			if rate > 0 && duration > 0 && duration <= math.MaxInt64/1000 {
				return int64(duration * 1000 / rate)
			}
		}
		data = data[size:]
	}
	return 0
}
