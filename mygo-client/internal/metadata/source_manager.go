package metadata

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"muses/mygo-client/internal/contract"
)

// 只有宿主确定的脚本目录可以写入。脚本变更与曲库更新共用脚本锁。
type SourceStore interface {
	ReadSource(id string) (*contract.Source, error)
	WriteSource(id string, source *contract.Source) error
}
type importDraft struct {
	root, token, id, name, script string
	url                           *string
	before                        object
	deadline                      time.Time
}
type SourceManager struct{ draft *importDraft }

func scriptToken() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (s *SourceManager) Handle(data []byte, base string, db SourceStore) []byte {
	scriptLock.Lock()
	defer scriptLock.Unlock()
	result, err := s.edit(data, base, db)
	if err != nil {
		result = object{"error": err.Error()}
	}
	raw, _ := json.Marshal(result)
	return raw
}
func (s *SourceManager) edit(data []byte, base string, db SourceStore) (object, error) {
	var q struct {
		Cmd, ID, Token, Name, Script string
		URL                          *string
		Platforms                    []string
		Enabled                      bool
	}
	if json.Unmarshal(data, &q) != nil || !filepath.IsAbs(base) {
		return nil, errors.New("无效的音源请求")
	}
	if q.Cmd == "reset" || q.Cmd == "stage" {
		s.draft = nil
		if q.Cmd == "reset" {
			return object{}, nil
		}
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	d := s.draft
	pending := ""
	if d != nil && d.root == base {
		pending = d.id
	}
	if q.Cmd == "save" {
		if d == nil || d.root != base || q.Token != d.token || time.Now().After(d.deadline) {
			return nil, errors.New("脚本校验已失效，请重新校验")
		}
		q.ID = d.id
	}
	id := q.ID
	var current object
	var old *contract.Source
	if id != "" {
		if scriptID(id) {
			current = storedScript(root, id)
		}
		if current == nil || current["isBuiltin"] == true {
			return nil, errors.New("找不到自定义在线音源")
		}
		old, err = db.ReadSource(id)
		if err != nil {
			return nil, err
		}
	} else if q.Cmd != "stage" && q.Cmd != "save" {
		return nil, errors.New("缺少音源编号")
	}
	previous := as[object](old)
	switch q.Cmd {
	case "stage":
		if problem := sourcePlan(object{"cmd": "validate", "blank": strings.TrimSpace(q.Script) == "", "size": len(q.Script)}); problem != nil {
			return nil, errors.New(problem.(string))
		}
		name := val(current, "name")
		if old != nil {
			name = old.Name
		}
		token := scriptToken()
		plan := sourcePlan(object{"cmd": "stage", "name": q.Name, "previous": name, "platforms": as[[]any](q.Platforms), "token": token}).(object)
		if plan["error"] == nil {
			s.draft = &importDraft{base, token, id, val(plan, "name"), q.Script, q.URL, current, time.Now().Add(time.Duration(integer(plan["ttlSeconds"])) * time.Second)}
			delete(plan, "ttlSeconds")
		}
		return plan, nil
	case "toggle":
		f := scriptFile{ID: id, Enabled: q.Enabled}
		if err = f.toggle(root); err != nil {
			return nil, err
		}
		return sourcePlan(object{"cmd": "toggle", "saved": true, "enabled": q.Enabled, "current": !present(root, id+".disabled")}).(object), nil
	case "remove":
		plan := sourcePlan(object{"cmd": "remove", "id": id, "pending": pending, "source": previous, "name": current["name"]}).(object)
		err = withScriptBackup(root, id, func() error {
			if _, e := (storeRequest{Cmd: "delete", scriptFile: scriptFile{ID: id}}).apply(root); e != nil {
				return e
			}
			if plan["remove"] == true {
				return db.WriteSource(id, nil)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if plan["clear"] == true {
			s.draft = nil
		}
		return object{"message": plan["message"]}, nil
	case "rename", "save":
		create := id == ""
		if create {
			id = scriptToken()
		}
		fields := object{"cmd": q.Cmd, "id": id, "name": q.Name, "now": time.Now().UnixMilli(), "old": previous, "pending": pending, "new": create}
		if q.Cmd == "save" {
			fields["default"] = d.name
			fields["changed"] = current["source"] != d.script || current["sourceUrl"] != as[any](d.url)
			fields["enabled"] = current["enabled"]
			fields["conflict"] = current["source"] != d.before["source"] || current["sourceUrl"] != d.before["sourceUrl"]
		}
		plan := sourcePlan(fields).(object)
		if plan["error"] != nil {
			return plan, nil
		}
		src := as[contract.Source](plan["source"])
		if plan["write"] == true {
			err = withScriptBackup(root, id, func() error {
				f := scriptFile{ID: id, Source: d.script, SourceURL: d.url, Enabled: plan["enabled"] == true}
				if e := f.save(root); e != nil {
					return e
				}
				return db.WriteSource(id, &src)
			})
		} else {
			err = db.WriteSource(id, &src)
		}
		if err != nil {
			return nil, err
		}
		if q.Cmd == "save" || plan["clear"] == true {
			s.draft = nil
		}
		return object{"message": plan["message"]}, nil
	}
	return nil, errors.New("未知音源操作")
}

// 文件系统与 SQLite 不能共用一个事务。任一写入失败都恢复修改前的三个文件，包括原先不存在的状态。
func withScriptBackup(root *os.Root, id string, mutate func() error) error {
	files := map[string][]byte{}
	for _, ext := range []string{".js", ".disabled", ".url"} {
		name := id + ext
		data, err := root.ReadFile(name)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		files[name] = data
	}
	err := mutate()
	if err == nil {
		return nil
	}
	for name, b := range files {
		if b == nil {
			err = errors.Join(err, erase(root, name))
		} else {
			err = errors.Join(err, atomicText(root, name, string(b)))
		}
	}
	return err
}
