package lyric

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"io"
	"regexp"
	"strings"
)

const qrcBits28Mask uint64 = 0xFFFFFFF0

var (
	qrcKeys                                        = [][]byte{[]byte("!@#)(*$%"), []byte("123ZXC!@"), []byte("!@#)(NHL")}
	qrcIPLeft, qrcIPRight, qrcInvLeft, qrcInvRight = qrcIpTable(ipRule, true), qrcIpTable(ipRule, false), qrcIpTable(invIpRule, true), qrcIpTable(invIpRule, false)
	qrcEHigh, qrcELow                              = qrcEBoxTables()
	qrcSP                                          = qrcSpTable()
)
var qrcDecryptSchedules = [][32]int{
	qrcKeySchedule(qrcKeys[2], 1),
	qrcKeySchedule(qrcKeys[1], 0),
	qrcKeySchedule(qrcKeys[0], 1),
}

func qrcPermuteFromKey(key []byte, table []int) uint64 {
	var out uint64
	mask := uint64(1) << (len(table) - 1)
	for _, pos := range table {
		wordIndex := pos >> 5
		bitInWord := pos & 31
		byteInWord := bitInWord >> 3
		bitInByte := bitInWord & 7
		if (int(key[wordIndex*4+3-byteInWord])>>(7-bitInByte))&1 == 1 {
			out |= mask
		}
		mask >>= 1
	}
	return out
}

func qrcRotateLeft28(value uint64, amount int) uint64 {
	value &= qrcBits28Mask
	return ((value << amount) | (value >> (28 - amount))) & qrcBits28Mask
}

func qrcKeySchedule(key []byte, mode int) [32]int {
	var schedule [32]int
	c := qrcPermuteFromKey(key, keyPermC) << 4
	d := qrcPermuteFromKey(key, keyPermD) << 4
	for i := 0; i < 16; i++ {
		shift := keyRndShift[i]
		c = qrcRotateLeft28(c, shift)
		d = qrcRotateLeft28(d, shift)
		toGen := i
		if mode == 1 {
			toGen = 15 - i
		}
		var subkey uint64
		for k, pos := range keyCompression {
			var bit uint64
			if pos < 28 {
				bit = (c >> (31 - pos)) & 1
			} else {
				bit = (d >> (31 - (pos - 27))) & 1
			}
			if bit == 1 {
				subkey |= 1 << (47 - k)
			}
		}
		high24 := int(((subkey>>40)&255)<<16 | ((subkey>>32)&255)<<8 | (subkey>>24)&255)
		low24 := int(((subkey>>16)&255)<<16 | ((subkey>>8)&255)<<8 | subkey&255)
		schedule[toGen*2], schedule[toGen*2+1] = high24, low24
	}
	return schedule
}

func qrcSboxIndex(a uint32) int {
	return int((a & 32) | ((a & 31) >> 1) | ((a & 1) << 4))
}

func qrcApplyPBox(input uint32) uint32 {
	var out uint32
	for i := 0; i < 32; i++ {
		if input&(1<<uint32(32-pBox[i])) != 0 {
			out |= 1 << uint32(31-i)
		}
	}
	return out
}

func qrcApplyPermutation(input uint64, rule []int) uint64 {
	var out uint64
	for i := 0; i < 64; i++ {
		if (input>>(64-rule[i]))&1 == 1 {
			out |= 1 << uint64(63-i)
		}
	}
	return out
}

func qrcIpTable(rule []int, high bool) [2048]uint32 {
	var table [2048]uint32
	for bytePos := 0; bytePos < 8; bytePos++ {
		for byteVal := 0; byteVal < 256; byteVal++ {
			permuted := qrcApplyPermutation(uint64(byteVal)<<uint64(56-bytePos*8), rule)
			idx := (bytePos << 8) | byteVal
			if high {
				table[idx] = uint32(permuted >> 32)
			} else {
				table[idx] = uint32(permuted)
			}
		}
	}
	return table
}

func qrcEBoxTables() ([1024]uint32, [1024]uint32) {
	var high, low [1024]uint32
	for chunk := 0; chunk < 4; chunk++ {
		for byteVal := 0; byteVal < 256; byteVal++ {
			input := uint32(byteVal) << uint32((3-chunk)*8)
			var high24, low24 uint32
			for i := 0; i < 24; i++ {
				if input>>(32-eBoxTable[i])&1 != 0 {
					high24 |= 1 << uint32(23-i)
				}
			}
			for i := 24; i < 48; i++ {
				if input>>(32-eBoxTable[i])&1 != 0 {
					low24 |= 1 << uint32(47-i)
				}
			}
			idx := (chunk << 8) | byteVal
			high[idx], low[idx] = high24, low24
		}
	}
	return high, low
}

func qrcSpTable() [512]uint32 {
	var table [512]uint32
	for box := 0; box < 8; box++ {
		for input := 0; input < 64; input++ {
			idx := qrcSboxIndex(uint32(input))
			value := uint32(sBoxes[box][idx]) << uint32(28-box*4)
			table[(box<<6)|input] = qrcApplyPBox(value)
		}
	}
	return table
}

