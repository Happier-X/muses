package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// 校验期间不持有数据库写锁。提交前再次核对旧地址、账号和版本。
var sourceChanges sync.Mutex
var davCredentials sync.RWMutex

type davRecord struct {
	ID, Name, URL, Username, Path string
	Updated                       int64
}

func readDavRecord(ctx context.Context, tx *sql.Tx, id string) (davRecord, error) {
	r := davRecord{ID: id}
	err := tx.QueryRowContext(ctx, "SELECT name,coalesce(url,''),coalesce(username,''),coalesce(path,''),updatedAt FROM sources WHERE id=? AND type='WEBDAV'", id).Scan(&r.Name, &r.URL, &r.Username, &r.Path, &r.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = errors.New("找不到 WebDAV 音源")
	}
	return r, err
}

func encodeDavRoots(roots []string) string {
	if len(roots) == 1 {
		return roots[0]
	}
	raw, _ := json.Marshal(roots)
	return webDavPathsPrefix + string(raw)
}

func saveDavSource(ctx context.Context, args map[string]any) error {
	if err := prepareWebDavSave(args); err != nil {
		return err
	}
	roots := args["paths"].([]string)
	next := davRecord{
		ID: stringArg(args, "id"), Name: stringArg(args, "name"), URL: stringArg(args, "url"),
		Username: strings.TrimSpace(stringArg(args, "username")), Path: encodeDavRoots(roots),
	}
	if next.Username == "" || strings.ContainsAny(next.Username, ":\r\n") {
		return errors.New("请输入有效的 WebDAV 用户名")
	}
	if !sourceChanges.TryLock() {
		return errors.New("正在更改其他音源，请稍后重试")
	}
	defer sourceChanges.Unlock()
	var old davRecord
	var err error
	if next.ID == "" {
		next.ID, err = randomLocalSourceID()
	} else {
		err = withLibrary(ctx, false, func(tx *sql.Tx) error {
			old, err = readDavRecord(ctx, tx, next.ID)
			return err
		})
	}
	if err != nil {
		return err
	}
	secret := stringArg(args, "password")
	if secret == "" && old.ID == "" {
		return errors.New("请输入 WebDAV 密码")
	}
	for _, root := range roots {
		if secret != "" {
			_, err = webDavList(ctx, buildWebDavURL(next.URL, root), next.Username, secret)
		} else {
			_, err = listSavedWebDav(ctx, webDavSettings{ID: next.ID, URL: next.URL, Username: next.Username}, root)
		}
		if err != nil {
			return err
		}
	}
	return changeDavSource(ctx, old, next, secret, platformDavCredential, func(tx *sql.Tx) error {
		now := time.Now().UnixMilli()
		if old.ID == "" {
			_, err := tx.ExecContext(ctx, "INSERT INTO sources(id,name,type,url,username,path,createdAt,updatedAt) VALUES(?,?,'WEBDAV',?,?,?,?,?)", next.ID, next.Name, next.URL, next.Username, next.Path, now, now)
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE sources SET name=?,url=?,username=?,path=?,updatedAt=? WHERE id=? AND type='WEBDAV'", next.Name, next.URL, next.Username, next.Path, max(now, old.Updated+1), next.ID)
		return err
	})
}

type credentialAction func(context.Context, string, string, string, string) error

func platformDavCredential(ctx context.Context, action, id, token, password string) error {
	return call(ctx, "/sources/webdav-credential", map[string]string{"action": action, "id": id, "token": token, "password": password}, &struct{}{})
}

// 密钥由系统保管。宿主仅在本次变更期间保留回滚副本，事务失败时按操作编号恢复。
func changeDavSource(ctx context.Context, old, next davRecord, secret string, credential credentialAction, write func(*sql.Tx) error) error {
	davCredentials.Lock()
	defer davCredentials.Unlock()
	token, err := randomLocalSourceID()
	if err != nil {
		return err
	}
	id := next.ID
	action := "save"
	if id == "" {
		id = old.ID
		action = "clear"
	}
	if err := credential(ctx, "prepare", id, token, ""); err != nil {
		return err
	}
	err = withLibrary(ctx, true, func(tx *sql.Tx) error {
		if old.ID != "" {
			current, err := readDavRecord(ctx, tx, id)
			if err != nil {
				return err
			}
			if current != old {
				return errors.New("音源配置已变化，请重新打开")
			}
		}
		if err := write(tx); err != nil {
			return err
		}
		if secret != "" || action == "clear" {
			return credential(ctx, action, id, token, secret)
		}
		return nil
	})
	done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err != nil {
		if rollback := credential(done, "rollback", id, token, ""); rollback != nil {
			return errors.Join(err, errors.New("未能确认凭据恢复，请检查音源密码"))
		}
		return err
	}
	if credential(done, "commit", id, token, "") != nil {
		return errors.New("音源变更已保存，凭据缓存刷新失败，请重启应用")
	}
	return nil
}
