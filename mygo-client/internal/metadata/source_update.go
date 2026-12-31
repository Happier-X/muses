package metadata

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

const updateStateName = "builtin-lx-update.json"

type updateState struct {
	Attempt int64 `json:"attempt"`
	Success int64 `json:"success"`
}

// 游标只保存短期进度和校验指纹，脚本正文不随每一步重复传输。
type updateProgress struct {
	updateState
	Next, URL, Version      string
	URLs                    []string
	Matched, Updated        int
	Failed                  bool
	ID, Expected, Candidate string
}

func (p *updateProgress) request(next, url string) object {
	p.Next, p.URL = next, url
	plan := object{"method": "GET", "timeout": 20000, "headers": map[string]string{"User-Agent": "Muses", "Accept": "application/vnd.github+json"}}
	return object{"url": url, "plan": plan, "cursor": p}
}

func (p *updateProgress) finish(root *os.Root, complete bool) (object, error) {
	completed := complete && p.Matched > 0
	ok := completed && !p.Failed
	status := "更新检查失败，保留现有音源，稍后自动重试"
	if ok {
		p.Success = p.Attempt
		status = fmt.Sprintf("已检查 %s，更新 %d 个音源 · 每周自动更新", p.Version, p.Updated)
	} else if completed {
		status = "部分音源更新失败，保留旧版，稍后自动重试"
	}
	data, err := json.Marshal(p.updateState)
	if err != nil {
		return nil, err
	}
	if err := atomicText(root, updateStateName, string(data)); err != nil {
		return nil, err
	}
	return object{"status": status, "ok": ok, "refresh": p.Updated > 0}, nil
}

func (r storeRequest) pollUpdate(root *os.Root) (object, error) {
	const base = "https://api.github.com/repos/guoyue2010/lxmusic-/contents"
	// 兼容原宿主存放在应用目录的记录，路径不由调用方传入。
	parent, err := os.OpenRoot(filepath.Dir(root.Name()))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	p := r.Step
	if p == nil {
		entries, err := os.ReadDir(root.Name())
		if err != nil {
			return nil, err
		}
		installed := false
		for _, e := range entries {
			if id, ok := strings.CutSuffix(e.Name(), ".bundled"); ok && scriptID(id) && present(root, id+".js") {
				installed = true
				break
			}
		}
		if !installed {
			return object{"wait": true}, nil
		}
		p = &updateProgress{}
		if data, err := parent.ReadFile(updateStateName); err == nil {
			var previous updateState
			if json.Unmarshal(data, &previous) == nil {
				p.updateState = previous
			}
		}
		const day = 86400000
		if p.Success > 0 && r.Now >= p.Success && r.Now-p.Success < 7*day {
			return object{"wait": true}, nil
		}
		if p.Attempt > p.Success && r.Now >= p.Attempt && r.Now-p.Attempt < day {
			return object{"wait": false}, nil
		}
		p.Attempt = r.Now
		first := p.request("directory", base)
		first["status"] = "正在检查内置音源更新…"
		return first, nil
	}
	if p.Next == "install" {
		if r.Raw == "" || fingerprint(r.Raw) != p.Candidate {
			p.Failed = true
		} else if err := p.install(root, r.Raw); err != nil {
			p.Failed = true
		}
		p.ID, p.Expected, p.Candidate = "", "", ""
	} else {
		failed := r.StatusCode != 200
		switch p.Next {
		case "directory", "scripts":
			var items []updateEntry
			if failed || json.Unmarshal([]byte(r.Raw), &items) != nil {
				return p.finish(parent, false)
			}
			if p.Next == "directory" {
				p.Version = latestDirectory(items)
				if p.Version == "" {
					return p.finish(parent, false)
				}
				return p.request("scripts", base+"/"+p.Version), nil
			}
			p.URLs = updateURLs(items)
		case "candidate":
			if failed || !validUpdateSize(r.Raw) {
				p.Failed = true
				break
			}
			id := r.Index[scriptIdentity(r.Raw)]
			if !scriptID(id) {
				break
			}
			current, ok := builtinFingerprint(root, id)
			if current == "" {
				break
			}
			p.Matched++
			script, valid := sanitizeBuiltin(id, r.Raw)
			if !valid {
				p.Failed = true
				break
			}
			hash := fingerprint(script)
			if !ok || current == hash {
				break
			}
			p.Next, p.ID, p.Expected, p.Candidate = "install", id, current, hash
			return object{"cursor": p, "script": script}, nil
		default:
			return nil, errors.New("音源更新步骤无效")
		}
	}
	if len(p.URLs) == 0 {
		return p.finish(parent, true)
	}
	url := p.URLs[0]
	p.URLs = p.URLs[1:]
	return p.request("candidate", url), nil
}

func validUpdateSize(raw string) bool {
	units := 0
	for _, r := range raw {
		units += utf16.RuneLen(r)
		if units > 1000000 {
			return false
		}
	}
	return units > 0
}

func builtinFingerprint(root *os.Root, id string) (string, bool) {
	if !scriptID(id) {
		return "", false
	}
	marker, err := root.ReadFile(id + ".bundled")
	if err != nil {
		return "", false
	}
	info, err := root.Lstat(id + ".js")
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	b, err := root.ReadFile(id + ".js")
	if err != nil {
		return "", false
	}
	hash := fingerprint(string(b))
	return hash, hash == string(marker)
}

// 引擎校验期间不持有脚本锁。提交前重查当前文件及内置标记，保留用户改动和开关。
func (p *updateProgress) install(root *os.Root, script string) error {
	if hash, ok := builtinFingerprint(root, p.ID); !ok || hash != p.Expected {
		return nil
	}
	f := scriptFile{ID: p.ID, Source: script, SourceURL: &p.URL, Enabled: !present(root, p.ID+".disabled")}
	err := withScriptBackup(root, p.ID, func() error {
		if err := f.save(root); err != nil {
			return err
		}
		return atomicText(root, p.ID+".bundled", p.Candidate)
	})
	if err == nil {
		p.Updated++
	}
	return err
}

func credentialPlan(m object) any {
	switch m["cmd"] {
	case "servers":
		ids := []int{}
		for i, v := range list(m, "sources") {
			if get(v, "type") == "WEBDAV" && str(v, "url") != "" {
				ids = append(ids, i)
			}
		}
		return ids
	case "read":
		return get(m, "server", "type") == "WEBDAV" && get(m, "server", "url") == m["url"] && get(m, "server", "username") == m["username"]
	case "change":
		m["cmd"] = "authorize"
		if dav(m) != true {
			return nil
		}
		switch m["operation"] {
		case "prepare":
			return "prepare"
		case "save":
			return "save"
		case "clear":
			return "clear"
		case "rollback":
			if m["applied"] == true {
				if m["hasOld"] == true {
					return "restore"
				}
				return "remove"
			}
			return "finish"
		case "commit":
			return "finish"
		}
	}
	return nil
}
