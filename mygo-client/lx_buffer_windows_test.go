package main

import (
	"context"
	"muses/mygo-client/internal/contract"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const lxBufferScript = `/**
 * @name 本地测试
 * @version 2
 */
(async()=>{
 const {buffer:b,zlib:z}=lx.utils;
 const all=Array.from({length:256},(_,i)=>String.fromCharCode(i)).join("");
 if(b.bufToString(b.from(b.bufToString(all,"base64"),"base64"),"latin1")!==all) throw Error("二进制往返失败");
 if(b.bufToString(b.from("中文🎵"))!=="中文🎵") throw Error("文本往返失败");
 const data=b.from("006b77ff","hex");
 const restored=await z.inflate(await z.deflate(data));
 if(b.bufToString(restored,"hex")!=="006b77ff") throw Error("压缩往返失败");
 const key=b.bufToString(restored.slice(1,3),"utf8");
 await lx.send("inited",{sources:{[key]:{actions:["musicUrl"],qualitys:["320k"]}}});
})();`

func TestLxBufferWithoutEngine(t *testing.T) {
	testRoomLibrary(t)
	withoutEngine(t)
	if err := os.Remove(filepath.Join(os.Getenv("LOCALAPPDATA"), "Muses", contract.EngineFile)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { catalogDispatch(context.Background(), []byte(`{"op":"sourceManager","cmd":"reset"}`), nil) })
	draft, err := validateLxScript(t.Context(), lxBufferScript, "", "")
	if err != nil || draft.Token == "" || !slices.Equal(draft.Platforms, []string{"kw"}) {
		t.Fatal(draft, err)
	}
	var result lxChangeResult
	if err = changeLxScript(t.Context(), "/sources/lx-import", map[string]any{"token": draft.Token, "name": draft.Name}, &result); err != nil {
		t.Fatal(err)
	}
	scripts, err := loadLxScripts(t.Context())
	if err != nil || len(scripts) != 1 || scripts[0].LoadError != "" || !slices.Equal(scripts[0].Platforms, []string{"kw"}) || !slices.Equal(scripts[0].QualityKeys, []string{"320k"}) {
		t.Fatal(scripts, err)
	}
}

func TestLxBufferConversions(t *testing.T) {
	for _, expr := range []string{
		`b.bufToString(b.from("中文🎵"))==="中文🎵"`,
		`b.bufToString(b.from("AP+A","base64"),"hex")==="00ff80"`,
		`b.bufToString(b.from("00ff80","HEX"),"base64")==="AP+A"`,
		`b.bufToString(b.from("AA","base64"),"binary")==="\x00"`,
		`b.bufToString(b.from("ÿ中","latin1"),"hex")==="ff3f"`,
		`b.bufToString(b.from("","utf8"),"hex")===""`,
		`b.bufToString(b.from(Array.from({length:256},(_,i)=>String.fromCharCode(i)).join(""),"binary"),"latin1").length===256`,
		`(await z.inflate(await z.deflate("")))===""`,
		`(await z.inflate(null))===null`,
		`await fails(()=>z.inflate("损坏"))`,
		`await fails(()=>b.from("%%","base64"))`,
	} {
		source := `(async()=>{const {buffer:b,zlib:z}=lx.utils; const fails=async f=>{try{await f();return false}catch(e){return true}};
 if(` + expr + `) lx.send("inited",{sources:{tx:{}}});})();`
		info, err := inspectLxScript(t.Context(), source)
		if err != nil || info == nil || !slices.Equal(info.Platforms, []string{"tx"}) {
			t.Errorf("%s: %v %v", expr, info, err)
		}
	}
}
