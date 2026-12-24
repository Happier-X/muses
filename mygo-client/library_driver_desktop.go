//go:build !android

package main

import _ "modernc.org/sqlite"

const (
	libraryDriver      = "sqlite"
	libraryTimeout     = "&_pragma=busy_timeout(3000)"
	libraryForeignKeys = "&_pragma=foreign_keys(1)"
)
