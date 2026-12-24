package contract

// 桌面引擎和 MyGo 的双向通道。端口及凭据只在本机进程之间传递。
type EngineEndpoint struct {
	Port      int     `json:"port"`
	Token     *string `json:"token"`
	LogOffset *int64  `json:"logOffset"`
	Version   string  `json:"version"`
	PID       int64   `json:"pid"`
}

const (
	EngineFile           = "engine.json"
	EngineDevPort        = 47821
	CatalogHeader        = "X-Muses-Catalog"
	CatalogPath          = "/catalog"
	CatalogTokenBytes    = 32
	CatalogInputLimit    = 16 << 20
	CatalogResponseLimit = 32 << 20
	CatalogReadMillis    = 17000
	CatalogConnectMillis = 1000
)
