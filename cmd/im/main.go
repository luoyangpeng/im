// im 是自建即时通信后端单体服务入口（含 S9c 可选同进程 Worker）。
// 用法：im -config configs/config.yaml
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"im/internal/admin"
	"im/internal/auth"
	"im/internal/bridge"
	"im/internal/c2c"
	"im/internal/callback"
	"im/internal/config"
	"im/internal/conversation"
	"im/internal/gateway"
	"im/internal/group"
	"im/internal/media"
	"im/internal/mq"
	applog "im/internal/pkg/log"
	"im/internal/pkg/metrics"
	"im/internal/pkg/migrate"
	"im/internal/presence"
	"im/internal/profile"
	"im/internal/push"
	"im/internal/tencentim"
	"im/internal/worker"
)

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "config file path")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		panic(err)
	}
	logger := applog.New(cfg.Log.Level)
	counters := &metrics.Counters{}

	ctx := context.Background()

	// 连接并探测 MySQL
	db, err := sql.Open("mysql", cfg.MySQL.DSN)
	if err != nil {
		logger.Error("mysql open failed", "err", err)
		os.Exit(1)
	}
	db.SetMaxOpenConns(cfg.MySQL.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MySQL.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.MySQL.ConnMaxLifetime)

	mysqlCtx, cancelMySQL := context.WithTimeout(ctx, 5*time.Second)
	if err := db.PingContext(mysqlCtx); err != nil {
		cancelMySQL()
		logger.Error("mysql ping failed", "err", err)
		os.Exit(1)
	}
	cancelMySQL()

	// 开发/联调环境可开启 auto_migrate 自动建表；生产环境建议关闭并在发布前执行 cmd/migrate。
	if cfg.MySQL.AutoMigrate {
		migCtx, cancelMig := context.WithTimeout(ctx, 30*time.Second)
		results, err := migrate.Up(migCtx, db, logger)
		cancelMig()
		if err != nil {
			logger.Error("mysql auto migrate failed", "err", err)
			os.Exit(1)
		}
		for _, r := range results {
			logger.Info("mysql migration applied", "version", r.Source.Version, "path", r.Source.Path, "duration", r.Duration.String())
		}
	}

	// 连接并探测 Redis
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	redisCtx, cancelRedis := context.WithTimeout(ctx, 5*time.Second)
	if err := rdb.Ping(redisCtx).Err(); err != nil {
		cancelRedis()
		logger.Error("redis ping failed", "err", err)
		os.Exit(1)
	}
	cancelRedis()

	// 装配业务域与网关
	authSvc := auth.New(cfg)
	authSvc.SetRevocationStore(auth.NewRedisRevocationStore(rdb))
	routes := gateway.NewRouteStore(rdb)
	gw := gateway.NewServer(cfg, authSvc, routes, logger, counters)

	c2cStore := c2c.NewStore(db, rdb)
	c2cSvc := c2c.New(cfg, c2cStore, gw, logger, counters)

	convStore := conversation.NewStore(db, rdb)
	convSvc := conversation.New(cfg, convStore, gw, logger, counters)
	c2cSvc.SetConversationHook(convSvc)

	mediaStore := media.NewStore(rdb)
	mediaSvc := media.New(cfg, mediaStore, logger, counters)

	cbDispatcher := callback.New(cfg, logger, counters)
	c2cSvc.SetBeforeSendHook(cbDispatcher)
	c2cSvc.AddAfterSendHook(cbDispatcher)

	var broker mq.Broker
	if cfg.MQ.Enabled {
		broker = mq.NewRedisStreams(rdb, cfg.MQ, logger, counters)
		cbDispatcher.SetBroker(broker)
		c2cSvc.SetMsgPushPublisher(&c2c.MQMsgPushPublisher{Broker: broker, Topic: cfg.MQ.TopicMsgPush})
	}

	profileStore := profile.NewStore(db)
	profileSvc := profile.New(profileStore, gw, logger, counters)
	profileSvc.SetEventNotifier(cbDispatcher)
	c2cSvc.SetRelationChecker(profileSvc)

	presenceStore := presence.NewStore(rdb)
	presenceSvc := presence.New(cfg, presenceStore, routes, logger, counters)

	pushStore := push.NewStore(db)
	pushSvc := push.New(pushStore, logger, counters)

	groupStore := group.NewStore(db, rdb)
	groupSvc := group.New(cfg, groupStore, gw, logger, counters)
	groupSvc.SetConversationHook(convSvc)

	adminStore := admin.NewStore(db, rdb)
	adminHandler := admin.NewHandler(cfg, adminStore, authSvc, gw, c2cSvc, cbDispatcher, logger, counters)
	adminHandler.SetProfileAdmin(profileSvc)
	adminHandler.SetPushDeviceAdmin(pushSvc)

	var txSender bridge.TencentSender
	if cfg.Bridge.TencentSDKAppID != "" && cfg.Bridge.TencentSecretKey != "" {
		txSender = tencentim.NewClient(
			cfg.Bridge.TencentAPIBaseURL,
			cfg.Bridge.TencentSDKAppID,
			cfg.Bridge.TencentSecretKey,
			cfg.Bridge.TencentAdminUser,
		)
	}
	bridgeStore := bridge.NewStore(rdb)
	bridgeSvc := bridge.New(cfg, bridgeStore, c2cSvc, txSender, logger, counters)
	adminHandler.SetBridgeRouteAdmin(bridgeSvc)
	if cfg.Bridge.Enabled {
		c2cSvc.AddAfterSendHook(bridgeSvc)
		c2cSvc.AddAfterRevokeHook(bridgeSvc)
	}

	gw.SetC2C(c2cSvc)
	gw.SetConversation(convSvc)
	gw.SetMedia(mediaSvc)
	gw.SetProfile(profileSvc)
	gw.SetPresence(presenceSvc)
	gw.SetPush(pushSvc)
	gw.SetGroup(groupSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		hctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status := http.StatusOK
		body := map[string]any{"status": "ok", "metrics": counters.Snapshot()}
		if err := db.PingContext(hctx); err != nil {
			logger.Warn("healthz mysql degraded", "err", err)
			status = http.StatusServiceUnavailable
			body["status"] = "degraded"
			body["mysql"] = "unavailable"
		}
		if err := rdb.Ping(hctx).Err(); err != nil {
			logger.Warn("healthz redis degraded", "err", err)
			status = http.StatusServiceUnavailable
			body["status"] = "degraded"
			body["redis"] = "unavailable"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(counters.Snapshot())
	})
	mux.HandleFunc(cfg.Server.WSPath, gw.HandleWS)
	mux.Handle("/v1/admin/", adminHandler)
	if cfg.Bridge.Enabled {
		mux.HandleFunc("/v1/bridge/tencent/callback", bridgeSvc.ServeTencentCallback)
	}

	httpServer := &http.Server{
		Addr:         cfg.Server.HTTPAddr,
		Handler:      mux,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	go gw.WatchHeartbeat(runCtx)
	cbDispatcher.Start(runCtx)
	if cfg.Bridge.Enabled {
		bridgeSvc.Start(runCtx)
	}

	var workerRunner *worker.Runner
	if cfg.MQ.Enabled && cfg.Worker.Enabled && broker != nil {
		workerRunner = worker.New(cfg, broker, gw, pushSvc, cbDispatcher, logger, counters)
		workerRunner.Start(runCtx)
		logger.Info("in-process worker started", "msg_push", cfg.MQ.TopicMsgPush, "callback", cfg.MQ.TopicCallback)
	}

	go func() {
		logger.Info("im started", "addr", cfg.Server.HTTPAddr, "ws", cfg.Server.WSPath, "node", cfg.Server.NodeID, "mq", cfg.MQ.Enabled)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http serve failed", "err", err)
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logger.Info("shutting down", "signal", sig.String())

	// 优雅停机顺序：停接新请求 -> 停止心跳巡检 -> 断开存量连接 -> 等待清理与在途写库完成 -> 释放 MySQL/Redis。
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancelShutdown()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http server shutdown", "err", err)
	}
	cancelRun()
	gw.CloseAll()
	if err := gw.Wait(shutdownCtx); err != nil {
		logger.Warn("gateway drain timeout", "err", err)
	}
	if workerRunner != nil {
		workerRunner.Wait()
	}
	cbDispatcher.Wait()
	if cfg.Bridge.Enabled {
		bridgeSvc.Wait()
	}
	if err := db.Close(); err != nil {
		logger.Warn("mysql close", "err", err)
	}
	if err := rdb.Close(); err != nil {
		logger.Warn("redis close", "err", err)
	}
	logger.Info("bye")
}
