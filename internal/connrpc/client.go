package connrpc

import (
	"context"
	"fmt"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	connv1 "im/api/gen/conn/v1"
	"im/internal/discovery"
)

// Resolver 解析 node_id 到 gRPC 地址。
type Resolver interface {
	Resolve(ctx context.Context, nodeID string) (*discovery.NodeInfo, error)
}

// ClientPool 维护到各 Conn 节点的 gRPC 连接池。
type ClientPool struct {
	resolver Resolver
	timeout  time.Duration

	mu    sync.Mutex
	conns map[string]*grpc.ClientConn // grpc_addr -> conn
}

// NewClientPool 创建连接池。
func NewClientPool(resolver Resolver, timeout time.Duration) *ClientPool {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &ClientPool{
		resolver: resolver,
		timeout:  timeout,
		conns:    make(map[string]*grpc.ClientConn),
	}
}

// Close 关闭池内全部连接。
func (p *ClientPool) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var first error
	for addr, c := range p.conns {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
		delete(p.conns, addr)
	}
	return first
}

func (p *ClientPool) dial(addr string) (*grpc.ClientConn, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.conns[addr]; ok {
		return c, nil
	}
	c, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial conn grpc %s: %w", addr, err)
	}
	p.conns[addr] = c
	return c, nil
}

func (p *ClientPool) clientForNode(ctx context.Context, nodeID string) (connv1.ConnInternalClient, error) {
	info, err := p.resolver.Resolve(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if info == nil || info.GRPCAddr == "" {
		return nil, fmt.Errorf("node %s not found", nodeID)
	}
	cc, err := p.dial(info.GRPCAddr)
	if err != nil {
		return nil, err
	}
	return connv1.NewConnInternalClient(cc), nil
}

// RoutePush 调用目标节点 RoutePush。
func (p *ClientPool) RoutePush(ctx context.Context, nodeID string, req *connv1.RoutePushRequest) (int, error) {
	cli, err := p.clientForNode(ctx, nodeID)
	if err != nil {
		return 0, err
	}
	callCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	resp, err := cli.RoutePush(callCtx, req)
	if err != nil {
		return 0, fmt.Errorf("RoutePush %s: %w", nodeID, err)
	}
	return int(resp.GetDelivered()), nil
}

// Kick 调用目标节点 Kick。
func (p *ClientPool) Kick(ctx context.Context, nodeID string, req *connv1.KickRequest) (int, error) {
	cli, err := p.clientForNode(ctx, nodeID)
	if err != nil {
		return 0, err
	}
	callCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	resp, err := cli.Kick(callCtx, req)
	if err != nil {
		return 0, fmt.Errorf("Kick %s: %w", nodeID, err)
	}
	return int(resp.GetKicked()), nil
}
