package metadata

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"io"
	"slices"
	"strings"
)

// 音源脚本已有的字节和加密接口。协议规定的编码只用于脚本兼容。
func lxCodec(m object) any {
	const limit = 16 << 20
	standard := base64.StdEncoding
	data, err := standard.DecodeString(val(m, "data"))
	if err != nil {
		return nil
	}
	text := val(m, "input")
	encoding := strings.ToLower(val(m, "format"))
	switch m["cmd"] {
	case "md5":
		sum := md5.Sum([]byte(text))
		return hex.EncodeToString(sum[:])
	case "random":
		n := integer(m["size"])
		if n > limit/2 {
			return nil
		}
		b := make([]byte, max(0, n))
		rand.Read(b)
		return hex.EncodeToString(b)
	case "from":
		b := []byte(text)
		switch encoding {
		case "hex":
			trimmed := strings.TrimSpace(text)
			if len(trimmed)%2 == 0 {
				b = make([]byte, len(trimmed)/2)
				for i := range b {
					v, e := hex.DecodeString(trimmed[2*i : 2*i+2])
					if e == nil {
						b[i] = v[0]
					}
				}
			}
		case "base64":
			b, err = standard.DecodeString(text)
			if err != nil {
				b, err = base64.RawStdEncoding.DecodeString(text)
			}
			if err != nil {
				return nil
			}
		case "latin1", "binary":
			b = b[:0]
			for _, r := range text {
				if r > 255 {
					r = '?'
				}
				b = append(b, byte(r))
			}
		}
		return standard.EncodeToString(b)
	case "to":
		switch encoding {
		case "hex":
			return hex.EncodeToString(data)
		case "base64":
			return standard.EncodeToString(data)
		case "latin1", "binary":
			var buf strings.Builder
			for _, v := range data {
				buf.WriteRune(rune(v))
			}
			return buf.String()
		default:
			return string(data)
		}
	case "inflate":
		z, e := zlib.NewReader(bytes.NewReader(data))
		if e != nil {
			return nil
		}
		defer z.Close()
		raw, e := io.ReadAll(io.LimitReader(z, limit+1))
		if e != nil || len(raw) > limit {
			return nil
		}
		return standard.EncodeToString(raw)
	case "deflate":
		var out bytes.Buffer
		w := zlib.NewWriter(&out)
		if _, e := w.Write(data); e != nil || w.Close() != nil {
			return nil
		}
		return standard.EncodeToString(out.Bytes())
	case "rsa":
		key := val(m, "key")
		var der []byte
		if block, _ := pem.Decode([]byte(key)); block != nil {
			der = block.Bytes
		} else {
			der, err = standard.DecodeString(strings.Join(strings.Fields(key), ""))
			if err != nil {
				return nil
			}
		}
		pub, e := x509.ParsePKCS1PublicKey(der)
		if e != nil {
			v, e := x509.ParsePKIXPublicKey(der)
			if e != nil {
				return nil
			}
			pub, _ = v.(*rsa.PublicKey)
		}
		if pub == nil {
			return nil
		}
		b, e := rsa.EncryptPKCS1v15(rand.Reader, pub, data)
		if e != nil {
			return nil
		}
		return strings.ToUpper(hex.EncodeToString(b))
	case "aes":
		block, e := aes.NewCipher([]byte(val(m, "key")))
		if e != nil {
			return nil
		}
		_, mode, ok := strings.Cut(strings.TrimPrefix(encoding, "aes-"), "-")
		if !ok {
			mode = "cbc"
		}
		iv := []byte(val(m, "iv"))
		if mode != "ecb" && len(iv) != aes.BlockSize {
			return nil
		}
		if mode == "ecb" || mode == "cbc" {
			n := aes.BlockSize - len(data)%aes.BlockSize
			data = append(data, bytes.Repeat([]byte{byte(n)}, n)...)
		}
		switch mode {
		case "ecb":
			for b := range slices.Chunk(data, aes.BlockSize) {
				block.Encrypt(b, b)
			}
		case "cbc":
			cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)
		case "ctr":
			cipher.NewCTR(block, iv).XORKeyStream(data, data)
		case "cfb":
			cipher.NewCFBEncrypter(block, iv).XORKeyStream(data, data)
		case "ofb":
			cipher.NewOFB(block, iv).XORKeyStream(data, data)
		default:
			return nil
		}
		return strings.ToUpper(hex.EncodeToString(data))
	}
	return nil
}
