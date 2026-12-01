// Package log 封装基于标准库 log/slog 的结构化 JSON 日志初始化。
package log

import (
	"log/slog"
	"os"
	"strings"
)

// New 根据配置的日志级别创建输出到 stdout 的 JSON 格式 *slog.Logger。
// 无法识别的 level 字符串将默认回落为 info 级别。
func New(level string) *slog.Logger {
	var lv slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lv = slog.LevelDebug
	case "warn", "warning":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lv})
	return slog.New(handler)
}
