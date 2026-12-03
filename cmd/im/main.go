// im 是自建即时通信后端单体服务入口（含 S9c 可选同进程 Worker、S9d 可选 Conn gRPC）。
// 用法：im -config configs/config.yaml
package main

import (
	"flag"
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
	if err := app.Run(cfg, app.Options{Name: "im"}); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}
