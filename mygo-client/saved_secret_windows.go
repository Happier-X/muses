package main

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
	"muses/mygo-client/internal/preferences"
)

// 仅打开当前音源由旧版应用保存的口令。两种格式均沿用原有系统或标准库实现。
func sourcePassword(id string) ([]byte, error) {
	invalid := errors.New(playbackWebDAVAuth)
	key := "credential." + id
	prefs, err := preferences.Load(filepath.Join(appDataDirectory(), "muses_settings.preferences_pb"), key)
	if err != nil {
		return nil, invalid
	}
	return openSavedSecret(prefs.String(key), invalid)
}

func openSavedSecret(encoded string, invalid error) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) < 2 {
		return nil, invalid
	}
	switch data[0] {
	case 1:
		input := windows.DataBlob{Size: uint32(len(data) - 1), Data: &data[1]}
		var out windows.DataBlob
		if windows.CryptUnprotectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
			return nil, invalid
		}
		runtime.KeepAlive(data)
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
		plain := unsafe.Slice(out.Data, out.Size)
		defer clear(plain)
		if len(plain) > 0 {
			return append([]byte(nil), plain...), nil
		}
	case 2:
		material, err := os.ReadFile(filepath.Join(appDataDirectory(), "dpapi-fallback.key"))
		if err != nil || len(material) != 32 {
			return nil, invalid
		}
		defer clear(material)
		block, err := aes.NewCipher(material)
		if err != nil {
			return nil, invalid
		}
		aead, err := cipher.NewGCM(block)
		if err != nil || len(data) <= 1+aead.NonceSize()+aead.Overhead() {
			return nil, invalid
		}
		end := 1 + aead.NonceSize()
		plain, err := aead.Open(nil, data[1:end], data[end:], nil)
		if err == nil {
			return plain, nil
		}
	}
	return nil, invalid
}

// 新写入的配置仅使用当前 Windows 用户的系统保护，不创建备用密钥文件。
func protectUserData(plain []byte) (string, error) {
	invalid := errors.New("Windows 无法保护本地配置，未保存更改")
	if len(plain) == 0 || uint64(len(plain)) > 0xffffffff {
		return "", invalid
	}
	input := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	if windows.CryptProtectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
		return "", invalid
	}
	runtime.KeepAlive(plain)
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(append([]byte{1}, unsafe.Slice(out.Data, out.Size)...)), nil
}
