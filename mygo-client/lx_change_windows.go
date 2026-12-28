package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
	"muses/mygo-client/internal/contract"
)

// 已启动的引擎负责刷新脚本实例和通知曲库。只有无握手或连接明确被拒绝，
// 才能确定写请求没有送达。超时、认证失败等情况不能重放。
func changeLxScript(ctx context.Context, path string, body map[string]any, out *lxChangeResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := readEndpoint()
	if err == nil {
		err = e.request(ctx, local, path, body, out)
		if !errors.Is(err, windows.WSAECONNREFUSED) {
			return err
		}
	} else if !errors.Is(err, errEngineNotStarted) {
		return err
	}

	// 与本机启动流程互斥，防止引擎在文件与曲库写入之间读取半份状态。
	engineMu.Lock()
	defer engineMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	now, err := readEndpoint()
	if err == nil {
		if e.Token == nil || now.Port != e.Port || *now.Token != *e.Token {
			return errors.New("引擎已重新连接，请重试")
		}
	} else if !errors.Is(err, errEngineNotStarted) {
		return err
	}
	return changeStoredLxScript(ctx, path, body, out)
}

type lxRemovalStore struct {
	hostSourceStore
	ids []string
}

// 从音源总表删除时，曲库和歌曲在同一事务中清理；失败时由脚本管理器恢复文件。
func (s *lxRemovalStore) WriteSource(id string, src *contract.Source) error {
	if src != nil {
		return errors.New("删除音源时不能写入新记录")
	}
	ids, err := removeSourceAndSongs(s.ctx, id, "ONLINE")
	s.ids = ids
	return err
}

func changeStoredLxScript(ctx context.Context, path string, body map[string]any, out *lxChangeResult) error {
	var cmd string
	switch path {
	case "/sources/lx-import":
		cmd = "save"
	case "/sources/lx-rename":
		cmd = "rename"
	case "/sources/lx-delete":
		cmd = "remove"
	case "/sources/lx-enabled":
		cmd = "toggle"
	default:
		return errors.New("未知音源操作")
	}
	data, err := json.Marshal(map[string]any{"cmd": cmd, "id": body["id"], "token": body["token"], "name": body["name"], "enabled": body["enabled"]})
	if err != nil {
		return err
	}
	base := filepath.Join(appDataDirectory(), "lxscripts")
	store := hostSourceStore{ctx, hostDatabasePath()}
	var reply struct{ Message, Error string }
	var raw []byte
	var ids []string
	if cmd == "remove" && body["cleanup"] == true {
		removal := &lxRemovalStore{hostSourceStore: store}
		raw = sourceManager.Handle(data, base, removal)
		ids = removal.ids
	} else {
		raw = sourceManager.Handle(data, base, store)
	}
	if err = json.Unmarshal(raw, &reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	*out = lxChangeResult{Message: reply.Message, SongIDs: ids}
	return nil
}
