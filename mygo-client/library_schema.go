package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// go:embed 文件是 core/common/schemas 中 Room v9 导出的副本，测试会校验两者一致。
//
//go:embed library_schema.json
var roomSchemaJSON []byte

type roomSchemaIndex struct {
	CreateSQL string `json:"createSql"`
}

type roomSchemaEntity struct {
	TableName string            `json:"tableName"`
	CreateSQL string            `json:"createSql"`
	Indices   []roomSchemaIndex `json:"indices"`
}

type roomSchemaDatabase struct {
	Version      int                `json:"version"`
	IdentityHash string             `json:"identityHash"`
	Entities     []roomSchemaEntity `json:"entities"`
	SetupQueries []string           `json:"setupQueries"`
}

type roomSchema struct {
	Database roomSchemaDatabase `json:"database"`
}

var compiledRoomSchema = func() roomSchema {
	var schema roomSchema
	if err := json.Unmarshal(roomSchemaJSON, &schema); err != nil {
		panic(err)
	}
	if schema.Database.Version != 9 || schema.Database.IdentityHash == "" || len(schema.Database.Entities) == 0 {
		panic("Room 曲库结构导出不完整")
	}
	return schema
}()

// 两端使用相同的迁移序列，宿主直接读取随包资源，不从网络接收 SQL。
//
//go:embed room/muses-room-migrations.json
var migrationData []byte

type roomMigration struct {
	FromVersion int
	Statements  []string
}

var roomMigrations = func() []roomMigration {
	var steps []roomMigration
	if json.Unmarshal(migrationData, &steps) != nil || len(steps) != compiledRoomSchema.Database.Version-1 {
		panic("曲库升级链不完整")
	}
	for i, step := range steps {
		if step.FromVersion != i+1 || len(step.Statements) == 0 {
			panic("曲库迁移版本无效")
		}
	}
	return steps
}()

var librarySchemaLock sync.Mutex

func libraryURI(path, mode string) string {
	query := "mode=" + mode + libraryTimeout + libraryForeignKeys
	if mode == "rw" {
		query += "&_txlock=immediate"
	}
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery: query}).String()
}

func libraryDatabaseURI(path, mode string) string {
	query := "mode=" + mode + libraryTimeout
	if mode != "ro" {
		query += "&_txlock=immediate"
	}
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery: query}).String()
}

// ensureLibraryDatabase 在不依赖 Kotlin/Room 的情况下创建或升级 Go 管理的 muses.db。
func ensureLibraryDatabase(ctx context.Context, path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("曲库路径无效")
	}
	librarySchemaLock.Lock()
	defer librarySchemaLock.Unlock()

	if info, err := os.Stat(path); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else if info.IsDir() {
		return errors.New("曲库路径不是文件")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	db, err := sql.Open(libraryDriver, libraryDatabaseURI(path, "rwc"))
	if err != nil {
		return err
	}
	defer db.Close()

	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch {
	case version == 0:
		var tables int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&tables); err != nil {
			return err
		}
		if tables > 0 {
			return errors.New("曲库版本无法识别")
		}
		return createRoomDatabase(ctx, db)
	case version < compiledRoomSchema.Database.Version:
		return migrateRoomDatabase(ctx, db, version)
	case version > compiledRoomSchema.Database.Version:
		return fmt.Errorf("曲库版本 %d 高于当前支持的版本 %d", version, compiledRoomSchema.Database.Version)
	default:
		return validateRoomIdentity(ctx, db)
	}
}

func createRoomDatabase(ctx context.Context, db *sql.DB) error {
	schema := compiledRoomSchema.Database
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	exec := func(query string) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}
	for _, entity := range schema.Entities {
		if err := exec(strings.ReplaceAll(entity.CreateSQL, "${TABLE_NAME}", entity.TableName)); err != nil {
			return err
		}
		for _, index := range entity.Indices {
			if err := exec(strings.ReplaceAll(index.CreateSQL, "${TABLE_NAME}", entity.TableName)); err != nil {
				return err
			}
		}
	}
	for _, query := range schema.SetupQueries {
		if err := exec(query); err != nil {
			return err
		}
	}
	if err := exec(fmt.Sprintf("PRAGMA user_version = %d", schema.Version)); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateRoomDatabase(ctx context.Context, db *sql.DB, from int) error {
	schema := compiledRoomSchema.Database
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	exec := func(query string) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}
	for _, migration := range roomMigrations {
		if migration.FromVersion < from {
			continue
		}
		for _, statement := range migration.Statements {
			if err := exec(statement); err != nil {
				return err
			}
		}
	}
	if err := exec("CREATE TABLE IF NOT EXISTS room_master_table (id INTEGER PRIMARY KEY,identity_hash TEXT)"); err != nil {
		return err
	}
	if err := exec(fmt.Sprintf("INSERT OR REPLACE INTO room_master_table (id,identity_hash) VALUES(42, '%s')", schema.IdentityHash)); err != nil {
		return err
	}
	if err := exec(fmt.Sprintf("PRAGMA user_version = %d", schema.Version)); err != nil {
		return err
	}
	return tx.Commit()
}

func validateRoomIdentity(ctx context.Context, db *sql.DB) error {
	schema := compiledRoomSchema.Database
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != schema.Version {
		return errors.New("曲库版本不兼容，需要 Room v9")
	}
	var hash string
	if err := db.QueryRowContext(ctx, "SELECT identity_hash FROM room_master_table WHERE id=42").Scan(&hash); err != nil {
		return errors.New("曲库结构与 Room v9 不符")
	}
	if hash != schema.IdentityHash {
		return errors.New("曲库结构与 Room v9 不符")
	}
	return nil
}
