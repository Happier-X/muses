package lyric

import (
	"crypto/aes"
	"encoding/hex"
	"strings"
	"testing"
)

func TestWyEapiParams(t *testing.T) {
	if wyMD5("") != "d41d8cd98f00b204e9800998ecf8427e" || wyMD5("abc") != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatal("md5")
	}
	path := "/api/song/lyric/v1"
	payload := `{"id":123,"cp":false,"tv":-1,"lv":-1,"rv":-1,"kv":-1,"yv":1,"ytv":1,"yrv":-1}`
	cipherText := WyEapiParams(path, payload)
	if len(cipherText)%32 != 0 || cipherText != strings.ToUpper(cipherText) {
		t.Fatal(cipherText)
	}
	raw, err := hex.DecodeString(cipherText)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(wyEapiKey)
	for i := 0; i < len(raw); i += aes.BlockSize {
		block.Decrypt(raw[i:i+aes.BlockSize], raw[i:i+aes.BlockSize])
	}
	padding := int(raw[len(raw)-1])
	plain := string(raw[:len(raw)-padding])
	prefix := path + "-36cd479b6b5-" + payload + "-36cd479b6b5-"
	if !strings.HasPrefix(plain, prefix) || strings.TrimPrefix(plain, prefix) != wyMD5("nobody"+path+"use"+payload+"md5forencrypt") {
		t.Fatal(plain)
	}
}
