// worker 是 IM 异步任务消费者进程（S9c/S9d/S11/S15/S16）：消费 im.msg.push、im.callback、im.msg.audit、im.desk.bot 与 im.push.campaign。
// 开启集群时通过服务发现 + RoutePush 跨节点投递；无本机 Hub。
// 用法：worker -config configs/config.yaml
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"im/internal/admin"
	"im/internal/c2c"
	"im/internal/callback"
	"im/internal/config"
	"im/internal/connrpc"
	"im/internal/desk"
	"im/internal/discovery"
	"im/internal/gateway"
	"im/internal/group"
	"im/internal/moderation"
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
	pushSvc := push.New(cfg, pushStore, logger, counters)

	routes := gateway.NewRouteStore(rdb)
	registry := discovery.NewRegistry(rdb, cfg.Server.DiscoveryTTL)
	pool := connrpc.NewClientPool(registry, cfg.Server.GRPCDialTimeout)
	defer pool.Close()
	cluster := connrpc.NewCluster(
		cfg.Server.NodeID,
		connrpc.NoopLocal{},
		connrpc.GatewayFrames{},
		routes,
		registry,
		pool,
		logger,
		counters,
	)
	logger.Info("worker cluster RoutePush enabled")
	pushSvc.SetOnlinePusher(cluster)
	pushSvc.SetBroker(broker)

	c2cStore := c2c.NewStore(db, rdb)
	c2cSvc := c2c.New(cfg, c2cStore, cluster, logger, counters)
	groupStore := group.NewStore(db, rdb)
	groupSvc := group.New(cfg, groupStore, cluster, logger, counters)

	modStore := moderation.NewStore(db, rdb)
	modSvc := moderation.New(cfg, modStore, moderation.LocalAdapter{}, logger, counters)
	modSvc.SetBroker(broker)
	modSvc.SetRevoker(moderation.FuncRevoker{
		C2C: func(ctx context.Context, sdkAppID, msgID string) error {
			_, code := c2cSvc.ForceRevoke(ctx, sdkAppID, msgID, "moderation")
			if code != 0 {
				return fmt.Errorf("c2c force revoke code=%d", code)
			}
			return nil
		},
		Group: func(ctx context.Context, sdkAppID, msgID string) error {
			_, code := groupSvc.ForceRevoke(ctx, sdkAppID, msgID)
			if code != 0 {
				return fmt.Errorf("group force revoke code=%d", code)
			}
			return nil
		},
	})

	adminStore := admin.NewStore(db, rdb)
	c2cSvc.SetAccountChecker(adminStore)

	deskStore := desk.NewStore(db, rdb)
	deskSvc := desk.New(cfg, deskStore, c2cSvc, cluster, logger, counters)
	deskSvc.SetAccountRegistrar(adminStore)
	deskSvc.SetBroker(broker)

	runner := worker.New(cfg, broker, cluster, pushSvc, cbDispatcher, logger, counters)
	runner.SetAuditHandler(modSvc)
	runner.SetDeskBotHandler(deskSvc)
	runner.SetCampaignHandler(pushSvc)

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	runner.Start(runCtx)
	logger.Info("worker started",
		"msg_push_topic", cfg.MQ.TopicMsgPush,
		"callback_topic", cfg.MQ.TopicCallback,
		"msg_audit_topic", cfg.MQ.TopicMsgAudit,
		"desk_bot_topic", cfg.MQ.TopicDeskBot,
		"push_campaign_topic", cfg.MQ.TopicPushCampaign,
		"group_push", cfg.Worker.GroupPush,
		"group_callback", cfg.Worker.GroupCallback,
		"group_audit", cfg.Worker.GroupAudit,
		"group_desk_bot", cfg.Worker.GroupDeskBot,
		"group_campaign", cfg.Worker.GroupCampaign,
	)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logger.Info("worker shutting down", "signal", sig.String())
	cancelRun()
	runner.Wait()
	logger.Info("worker bye")
}
