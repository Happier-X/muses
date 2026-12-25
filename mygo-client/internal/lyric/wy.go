package lyric

import (
	"crypto/aes"
	"crypto/md5"
	"encoding/hex"
	"strings"
)

var wyEapiKey = []byte("e82ckenh8dichen8")

func wyMD5(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func WyEapiParams(apiPath, payload string) string {
	message := "nobody" + apiPath + "use" + payload + "md5forencrypt"
	data := apiPath + "-36cd479b6b5-" + payload + "-36cd479b6b5-" + wyMD5(message)
	block, err := aes.NewCipher(wyEapiKey)
	if err != nil {
		panic(err)
	}
	padding := aes.BlockSize - len(data)%aes.BlockSize
	plain := []byte(data)
	for i := 0; i < padding; i++ {
		plain = append(plain, byte(padding))
	}
	for offset := 0; offset < len(plain); offset += aes.BlockSize {
		block.Encrypt(plain[offset:offset+aes.BlockSize], plain[offset:offset+aes.BlockSize])
	}
	return strings.ToUpper(hex.EncodeToString(plain))
}