func qrcF(state uint32, keyHigh, keyLow int) uint32 {
	b0, b1, b2, b3 := state>>24&255, state>>16&255, state>>8&255, state&255
	high := qrcEHigh[b0] | qrcEHigh[256|b1] | qrcEHigh[512|b2] | qrcEHigh[768|b3]
	low := qrcELow[b0] | qrcELow[256|b1] | qrcELow[512|b2] | qrcELow[768|b3]
	xorHigh, xorLow := high^uint32(keyHigh), low^uint32(keyLow)
	return qrcSP[(xorHigh>>18)&63] | qrcSP[64|(xorHigh>>12)&63] |
		qrcSP[128|(xorHigh>>6)&63] | qrcSP[192|xorHigh&63] |
		qrcSP[256|(xorLow>>18)&63] | qrcSP[320|(xorLow>>12)&63] |
		qrcSP[384|(xorLow>>6)&63] | qrcSP[448|xorLow&63]
}

func qrcDesCrypt(input []byte, inOffset int, output []byte, schedule [32]int) {
	var left, right uint32
	for i := 0; i < 8; i++ {
		idx := i<<8 | int(input[inOffset+i])&255
		left |= qrcIPLeft[idx]
		right |= qrcIPRight[idx]
	}
	for i := 0; i < 15; i++ {
		left, right = right, left^qrcF(right, schedule[i*2], schedule[i*2+1])
	}
	left ^= qrcF(right, schedule[30], schedule[31])
	var outLeft, outRight uint32
	for i := 0; i < 4; i++ {
		idxL := i<<8 | int((left>>uint32(24-i*8))&255)
		outLeft |= qrcInvLeft[idxL]
		outRight |= qrcInvRight[idxL]
		idxR := (i+4)<<8 | int((right>>uint32(24-i*8))&255)
		outLeft |= qrcInvLeft[idxR]
		outRight |= qrcInvRight[idxR]
	}
	output[0], output[1], output[2], output[3] = byte(outLeft>>24), byte(outLeft>>16), byte(outLeft>>8), byte(outLeft)
	output[4], output[5], output[6], output[7] = byte(outRight>>24), byte(outRight>>16), byte(outRight>>8), byte(outRight)
}

func qrcDecryptBlock(input []byte, inOffset int, output []byte, outOffset int) {
	var first, second [8]byte
	qrcDesCrypt(input, inOffset, first[:], qrcDecryptSchedules[0])
	qrcDesCrypt(first[:], 0, second[:], qrcDecryptSchedules[1])
	qrcDesCrypt(second[:], 0, first[:], qrcDecryptSchedules[2])
	copy(output[outOffset:outOffset+8], first[:])
}

func qrcInflate(data []byte) ([]byte, error) {
	reader, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	limit := int64(32 << 20)
	out, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, io.ErrShortBuffer
	}
	if len(out) >= 3 && bytes.Equal(out[:3], []byte{0xEF, 0xBB, 0xBF}) {
		out = out[3:]
	}
	return out, nil
}

func qrcDecryptHex(value string) *string {
	raw := strings.TrimSpace(value)
	if raw == "" || len(raw)%2 != 0 {
		return nil
	}
	encrypted, err := hex.DecodeString(raw)
	if err != nil || len(encrypted) == 0 || len(encrypted)%8 != 0 {
		return nil
	}
	decrypted := make([]byte, len(encrypted))
	for offset := 0; offset < len(encrypted); offset += 8 {
		qrcDecryptBlock(encrypted, offset, decrypted, offset)
	}
	out, err := qrcInflate(decrypted)
	if err != nil {
		return nil
	}
	text := string(out)
	return &text
}

var (
	qrcLines        = regexp.MustCompile(`\r?\n`)
	qrcTimestamp    = regexp.MustCompile(`^\[\d+,\d+\]`)
	qrcContentBound = regexp.MustCompile(`(?i)LyricContent="([\s\S]*?)"\s*/>`)
	qrcContentOpen  = regexp.MustCompile(`(?i)LyricContent="([\s\S]*?)"`)
)

func qrcLooksLikeBracket(text string) bool {
	for _, line := range qrcLines.Split(text, -1) {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "{") {
			return qrcTimestamp.MatchString(trimmed)
		}
	}
	return false
}

func qrcExtractContent(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	if qrcLooksLikeBracket(raw) && !strings.Contains(raw, "<Qrc") {
		return raw
	}
	match := qrcContentBound.FindStringSubmatch(raw)
	if match == nil {
		match = qrcContentOpen.FindStringSubmatch(raw)
	}
	if match == nil {
		return raw
	}
	replacer := strings.NewReplacer("&quot;", "\"", "&lt;", "<", "&gt;", ">", "&amp;", "&", "&#10;", "\n", "&#13;", "\r")
	return replacer.Replace(match[1])
}

func QrcDecode(value string) any { return qrcDecryptToPlain(value) }

func qrcDecryptToPlain(value string) *string {
	text := qrcDecryptHex(value)
	if text == nil {
		return nil
	}
	plain := strings.TrimSpace(qrcExtractContent(*text))
	if plain == "" || !qrcLooksLikeBracket(plain) {
		return nil
	}
	return &plain
}
