// Package migrate 封装基于 pressly/goose 的 MySQL 版本化 Schema 迁移能力，
// 供独立迁移命令行（cmd/migrate）与开发期可选启动自动迁移共用。
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"im/migrations"
)

// NewProvider 基于内嵌迁移脚本与 MySQL 表级分布式锁构造 goose Provider。
// 使用表锁避免多副本并发启动或重复触发迁移时产生 DDL 竞态。
func NewProvider(db *sql.DB, logger *slog.Logger) (*goose.Provider, error) {
	lockerOpts := []lock.TableLockerOption{}
	if logger != nil {
		lockerOpts = append(lockerOpts, lock.WithTableLogger(logger))
	}
	locker, err := lock.NewMySQLTableLocker(lockerOpts...)
	if err != nil {
		return nil, fmt.Errorf("create mysql table locker: %w", err)
	}

	opts := []goose.ProviderOption{
		goose.WithLocker(locker),
	}
	if logger != nil {
		opts = append(opts, goose.WithSlog(logger))
	}

	p, err := goose.NewProvider(goose.DialectMySQL, db, migrations.FS, opts...)
	if err != nil {
		return nil, fmt.Errorf("create goose provider: %w", err)
	}
	return p, nil
}

// Up 执行所有待应用的向上迁移，返回本次实际应用的迁移结果列表。
func Up(ctx context.Context, db *sql.DB, logger *slog.Logger) ([]*goose.MigrationResult, error) {
	p, err := NewProvider(db, logger)
	if err != nil {
		return nil, err
	}
	results, err := p.Up(ctx)
	if err != nil {
		return nil, fmt.Errorf("apply migrations up: %w", err)
	}
	return results, nil
}

// Down 回滚最近一次已应用的迁移。
func Down(ctx context.Context, db *sql.DB, logger *slog.Logger) (*goose.MigrationResult, error) {
	p, err := NewProvider(db, logger)
	if err != nil {
		return nil, err
	}
	res, err := p.Down(ctx)
	if err != nil {
		return nil, fmt.Errorf("rollback migration down: %w", err)
	}
	return res, nil
}

// Status 返回所有内嵌迁移脚本在目标数据库中的当前状态。
func Status(ctx context.Context, db *sql.DB, logger *slog.Logger) ([]*goose.MigrationStatus, error) {
	p, err := NewProvider(db, logger)
	if err != nil {
		return nil, err
	}
	statuses, err := p.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("query migration status: %w", err)
	}
	return statuses, nil
}

// Version 返回目标数据库当前已应用的最高迁移版本号。
func Version(ctx context.Context, db *sql.DB, logger *slog.Logger) (int64, error) {
	p, err := NewProvider(db, logger)
	if err != nil {
		return 0, err
	}
	ver, err := p.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("query db version: %w", err)
	}
	return ver, nil
}
