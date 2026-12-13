// Package app 提供 IM/Conn 进程的 Composition Root 装配（S9d 起 cmd/im 与 cmd/conn 共用）。
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"im/internal/admin"
	"im/internal/appconfig"
	"im/internal/audit"
	"im/internal/auth"
	"im/internal/avsignal"
	"im/internal/bridge"
	"im/internal/c2c"
	"im/internal/callback"
	"im/internal/config"
	"im/internal/connrpc"
	"im/internal/conversation"
	"im/internal/desk"
	"im/internal/discovery"
	"im/internal/gateway"
	"im/internal/group"
	"im/internal/media"
	"im/internal/moderation"
	"im/internal/mq"
	"im/internal/pkg/errcode"
	applog "im/internal/pkg/log"
	"im/internal/pkg/metrics"
	"im/internal/pkg/migrate"
	"im/internal/presence"
	"im/internal/profile"
	"im/internal/push"
	"im/internal/tencentim"
	"im/internal/worker"
)

// Options 控制进程角色差异。
type Options struct {
	// Name 用于日志标识，如 "im" / "conn"。
	Name string
	// DisableInProcessWorker 为 true 时即使配置开启也不启动同进程 MQ 消费（cmd/conn 默认）。
	DisableInProcessWorker bool
}

// Run 加载依赖、装配业务域、启动 HTTP/WS/gRPC 并阻塞至信号退出。
func Run(cfg *config.Config, opt Options) error {
	if opt.Name == "" {
		opt.Name = "im"
	}
	logger := applog.New(cfg.Log.Level)
	counters := &metrics.Counters{}
	ctx := context.Background()

	db, err := sql.Open("mysql", cfg.MySQL.DSN)
	if err != nil {
		return fmt.Errorf("mysql open: %w", err)
	}
	db.SetMaxOpenConns(cfg.MySQL.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MySQL.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.MySQL.ConnMaxLifetime)

	mysqlCtx, cancelMySQL := context.WithTimeout(ctx, 5*time.Second)
	if err := db.PingContext(mysqlCtx); err != nil {
		cancelMySQL()
		_ = db.Close()
		return fmt.Errorf("mysql ping: %w", err)
	}
	cancelMySQL()

	if cfg.MySQL.AutoMigrate {
		migCtx, cancelMig := context.WithTimeout(ctx, 30*time.Second)
		results, err := migrate.Up(migCtx, db, logger)
		cancelMig()
		if err != nil {
			_ = db.Close()
			return fmt.Errorf("mysql auto migrate: %w", err)
		}
		for _, r := range results {
			logger.Info("mysql migration applied", "version", r.Source.Version, "path", r.Source.Path, "duration", r.Duration.String())
		}
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	redisCtx, cancelRedis := context.WithTimeout(ctx, 5*time.Second)
	if err := rdb.Ping(redisCtx).Err(); err != nil {
		cancelRedis()
		_ = db.Close()
		_ = rdb.Close()
		return fmt.Errorf("redis ping: %w", err)
	}
	cancelRedis()

	authSvc := auth.New(cfg)
	authSvc.SetRevocationStore(auth.NewRedisRevocationStore(rdb))
	routes := gateway.NewRouteStore(rdb)
	gw := gateway.NewServer(cfg, authSvc, routes, logger, counters)

	var (
		registry   *discovery.Registry
		clientPool *connrpc.ClientPool
		cluster    *connrpc.Cluster
		grpcServer *connrpc.Server
		grpcLis    net.Listener
	)
	if cfg.Server.GRPCAddr != "" {
		registry = discovery.NewRegistry(rdb, cfg.Server.DiscoveryTTL)
		clientPool = connrpc.NewClientPool(registry, cfg.Server.GRPCDialTimeout)
		cluster = connrpc.NewCluster(cfg.Server.NodeID, gw, gw, routes, registry, clientPool, logger, counters)
		gw.SetClusterKicker(cluster)
		grpcServer = connrpc.NewServer(gw, logger, counters)
	}

	// 业务 Pusher：开启 gRPC 时走集群路由，否则保持本机 Hub。
	var onlinePusher interface {
		PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
		PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int
	} = gw
	var userKicker admin.UserKicker = gw
	if cluster != nil {
		onlinePusher = cluster
		userKicker = cluster
	}

	c2cStore := c2c.NewStore(db, rdb)
	c2cSvc := c2c.New(cfg, c2cStore, onlinePusher, logger, counters)

	convStore := conversation.NewStore(db, rdb)
	convSvc := conversation.New(cfg, convStore, onlinePusher, logger, counters)
	c2cSvc.SetConversationHook(convSvc)

	mediaStore := media.NewStore(rdb)
	mediaSvc := media.New(cfg, mediaStore, logger, counters)

	cbDispatcher := callback.New(cfg, logger, counters)
	c2cSvc.SetBeforeSendHook(cbDispatcher)
	c2cSvc.AddAfterSendHook(cbDispatcher)

	profileStore := profile.NewStore(db)
	profileSvc := profile.New(profileStore, onlinePusher, logger, counters)
	profileSvc.SetEventNotifier(cbDispatcher)
	c2cSvc.SetRelationChecker(profileSvc)

	presenceStore := presence.NewStore(rdb)
	presenceSvc := presence.New(cfg, presenceStore, routes, logger, counters)

	pushStore := push.NewStore(db)
	pushSvc := push.New(cfg, pushStore, logger, counters)
	if cluster != nil {
		pushSvc.SetOnlinePusher(cluster)
	} else {
		pushSvc.SetOnlinePusher(gw)
	}

	groupStore := group.NewStore(db, rdb)
	groupSvc := group.New(cfg, groupStore, onlinePusher, logger, counters)
	groupSvc.SetConversationHook(convSvc)

	modStore := moderation.NewStore(db, rdb)
	modSvc := moderation.New(cfg, modStore, moderation.LocalAdapter{}, logger, counters)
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
	c2cSvc.SetModerationChecker(modSvc)
	groupSvc.SetModerationChecker(modSvc)

	avStore := avsignal.NewStore(db, rdb)
	avSvc := avsignal.New(cfg, avStore, avsignal.MockAdapter{}, onlinePusher, logger, counters)
	avSvc.SetRelationGuard(profileSvc)

	deskStore := desk.NewStore(db, rdb)
	deskSvc := desk.New(cfg, deskStore, c2cSvc, onlinePusher, logger, counters)

	var broker mq.Broker
	if cfg.MQ.Enabled {
		broker = mq.NewRedisStreams(rdb, cfg.MQ, logger, counters)
		cbDispatcher.SetBroker(broker)
		c2cSvc.SetMsgPushPublisher(&c2c.MQMsgPushPublisher{Broker: broker, Topic: cfg.MQ.TopicMsgPush})
		modSvc.SetBroker(broker)
		deskSvc.SetBroker(broker)
		pushSvc.SetBroker(broker)
		c2cSvc.AddAfterSendHook(deskSvc)
	}

	adminStore := admin.NewStore(db, rdb)
	c2cSvc.SetAccountChecker(adminStore)
	deskSvc.SetAccountRegistrar(adminStore)
	adminHandler := admin.NewHandler(cfg, adminStore, authSvc, userKicker, c2cSvc, cbDispatcher, logger, counters)
	adminHandler.SetProfileAdmin(profileSvc)
	adminHandler.SetPushDeviceAdmin(pushSvc)
	adminHandler.SetModerationAdmin(modSvc)
	adminHandler.SetCampaignAdmin(pushSvc)
	adminHandler.SetGroupAdmin(groupSvc)
	adminHandler.SetOpsStore(admin.NewOpsStore(db, rdb))
	adminHandler.SetPresenceReader(routes)
	auditStore := audit.NewStore(db)
	auditRecorder := audit.NewRecorder(auditStore, logger)
	adminHandler.SetAudit(auditRecorder, auditStore)
	appCfgStore := appconfig.NewStore(db)
	appCfgSvc := appconfig.New(cfg, appCfgStore, logger)
	appCfgSvc.SetMultiLoginOverride(authSvc)
	adminHandler.SetAppConfigAdmin(appCfgSvc)
	deskHandler := desk.NewHandler(cfg, deskSvc, adminStore, logger, counters)
	deskHandler.SetAuditRecorder(auditRecorder)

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
	gw.SetAV(avSvc)
	gw.SetDesk(deskSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		hctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status := http.StatusOK
		body := map[string]any{
			"status":  "ok",
			"role":    opt.Name,
			"node_id": cfg.Server.NodeID,
			"metrics": counters.Snapshot(),
		}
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
	mux.HandleFunc("/v1/access/endpoints", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		eps := make([]map[string]any, 0, len(cfg.Access.Endpoints))
		for _, e := range cfg.Access.Endpoints {
			eps = append(eps, map[string]any{
				"region_id": e.RegionID,
				"ws_url":    e.WSURL,
				"http_base": e.HTTPBase,
				"priority":  e.Priority,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": errcode.OK,
			"msg":  "ok",
			"data": map[string]any{
				"endpoints": eps,
				"node_id":   cfg.Server.NodeID,
				"region_id": cfg.Server.RegionID,
			},
		})
	})
	mux.Handle("/v1/admin/", adminHandler)
	mux.Handle("/v1/desk/", deskHandler)
	if cfg.Bridge.Enabled {
		mux.HandleFunc("/v1/bridge/tencent/callback", bridgeSvc.ServeTencentCallback)
	}
	mountAdminUI(mux, cfg.Admin.UIDir, logger)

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
	avSvc.Start(runCtx)
	auditRecorder.Start(runCtx)
	nodeReport := startNodeReporter(runCtx, rdb, cfg, opt.Name, counters, logger)
	if cfg.Bridge.Enabled {
		bridgeSvc.Start(runCtx)
	}

	if cfg.Server.GRPCAddr != "" && registry != nil && grpcServer != nil {
		lis, err := net.Listen("tcp", cfg.Server.GRPCAddr)
		if err != nil {
			cancelRun()
			_ = db.Close()
			_ = rdb.Close()
			return fmt.Errorf("listen grpc %s: %w", cfg.Server.GRPCAddr, err)
		}
		grpcLis = lis
		advertise := cfg.Server.GRPCAdvertiseAddr
		if advertise == "" {
			advertise = advertiseGRPCAddr(cfg.Server.GRPCAddr)
		}
		nodeInfo := discovery.NodeInfo{
			NodeID:   cfg.Server.NodeID,
			GRPCAddr: advertise,
			RegionID: cfg.Server.RegionID,
		}
		go registry.RunHeartbeat(runCtx, nodeInfo, cfg.Server.DiscoveryHeartbeat)
		go func() {
			if err := grpcServer.Serve(lis); err != nil {
				logger.Error("grpc serve failed", "err", err)
				os.Exit(1)
			}
		}()
		logger.Info("conn discovery registered", "node_id", nodeInfo.NodeID, "grpc_addr", nodeInfo.GRPCAddr)
	}

	var workerRunner *worker.Runner
	workerEnabled := cfg.MQ.Enabled && cfg.Worker.Enabled && broker != nil && !opt.DisableInProcessWorker
	if workerEnabled {
		var mqPusher worker.OnlinePusher = onlinePusher
		workerRunner = worker.New(cfg, broker, mqPusher, pushSvc, cbDispatcher, logger, counters)
		workerRunner.SetAuditHandler(modSvc)
		workerRunner.SetDeskBotHandler(deskSvc)
		workerRunner.SetCampaignHandler(pushSvc)
		workerRunner.Start(runCtx)
		logger.Info("in-process worker started",
			"msg_push", cfg.MQ.TopicMsgPush,
			"callback", cfg.MQ.TopicCallback,
			"msg_audit", cfg.MQ.TopicMsgAudit,
			"desk_bot", cfg.MQ.TopicDeskBot,
			"push_campaign", cfg.MQ.TopicPushCampaign,
		)
	}

	go func() {
		logger.Info(opt.Name+" started",
			"addr", cfg.Server.HTTPAddr,
			"ws", cfg.Server.WSPath,
			"node", cfg.Server.NodeID,
			"grpc", cfg.Server.GRPCAddr,
			"mq", cfg.MQ.Enabled,
		)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http serve failed", "err", err)
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logger.Info("shutting down", "signal", sig.String(), "role", opt.Name)

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancelShutdown()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http server shutdown", "err", err)
	}
	if grpcServer != nil {
		done := make(chan struct{})
		go func() {
			grpcServer.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-shutdownCtx.Done():
			grpcServer.Stop()
		}
	}
	if grpcLis != nil {
		_ = grpcLis.Close()
	}
	cancelRun()
	auditRecorder.Wait()
	nodeReport.wait()
	if registry != nil {
		dctx, dcancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = registry.Deregister(dctx, cfg.Server.NodeID)
		dcancel()
	}
	gw.CloseAll()
	if err := gw.Wait(shutdownCtx); err != nil {
		logger.Warn("gateway drain timeout", "err", err)
	}
	if workerRunner != nil {
		workerRunner.Wait()
	}
	avSvc.Wait()
	cbDispatcher.Wait()
	if cfg.Bridge.Enabled {
		bridgeSvc.Wait()
	}
	if clientPool != nil {
		_ = clientPool.Close()
	}
	if err := db.Close(); err != nil {
		logger.Warn("mysql close", "err", err)
	}
	if err := rdb.Close(); err != nil {
		logger.Warn("redis close", "err", err)
	}
	logger.Info("bye", "role", opt.Name)
	return nil
}

// nodeReporter 周期向 Redis 自上报进程 runtime 指标，供管理后台集群节点页展示。
type nodeReporter struct {
	done chan struct{}
	wg   sync.WaitGroup
}

// startNodeReporter 启动节点自上报协程：每 10s 写 node:{node_id}（TTL 15s）并维护 node:index 索引。
func startNodeReporter(ctx context.Context, rdb *redis.Client, cfg *config.Config, role string, counters *metrics.Counters, logger *slog.Logger) *nodeReporter {
	nr := &nodeReporter{done: make(chan struct{})}
	startedAt := time.Now().UTC()
	report := func() {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		payload := map[string]any{
			"node_id":     cfg.Server.NodeID,
			"role":        role,
			"region_id":   cfg.Server.RegionID,
			"mem_bytes":   mem.Alloc,
			"goroutines":  runtime.NumGoroutine(),
			"connections": counters.Snapshot()["connections"],
			"started_at":  startedAt,
			"updated_at":  time.Now().UTC(),
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return
		}
		rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		pipe := rdb.Pipeline()
		pipe.Set(rctx, fmt.Sprintf("node:%s", cfg.Server.NodeID), raw, 15*time.Second)
		pipe.SAdd(rctx, "node:index", cfg.Server.NodeID)
		if _, err := pipe.Exec(rctx); err != nil {
			logger.Warn("node report failed", "node_id", cfg.Server.NodeID, "err", err)
		}
	}
	report()
	nr.wg.Add(1)
	go func() {
		defer nr.wg.Done()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				report()
			}
		}
	}()
	return nr
}

