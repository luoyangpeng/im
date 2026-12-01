// migrate 是自建 IM 服务的独立 MySQL Schema 迁移命令行工具。
// 生产环境建议关闭 im 主服务的 mysql.auto_migrate，并在发布前使用高权限 DDL 账号执行本工具。
// 用法：
//
//	migrate -config configs/config.yaml up
//	migrate -config configs/config.yaml down
//	migrate -config configs/config.yaml status
//	migrate -config configs/config.yaml version
//	migrate -dsn "root:pass@tcp(127.0.0.1:3306)/im?charset=utf8mb4&parseTime=true&loc=UTC" up
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"im/internal/config"
	applog "im/internal/pkg/log"
	"im/internal/pkg/migrate"
)

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "config file path")
	dsnFlag := flag.String("dsn", "", "override MySQL DSN directly (skips reading config file)")
	timeout := flag.Duration("timeout", 2*time.Minute, "migration execution timeout")
	flag.Parse()

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: migrate [-config path] [-dsn dsn] <up|down|status|version>")
		os.Exit(2)
	}
	action := flag.Arg(0)

	dsn := *dsnFlag
	logLevel := "info"
	if dsn == "" {
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
			os.Exit(1)
		}
		dsn = cfg.MySQL.DSN
		logLevel = cfg.Log.Level
	}
	logger := applog.New(logLevel)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		logger.Error("mysql open failed", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		logger.Error("mysql ping failed", "err", err)
		os.Exit(1)
	}

	switch action {
	case "up":
		results, err := migrate.Up(ctx, db, logger)
		if err != nil {
			logger.Error("migrate up failed", "err", err)
			os.Exit(1)
		}
		for _, r := range results {
			logger.Info("migration applied", "version", r.Source.Version, "path", r.Source.Path, "duration", r.Duration.String())
		}
		if len(results) == 0 {
			logger.Info("database schema is already up to date")
		}
	case "down":
		res, err := migrate.Down(ctx, db, logger)
		if err != nil {
			logger.Error("migrate down failed", "err", err)
			os.Exit(1)
		}
		if res != nil {
			logger.Info("migration rolled back", "version", res.Source.Version, "path", res.Source.Path, "duration", res.Duration.String())
		}
	case "status":
		statuses, err := migrate.Status(ctx, db, logger)
		if err != nil {
			logger.Error("migrate status failed", "err", err)
			os.Exit(1)
		}
		for _, s := range statuses {
			appliedAt := "-"
			if !s.AppliedAt.IsZero() {
				appliedAt = s.AppliedAt.UTC().Format(time.RFC3339)
			}
			fmt.Printf("%-8d %-10s %-22s %s\n", s.Source.Version, s.State, appliedAt, s.Source.Path)
		}
	case "version":
		ver, err := migrate.Version(ctx, db, logger)
		if err != nil {
			logger.Error("migrate version failed", "err", err)
			os.Exit(1)
		}
		fmt.Println(ver)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (expected up|down|status|version)\n", action)
		os.Exit(2)
	}
}
