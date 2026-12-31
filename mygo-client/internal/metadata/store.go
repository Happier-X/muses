package metadata

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

var scriptLock sync.Mutex

type scriptFile struct {
	ID, Source string
	SourceURL  *string
	Enabled    bool
}
type storeRequest struct {
	scriptFile
	Directory, Cmd               string
	Index                        map[string]string
	Step                         *updateProgress
	Now                          int64
	Raw                          string
	StatusCode                   int
	Bundles                      []scriptFile
	IncludeBuiltins              bool
	Baseline                     string
	Selection, Original, Entries object
}

// 客户端只允许操作固定的脚本目录，测试宿主单独提供临时目录。
func Scripts(data []byte, base string) []byte {
	var r storeRequest
	fail := func() []byte { return []byte(`{"error":"音源脚本读写失败"}`) }
	if json.Unmarshal(data, &r) != nil || !filepath.IsAbs(base) || filepath.Clean(r.Directory) != filepath.Clean(base) {
		return fail()
	}
	r.Directory = base
	result, err := r.run()
	if err != nil {
		return fail()
	}
	b, _ := json.Marshal(object{"value": result})
	return b
}

func (r storeRequest) run() (any, error) {
	scriptLock.Lock()
	defer scriptLock.Unlock()
	if err := os.MkdirAll(r.Directory, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(r.Directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return r.apply(root)
}
func scriptID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\:\x00") && filepath.IsLocal(id)
}
func present(root *os.Root, name string) bool { _, err := root.Lstat(name); return err == nil }
func erase(root *os.Root, name string) error {
	err := root.Remove(name)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
func atomicText(root *os.Root, name, text string) error {
	tmp := fmt.Sprintf(".lx-%d.tmp", time.Now().UnixNano())
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
func (f scriptFile) toggle(root *os.Root) error {
	if f.Enabled {
		return erase(root, f.ID+".disabled")
	}
	return atomicText(root, f.ID+".disabled", "")
}
func (f scriptFile) save(root *os.Root) error {
	if err := atomicText(root, f.ID+".js", f.Source); err != nil {
		return err
	}
	if err := f.toggle(root); err != nil {
		return err
	}
	if f.SourceURL == nil {
		return nil
	}
	if strings.TrimSpace(*f.SourceURL) == "" {
		return erase(root, f.ID+".url")
	}
	return atomicText(root, f.ID+".url", *f.SourceURL)
}
func storedScript(root *os.Root, id string) object {
	stat, err := root.Lstat(id + ".js")
	if err != nil || !stat.Mode().IsRegular() {
		return nil
	}
	b, err := root.ReadFile(id + ".js")
	if err != nil {
		return nil
	}
	source := string(b)
	meta := LXMeta(source)
	row := object{"id": id, "name": first(meta["name"], id), "meta": meta, "enabled": !present(root, id+".disabled"), "source": source, "importedAt": stat.ModTime().UnixMilli(), "isBuiltin": present(root, id+".bundled")}
	if u, err := root.ReadFile(id + ".url"); err == nil {
		row["sourceUrl"] = string(u)
	}
	return row
}
func fingerprint(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func (r storeRequest) apply(root *os.Root) (any, error) {
	invalid := errors.New("无效的音源脚本操作")
	if len(r.Bundles) != 0 && (r.Cmd == "prepare" || r.Cmd == "active" || r.Cmd == "list") {
		if err := installBundles(root, r.Bundles); err != nil {
			return nil, err
		}
	}
	switch r.Cmd {
	case "prepare":
		index := map[string]string{}
		for _, f := range r.Bundles {
			if key := scriptIdentity(f.Source); key != "" {
				index[key] = f.ID
			}
		}
		return index, nil
	case "poll":
		return r.pollUpdate(root)
	case "sync":
		return r.sync(root)
	case "active":
		return activeScripts(root, r.IncludeBuiltins)
	case "list", "ids":
		entries, err := os.ReadDir(root.Name())
		if err != nil {
			return nil, err
		}
		ids := []any{}
		items := []object{}
		for _, e := range entries {
			if r.Cmd == "ids" {
				if id, ok := strings.CutSuffix(e.Name(), ".bundled"); ok {
					ids = append(ids, id)
				}
				continue
			}
			id, ok := strings.CutSuffix(e.Name(), ".js")
			if !ok || !scriptID(id) || !e.Type().IsRegular() {
				continue
			}
			if file := storedScript(root, id); file != nil {
				items = append(items, file)
			}
		}
		if r.Cmd == "ids" {
			for _, f := range r.Bundles {
				if !scriptID(f.ID) {
					return nil, invalid
				}
				ids = uniq(ids, f.ID)
			}
			return ids, nil
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i]["importedAt"].(int64) < items[j]["importedAt"].(int64) })
		return items, nil
	}
	if !scriptID(r.ID) {
		return nil, invalid
	}
	exists := present(root, r.ID+".js")
	switch r.Cmd {
	case "save":
		if err := r.save(root); err != nil {
			return nil, err
		}
		return storedScript(root, r.ID), nil
	case "toggle":
		if !exists {
			return false, nil
		}
		return true, r.toggle(root)
	case "delete":
		for _, ext := range []string{".js", ".disabled", ".url"} {
			if err := erase(root, r.ID+ext); err != nil {
				return nil, err
			}
		}
		return exists, nil
	case "get":
		return storedScript(root, r.ID), nil
	}
	return nil, invalid
}

// 读旧值、检查内置标记和写入必须在同一个脚本锁内，避免同步覆盖用户刚刚替换的脚本。
func (r storeRequest) sync(root *os.Root) (any, error) {
	ids := []any{}
	for id := range r.Entries {
		ids = append(ids, id)
	}
	var builtin any
	if r.Selection["sources"] == true {
		r.Cmd = "ids"
		var err error
		builtin, err = r.apply(root)
		if err != nil {
			return nil, err
		}
	}
	plan, ok := syncPlan(object{"cmd": "apply", "baseline": r.Baseline, "selection": r.Selection, "scripts": ids, "builtins": builtin}).(object)
	if !ok {
		return nil, errors.New("同步数据无效")
	}
	selected, _ := plan["scripts"].([]string)
	for _, id := range selected {
		if !scriptID(id) {
			return nil, errors.New("脚本编号无效")
		}
		var current any
		if row := storedScript(root, id); row != nil {
			current = object{"id": id, "enabled": row["enabled"], "source": row["source"], "sourceUrl": row["sourceUrl"]}
		}
		if !reflect.DeepEqual(current, r.Original[id]) {
			continue
		}
		item := obj(r.Entries, id)
		if item == nil {
			return nil, errors.New("脚本缺失")
		}
		f := as[scriptFile](item)
		f.ID = id
		if err := withScriptBackup(root, id, func() error { return f.save(root) }); err != nil {
			return nil, err
		}
	}
	return plan, nil
}