// wait 等待自上报协程退出。
func (nr *nodeReporter) wait() {
	nr.wg.Wait()
}

// advertiseGRPCAddr 将 ":9080" 形式补全为 127.0.0.1:9080，便于同机多进程联调。
func advertiseGRPCAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" {
		return net.JoinHostPort("127.0.0.1", port)
	}
	return addr
}

// mountAdminUI 在存在构建产物时托管 S13 管理后台静态页（/admin/），并对前端路由做 SPA fallback。
func mountAdminUI(mux *http.ServeMux, uiDir string, logger *slog.Logger) {
	uiDir = strings.TrimSpace(uiDir)
	if uiDir == "" {
		return
	}
	abs, err := filepath.Abs(uiDir)
	if err != nil {
		logger.Warn("admin ui resolve failed", "ui_dir", uiDir, "err", err)
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		logger.Info("admin ui skipped", "ui_dir", abs, "err", err)
		return
	}
	indexPath := filepath.Join(abs, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		logger.Warn("admin ui missing index.html", "ui_dir", abs, "err", err)
		return
	}
	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusFound)
	})
	mux.HandleFunc("/admin/", func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/admin/")
		if rel == "" {
			http.ServeFile(w, r, indexPath)
			return
		}
		candidate := filepath.Clean(filepath.Join(abs, filepath.FromSlash(rel)))
		if !strings.HasPrefix(candidate, abs+string(os.PathSeparator)) && candidate != abs {
			http.NotFound(w, r)
			return
		}
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
			http.ServeFile(w, r, candidate)
			return
		}
		http.ServeFile(w, r, indexPath)
	})
	logger.Info("admin ui mounted", "path", "/admin/", "ui_dir", abs)
}
