// worker 是 IM 异步任务消费者进程（S9c）：消费 im.msg.push 与 im.callback。
// 用法：worker -config configs/config.yaml
package main

import (
	"context"
	"database/sql"
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"im/internal/callback"
	"im/internal/config"
	"im/internal/mq"
	applog "im/internal/pkg/log"
	"im/internal/pkg/metrics"
	"im/internal/push"
	"im/internal/worker"
)

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "config file path")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		panic(err)
	}
	if !cfg.MQ.Enabled {
		panic("mq.enabled must be true for cmd/worker")
	}
	logger := applog.New(cfg.Log.Level)
	counters := &metrics.Counters{}

	db, err := sql.Open("mysql", cfg.MySQL.DSN)
	if err != nil {
		logger.Error("mysql open failed", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	db.SetMaxOpenConns(cfg.MySQL.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MySQL.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.MySQL.ConnMaxLifetime)
	pingCtx, cancelPing := context.WithTimeout(context.Background(), 5*time.Second)
	if err := db.PingContext(pingCtx); err != nil {
		cancelPing()
		logger.Error("mysql ping failed", "err", err)
		os.Exit(1)
	}
	cancelPing()

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	defer rdb.Close()
	rctx, cancelRedis := context.WithTimeout(context.Background(), 3*time.Second)
	if err := rdb.Ping(rctx).Err(); err != nil {
		cancelRedis()
		logger.Error("redis ping failed", "err", err)
		os.Exit(1)
	}
	cancelRedis()

	broker := mq.NewRedisStreams(rdb, cfg.MQ, logger, counters)
	cbDispatcher := callback.New(cfg, logger, counters)
	pushStore := push.NewStore(db)
	pushSvc := push.New(pushStore, logger, counters)

	// 独立 worker 无本机 Hub，仅做离线 stub；跨节点 RoutePush 留给后续子刀。
	runner := worker.New(cfg, broker, nil, pushSvc, cbDispatcher, logger, counters)

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	runner.Start(runCtx)
	logger.Info("worker started",
		"msg_push_topic", cfg.MQ.TopicMsgPush,
		"callback_topic", cfg.MQ.TopicCallback,
		"group_push", cfg.Worker.GroupPush,
		"group_callback", cfg.Worker.GroupCallback,
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logger.Info("worker shutting down", "signal", sig.String())
	cancelRun()
	runner.Wait()
	logger.Info("worker bye")
}
