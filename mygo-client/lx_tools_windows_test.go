package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// 用临时测试密钥和固定文本核对参数位置、编码与输出格式。
func lxToolsScript(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "0123456789abcdef"
	const iv = "fedcba9876543210"
	const plain = "测试文本"
	block, err := aes.NewCipher([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	encrypted := make([]byte, len(plain))
	cipher.NewCTR(block, []byte(iv)).XORKeyStream(encrypted, []byte(plain))
	return fmt.Sprintf(`(()=>{
 const c=lx.utils.crypto;
 if(c.md5("abc")!=="900150983cd24fb0d6963f7d28e17f72") throw Error("摘要格式不一致");
 if(!/^[0-9a-f]{32}$/.test(c.randomBytes(16))) throw Error("随机字节长度不一致");
 if(c.aesEncrypt(%q,"aes-128-ctr",%q,%q)!==%q) throw Error("AES 输出不一致");
 const result=c.rsaEncrypt(%q,%q);
 if(!/^[0-9A-F]{512}$/.test(result)) throw Error("RSA 输出格式不一致");
 lx.send("inited",{sources:{tx:{actions:["musicUrl"],qualitys:["320k"]}}});
})();`, plain, secret, iv, strings.ToUpper(hex.EncodeToString(encrypted)), plain, base64.StdEncoding.EncodeToString(der))
}

func TestLxToolsWithoutEngine(t *testing.T) {
	withoutEngine(t)
	info, err := inspectLxScript(t.Context(), lxToolsScript(t))
	if err != nil || info == nil || !slices.Equal(info.Platforms, []string{"tx"}) {
		t.Fatal(info, err)
	}
}

func TestLxToolArguments(t *testing.T) {
	for _, expr := range []string{
		`c.randomBytes(0)===""&&c.randomBytes(-1)===""`,
		`c.randomBytes(3.75).length===6`,
		`fails(()=>c.randomBytes(8388609))`,
		`fails(()=>c.randomBytes(4294967297))`,
		`fails(()=>c.aesEncrypt("x","aes-128-cbc","short","1234567890123456"))`,
		`fails(()=>c.rsaEncrypt("x","invalid"))`,
		`c.aesEncrypt("x","aes-128-ecb","1234567890123456").length===32`,
	} {
		src := `const c=lx.utils.crypto;const fails=f=>{try{f();return false}catch(e){return true}};
 if(` + expr + `)lx.send("inited",{sources:{kw:{}}})`
		info, err := inspectLxScript(t.Context(), src)
		if err != nil || info == nil || !slices.Equal(info.Platforms, []string{"kw"}) {
			t.Errorf("%s: %v %v", expr, info, err)
		}
	}
}
