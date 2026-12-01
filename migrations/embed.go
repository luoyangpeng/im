// Package migrations 内嵌 MySQL 数据库版本化 SQL 迁移脚本（由 pressly/goose 解析执行）。
package migrations

import "embed"

// FS 包含按版本号顺序命名的 SQL 迁移文件。
//
//go:embed *.sql
var FS embed.FS
