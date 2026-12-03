// Package connrpc 实现 Conn 节点对内 gRPC（RoutePush / Kick）与跨节点集群推送。
package connrpc

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"google.golang.org/grpc"

	connv1 "im/api/gen/conn/v1"
	"im/internal/pkg/metrics"
)

// Server 将 LocalHub 暴露为 ConnInternal gRPC 服务。
type Server struct {
	connv1.UnimplementedConnInternalServer
	local   LocalHub
	log     *slog.Logger
	metrics *metrics.Counters
	grpcSrv *grpc.Server
}

// NewServer 创建 ConnInternal gRPC 服务端。
func NewServer(local LocalHub, log *slog.Logger, m *metrics.Counters) *Server {
	return &Server{local: local, log: log, metrics: m}
}

// RoutePush 实现跨节点下行投递。
func (s *Server) RoutePush(_ context.Context, req *connv1.RoutePushRequest) (*connv1.RoutePushResponse, error) {
	if req == nil || req.GetSdkAppId() == "" || req.GetUserId() == "" || len(req.GetFrame()) == 0 {
		return nil, fmt.Errorf("invalid RoutePush request")
	}
	n := s.local.DeliverFrame(req.GetSdkAppId(), req.GetUserId(), req.GetConnId(), req.GetExcludeConnId(), req.GetFrame())
	if s.metrics != nil {
		s.metrics.RoutePushOK.Add(1)
		s.metrics.RoutePushDelivered.Add(int64(n))
	}
	return &connv1.RoutePushResponse{Delivered: int32(n)}, nil
}

// Kick 实现跨节点踢下线。
func (s *Server) Kick(_ context.Context, req *connv1.KickRequest) (*connv1.KickResponse, error) {
	if req == nil || req.GetSdkAppId() == "" || req.GetUserId() == "" {
		return nil, fmt.Errorf("invalid Kick request")
	}
	reason := req.GetReason()
	if reason == "" {
		reason = "remote_kick"
	}
	n := s.local.KickLocal(req.GetSdkAppId(), req.GetUserId(), req.GetConnId(), reason)
	if s.metrics != nil {
		s.metrics.RemoteKickOK.Add(1)
	}
	return &connv1.KickResponse{Kicked: int32(n)}, nil
}

// Serve 在 lis 上启动 gRPC 服务并阻塞，直到 Stop 或监听失败。
func (s *Server) Serve(lis net.Listener) error {
	s.grpcSrv = grpc.NewServer()
	connv1.RegisterConnInternalServer(s.grpcSrv, s)
	s.log.Info("conn grpc listening", "addr", lis.Addr().String())
	return s.grpcSrv.Serve(lis)
}

// GracefulStop 优雅停止 gRPC 服务。
func (s *Server) GracefulStop() {
	if s.grpcSrv != nil {
		s.grpcSrv.GracefulStop()
	}
}

// Stop 立即停止 gRPC 服务。
func (s *Server) Stop() {
	if s.grpcSrv != nil {
		s.grpcSrv.Stop()
	}
}
