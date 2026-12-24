package main

import _ "github.com/mattn/go-sqlite3"

// Android 通过 NDK 的系统接口访问文件，避免桌面驱动直接发起被系统禁止的文件查询。
const (
	libraryDriver      = "sqlite3"
	libraryTimeout     = "&_busy_timeout=3000"
	libraryForeignKeys = "&_foreign_keys=on"
)
