// conn 是 IM 接入层进程（S9d）：WebSocket + 对内 gRPC RoutePush/Kick。
// 多副本部署时为每个节点设置不同的 server.node_id / server.http_addr / server.grpc_addr。
// 用法：conn -config configs/config.yaml
//
// 示例（同机双节点）：
//
//	IM_NODE_ID=conn-1 IM_HTTP_ADDR=:8080 IM_GRPC_ADDR=:9080 ./bin/conn -config configs/config.yaml
//	IM_NODE_ID=conn-2 IM_HTTP_ADDR=:8081 IM_GRPC_ADDR=:9081 ./bin/conn -config configs/config.yaml
package main

import (
	"flag"
	"fmt"
	"os"

	"im/internal/app"
	"im/internal/config"
)

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "config file path")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		panic(err)
	}
	if cfg.Server.GRPCAddr == "" {
		fmt.Fprintln(os.Stderr, "server.grpc_addr is required for cmd/conn (set IM_GRPC_ADDR)")
		os.Exit(1)
	}
	if err := app.Run(cfg, app.Options{
		Name:                   "conn",
		DisableInProcessWorker: true,
	}); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
