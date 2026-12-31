package metadata

import (
	"errors"
	"os"
	"sort"
	"strings"
)

type ScriptResource struct {
	ID   string `json:"id"`
	File string `json:"file"`
	URL  string `json:"url"`
}

// 两端共用同一份清单。资源只能取自清单所在目录，旧版桌面清单允许省略来源网址。
func ScriptManifest(raw string) ([]ScriptResource, error) {
	entries := []ScriptResource{}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimPrefix(raw, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 || len(fields) > 3 || !scriptID(fields[0]) || !scriptID(fields[1]) || seen[fields[0]] {
			return nil, errors.New("内置音源清单格式错误")
		}
		entry := ScriptResource{ID: fields[0], File: fields[1]}
		if len(fields) == 3 {
			entry.URL = fields[2]
		}
		entries = append(entries, entry)
		seen[entry.ID] = true
	}
	return entries, nil
}

// 只在有新内置项时扫描已有脚本去重。删除后保留的标记阻止重复安装。
func installBundles(root *os.Root, bundles []scriptFile) error {
	var known map[string]bool
	for _, f := range bundles {
		if !scriptID(f.ID) {
			return errors.New("音源编号无效")
		}
		marker := f.ID + ".bundled"
		if present(root, marker) {
			// 旧标记只有数字 1，迁移时以随包原文为准，不能把用户编辑误认为官方版本。
			if b, err := root.ReadFile(marker); err == nil && string(b) == "1" {
				if err := atomicText(root, marker, fingerprint(f.Source)); err != nil {
					return err
				}
			}
			continue
		}
		if known == nil {
			files, err := os.ReadDir(root.Name())
			if err != nil {
				return err
			}
			known = map[string]bool{}
			for _, e := range files {
				if !strings.HasSuffix(e.Name(), ".js") || !e.Type().IsRegular() {
					continue
				}
				if b, err := root.ReadFile(e.Name()); err == nil {
					known[fingerprint(string(b))] = true
				}
			}
		}
		hash := fingerprint(f.Source)
		if !known[hash] && !present(root, f.ID+".js") {
			f.Enabled = true
			if err := f.save(root); err != nil {
				return err
			}
			known[hash] = true
		}
		if err := atomicText(root, marker, hash); err != nil {
			return err
		}
	}
	return nil
}

type ScriptProgram struct {
	ID        string  `json:"id"`
	Source    string  `json:"source"`
	SourceURL *string `json:"sourceUrl,omitempty"`
}

// 先按标记排除禁用项，再按导入顺序读取源码。运行时无需解析元信息和来源文件。
func activeScripts(root *os.Root, includeBuiltins bool) ([]ScriptProgram, error) {
	files, err := os.ReadDir(root.Name())
	if err != nil {
		return nil, err
	}
	var sorted []os.FileInfo
	for _, e := range files {
		id, ok := strings.CutSuffix(e.Name(), ".js")
		if !ok || !scriptID(id) || present(root, id+".disabled") || !includeBuiltins && present(root, id+".bundled") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			sorted = append(sorted, info)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ModTime().UnixMilli() < sorted[j].ModTime().UnixMilli() })
	programs := make([]ScriptProgram, 0, len(sorted))
	for _, info := range sorted {
		if b, err := root.ReadFile(info.Name()); err == nil {
			programs = append(programs, ScriptProgram{ID: strings.TrimSuffix(info.Name(), ".js"), Source: string(b)})
		}
	}
	return programs, nil
}

// 桌面端直接读取运行时脚本，避免在同一进程里往返序列化整套脚本。
func ActiveScripts(dir string, includeBuiltins bool, bundles []ScriptProgram) ([]ScriptProgram, error) {
	r := storeRequest{Directory: dir, Cmd: "active", IncludeBuiltins: includeBuiltins}
	for _, p := range bundles {
		r.Bundles = append(r.Bundles, scriptFile{ID: p.ID, Source: p.Source, SourceURL: p.SourceURL})
	}
	value, err := r.run()
	if err != nil {
		return nil, err
	}
	return value.([]ScriptProgram), nil
}
