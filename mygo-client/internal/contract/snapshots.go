package contract

// 快照协议同时用于文件转换和分段合并。数组内的记录可拆分，顶层版本和日志编号保持不变。
var Snapshots = []struct{ Stage, Rows, Param, Model string }{
	{"journal", "entries", "journal", "RollbackJournal"},
	{"queue", "items", "snapshot", "ScrapeQueueSnapshot"},
	{"history", "entries", "snapshot", "ScrapeHistorySnapshot"},
}

const SnapshotLimit = CatalogInputLimit / 2
const BindingError = "__incompatible_binding__"
