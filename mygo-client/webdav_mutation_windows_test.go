package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestWebDavMutationRollback(t *testing.T) {
	db, _ := testRoomLibrary(t)
	ctx := t.Context()
	var old davRecord
	err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		var err error
		old, err = readDavRecord(ctx, tx, "w")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fail := range []string{"prepare", "write", "save", "stale", "cancel", "success"} {
		t.Run(fail, func(t *testing.T) {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			var steps []string
			var sequence string
			original := old
			if fail == "stale" {
				original.Updated++
			}
			credential := func(c context.Context, action, id, token, pw string) error {
				if sequence == "" {
					sequence = token
				}
				if token == "" || sequence != token || id != "w" || (pw != "" && action != "save") {
					t.Fatal("凭据操作未隔离")
				}
				steps = append(steps, action)
				if fail == action {
					return errors.New("模拟系统存储失败")
				}
				if fail == "cancel" && action == "save" {
					cancel()
					return c.Err()
				}
				return c.Err()
			}
			err := changeDavSource(ctx, original, old, "new", credential, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, "UPDATE sources SET name='变更后' WHERE id='w'"); err != nil {
					return err
				}
				if fail == "write" {
					return errors.New("模拟写入失败")
				}
				return nil
			})
			var name string
			if e := db.QueryRow("SELECT name FROM sources WHERE id='w'").Scan(&name); e != nil {
				t.Fatal(e)
			}
			expected := map[string]string{"prepare": "prepare", "write": "prepare,rollback", "stale": "prepare,rollback", "save": "prepare,save,rollback", "cancel": "prepare,save,rollback", "success": "prepare,save,commit"}
			if strings.Join(steps, ",") != expected[fail] || (err == nil) != (fail == "success") || (name == "变更后") != (fail == "success") {
				t.Fatal(steps, err, name)
			}
		})
	}
}

func TestWebDavSaveChecksAllFolders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/denied" {
			http.Error(w, "", 403)
			return
		}
		fmt.Fprint(w, "<multistatus/>")
	}))
	defer srv.Close()
	args := map[string]any{"name": "本地", "url": srv.URL, "username": "demo", "password": "mock", "paths": []string{"/a", "/denied"}}
	if err := saveDavSource(t.Context(), args); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatal(err)
	}
}

func TestWebDavLegacyFolderIdentity(t *testing.T) {
	roots := []string{"/音乐/甲", "/A+B"}
	if encodeDavRoots(roots[:1]) != roots[0] || !reflect.DeepEqual(decodeWebDavSourcePaths(encodeDavRoots(roots)), roots) {
		t.Fatal(roots)
	}
	items := parseDavEntries(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/A+B%23%25.flac</D:href></D:response>
 <response><href>中文&amp;目录/</href><propstat><collection xmlns="DAV:"/></propstat><propstat><status>HTTP/1.1 404 Not Found</status></propstat></response></D:multistatus>`, "https://example.test/dav/")
	if len(items) != 2 || items[0].Name != "A+B#%.flac" || items[0].LegacyURL != "https://example.test/dav/A B#%.flac" || !items[1].IsDirectory || items[1].Name != "中文&目录" {
		t.Fatal(items)
	}
}

// 隔离的真实桌面宿主负责系统凭据，测试服务器只在本机接收虚构账号。
func checkEngineDavSource(t *testing.T, ctx context.Context) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pw, ok := r.BasicAuth()
		if !ok || user != "demo" || pw != "fixture" || r.Method != "PROPFIND" {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(207)
		fmt.Fprint(w, "<multistatus/>")
	}))
	defer srv.Close()
	args := map[string]any{"name": "模拟音源", "url": srv.URL, "username": "demo", "password": "fixture", "paths": []string{"/A", "/B"}}
	if err := saveDavSource(ctx, args); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := withLibrary(ctx, false, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT id FROM sources WHERE url=?", srv.URL).Scan(&id)
	}); err != nil {
		t.Fatal(err)
	}
	args["id"], args["password"], args["username"] = id, "", "wrong"
	if err := saveDavSource(ctx, args); err == nil {
		t.Fatal("账号改变仍沿用了旧密码")
	}
	args["username"], args["name"] = "demo", "改名"
	if err := saveDavSource(ctx, args); err != nil {
		t.Fatal(err)
	}
	current, err := loadWebDavSettings(ctx, id)
	if err != nil || current.Name != "改名" || !reflect.DeepEqual(current.Paths, []string{"/A", "/B"}) {
		t.Fatal(current, err)
	}
	if _, _, err := removeDesktopSource(ctx, id, "WEBDAV"); err != nil {
		t.Fatal(err)
	}
	if _, err := loadWebDavSettings(ctx, id); err == nil {
		t.Fatal("音源未删除")
	}
	if _, err := sourcePassword(id); err == nil {
		t.Fatal("音源密码未清理")
	}
}
