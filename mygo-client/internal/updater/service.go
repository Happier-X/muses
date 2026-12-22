// Package updater 管理 MyGo 更新，不依赖 UI 或平台安装器。
package updater

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

type Info struct {
	Version, Tag, AssetName, Notes, ReleasePage string
	SizeBytes                                   int64
	AutoUpdate, Background, Unverified          bool
}

type Progress struct {
	Tag, Phase, Message string
	Bytes, Total, Speed int64
}

type Config struct {
	Version, Directory, LegacySettings string
	AssetName                          func(string) string
	AllowAutomatic                     bool
}

type Service struct {
	config                Config
	client                *http.Client
	logger                *log.Logger
	mu                    sync.Mutex
	auto                  bool
	latest, ready         release
	progress              Progress
	cancel                context.CancelFunc
	automatic, installing bool
}

func New(config Config) (*Service, error) {
	if config.Directory == "" || config.AssetName == nil && validVersion(config.Version) {
		return nil, errors.New("更新配置不完整")
	}
	if err := os.MkdirAll(config.Directory, 0700); err != nil {
		return nil, err
	}
	s := &Service{config: config, client: updateClient(), logger: log.Default(), auto: true}
	data, err := os.ReadFile(s.preferencePath())
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &s.auto); err != nil {
			return nil, err
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	default:
		s.auto, err = legacyAutoUpdate(config.LegacySettings)
		if err != nil {
			return nil, err
		}
		if err := s.writePreference(s.auto); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Service) preferencePath() string {
	return filepath.Join(s.config.Directory, "auto-update.json")
}

func (s *Service) writePreference(enabled bool) error {
	file, err := os.CreateTemp(s.config.Directory, "auto-update-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(enabled)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), s.preferencePath())
}

func (s *Service) SetAuto(enabled bool) (Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writePreference(enabled); err != nil {
		return Info{}, err
	}
	s.auto = enabled
	if !enabled && s.automatic {
		if s.cancel != nil {
			s.cancel()
		}
		s.automatic = false
	}
	return s.info(), nil
}

func (s *Service) info() Info {
	r := s.latest
	return Info{Version: s.config.Version, Tag: r.Tag, AssetName: r.Name, Notes: r.Notes, ReleasePage: r.Page,
		SizeBytes: r.Size, AutoUpdate: s.auto, Unverified: r.Tag != "" && !r.verified()}
}

func (s *Service) Info() Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info()
}

func (s *Service) Check(ctx context.Context, startup bool) (Info, error) {
	if !validVersion(s.config.Version) {
		return s.Info(), nil
	}
	s.logger.Printf("检查应用更新，当前版本 %s", s.config.Version)
	r, err := s.fetch(ctx)
	if err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest = r
	info := s.info()
	if startup && s.auto && s.config.AllowAutomatic && r.verified() && r.Tag != "" {
		info.Background = s.start(r, true, false) == nil
	}
	return info, nil
}

func (s *Service) Download(action, tag string) (Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch action {
	case "status":
	case "cancel":
		if s.progress.Tag == tag && s.cancel != nil {
			s.cancel()
		}
	case "download", "redownload":
		if tag == "" || tag != s.latest.Tag {
			return Progress{}, errors.New("请重新检查更新")
		}
		if err := s.start(s.latest, false, action == "redownload"); err != nil {
			return Progress{}, err
		}
	default:
		return Progress{}, errors.New("不支持的更新操作")
	}
	return s.progress, nil
}

func (s *Service) start(r release, automatic, reset bool) error {
	if s.cancel != nil && s.progress.Tag == r.Tag && !reset {
		s.automatic = s.automatic && automatic
		return nil
	}
	if s.installing || s.cancel != nil {
		return errors.New("正在处理更新，请稍后重试")
	}
	if !r.verified() {
		return errors.New("正式发布缺少安装包校验信息")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.automatic = cancel, automatic
	s.ready = release{}
	s.progress = Progress{Tag: r.Tag, Phase: "downloading", Total: r.Size}
	go func() {
		err := s.download(ctx, r, reset, func(bytes, total, speed int64) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.progress.Bytes, s.progress.Total, s.progress.Speed = bytes, total, speed
		})
		defer cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cancel = nil
		s.progress.Speed = 0
		switch {
		case ctx.Err() != nil:
			s.progress.Phase = "cancelled"
		case err != nil:
			s.progress.Phase = "failed"
			s.logger.Printf("更新下载失败：%v", err)
		default:
			s.progress.Phase, s.ready = "ready", r
		}
	}()
	return nil
}

func (s *Service) Install(ctx context.Context, tag string, automatic bool, launch func(path, digest string) (string, error)) (Progress, error) {
	s.mu.Lock()
	r := s.ready
	if automatic && (!s.auto || !s.automatic || r != s.latest) {
		s.mu.Unlock()
		return Progress{}, nil
	}
	if s.installing || s.progress.Phase != "ready" || r.Tag == "" || (!automatic && r.Tag != tag) {
		s.mu.Unlock()
		if automatic {
			return Progress{}, nil
		}
		return Progress{}, errors.New("请先下载此版本的安装包")
	}
	s.installing = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.installing = false; s.mu.Unlock() }()
	path := s.path(r)
	if !verify(ctx, path, r) {
		return Progress{}, errors.New("安装包校验失败，请重新下载")
	}
	s.mu.Lock()
	if automatic && (!s.auto || !s.automatic || r != s.latest) {
		s.mu.Unlock()
		return Progress{}, nil
	}
	s.mu.Unlock()
	message, err := launch(path, r.Digest)
	if err != nil {
		return Progress{}, err
	}
	s.mu.Lock()
	s.automatic = false
	s.mu.Unlock()
	s.logger.Printf("更新安装执行器：%s", message)
	return Progress{Tag: r.Tag, Phase: "ready", Message: message}, nil
}
