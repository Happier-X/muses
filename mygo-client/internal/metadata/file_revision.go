package metadata

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func fileRevision(m object) any {
	path := val(m, "file")
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return nil
	}
	digest, err := audioDigest(f, nil)
	if err != nil {
		return nil
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil
	}
	if m["cmd"] == "copy" {
		expected := val(m, "expected")
		return digest == expected[strings.LastIndexByte(expected, '\n')+1:]
	}
	return fmt.Sprintf("%s\n%d\n%d\n%s", path, before.Size(), before.ModTime().UnixMilli(), digest)
}

var coverStoreLock sync.Mutex

// 快照存储以内容摘要命名。新文件确认落盘后再替换损坏的同名文件。
func coverStore(m object) any {
	coverStoreLock.Lock()
	defer coverStoreLock.Unlock()
	root, e := os.OpenRoot(val(m, "directory"))
	if e != nil {
		return object{"error": "无法打开封面快照目录"}
	}
	defer root.Close()
	tmp := val(m, "temporary")
	if !strings.HasPrefix(tmp, "snapshot-") || !strings.HasSuffix(tmp, ".tmp") || filepath.Base(tmp) != tmp {
		return nil
	}
	f, e := root.Open(tmp)
	if e != nil {
		return nil
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, 20<<20+1))
	f.Close()
	if e != nil || n == 0 || n > 20<<20 {
		return object{"error": "主封面快照超出大小上限"}
	}
	id := fmt.Sprintf("%x", h.Sum(nil))
	if old, err := root.Open(id); err == nil {
		digest, e := audioDigest(io.LimitReader(old, 20<<20+1), nil)
		old.Close()
		if e == nil && digest == id {
			return object{"id": id}
		}
	}
	d, e := root.Open(".")
	if e != nil {
		return nil
	}
	rows, e := d.ReadDir(-1)
	d.Close()
	if e != nil {
		return nil
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Name(), "snapshot-") {
			continue
		}
		info, err := r.Info()
		if err != nil {
			return nil
		}
		n += info.Size()
	}
	if n > longValue(m["limit"]) {
		return object{"error": "封面快照空间已满"}
	}
	if root.Rename(tmp, id) != nil {
		return object{"error": "保存主封面快照失败"}
	}
	return object{"id": id}
}
