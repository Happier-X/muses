package contract

type OnlineTextNeedQuery struct {
	Title            *string      `json:"title"`
	Artist           *string      `json:"artist" fallback:"null"`
	Album            *string      `json:"album" fallback:"null"`
	Path             *string      `json:"path" fallback:"null"`
	UserEditedFields []string     `json:"userEditedFields" fallback:"empty"`
	MetaSources      *MetaSources `json:"metaSources" fallback:"null"`
	DurationSec      *float64     `json:"durationSec" fallback:"null"`
}

type TextMetaMergeInput struct {
	Title            string   `json:"title"`
	Path             *string  `json:"path" fallback:"null"`
	Artist           *string  `json:"artist" fallback:"null"`
	Album            *string  `json:"album" fallback:"null"`
	UserEditedFields []string `json:"userEditedFields" fallback:"empty"`
}

// * 合并结果：next 为合并后的新值；changed 标记是否有实际变化。  （util.ts mergeTextMetaFillEmpty 返回 { next, changed }）
type TextMetaMergeOutcome struct {
	Next    TextMetaMergeInput `json:"next"`
	Changed bool               `json:"changed"`
}
