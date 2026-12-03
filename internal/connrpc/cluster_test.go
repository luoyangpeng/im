package connrpc

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	connv1 "im/api/gen/conn/v1"
	"im/internal/discovery"
	"im/internal/gateway"
	"im/internal/pkg/metrics"
)

type memRoutes struct {
	mu     sync.Mutex
	byUser map[string][]gateway.OnlineRoute
}

func (m *memRoutes) GetOnline(_ context.Context, sdkAppID, userID string) ([]gateway.OnlineRoute, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]gateway.OnlineRoute(nil), m.byUser[sdkAppID+":"+userID]...), nil
}

func (m *memRoutes) ClearOnlineIfConn(_ context.Context, sdkAppID, userID, connID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := sdkAppID + ":" + userID
	list := m.byUser[k]
	out := list[:0]
	for _, r := range list {
		if r.ConnID != connID {
			out = append(out, r)
		}
	}
	m.byUser[k] = out
	return nil
}

func (m *memRoutes) set(sdkAppID, userID string, routes ...gateway.OnlineRoute) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byUser == nil {
		m.byUser = make(map[string][]gateway.OnlineRoute)
	}
	m.byUser[sdkAppID+":"+userID] = append([]gateway.OnlineRoute(nil), routes...)
}

type memAlive map[string]struct{}

func (a memAlive) AliveSet(context.Context) (map[string]struct{}, error) {
	out := make(map[string]struct{}, len(a))
	for k := range a {
		out[k] = struct{}{}
	}
	return out, nil
}

type memLocal struct {
	mu        sync.Mutex
	delivered []string
	kicked    []string
}

func (l *memLocal) DeliverFrame(sdkAppID, userID, connID, _ string, _ []byte) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := sdkAppID + ":" + userID + ":" + connID
	l.delivered = append(l.delivered, key)
	return 1
}

func (l *memLocal) KickLocal(sdkAppID, userID, connID, _ string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kicked = append(l.kicked, sdkAppID+":"+userID+":"+connID)
	return 1
}

type staticResolver struct {
	nodes map[string]string
}

func (s staticResolver) Resolve(_ context.Context, nodeID string) (*discovery.NodeInfo, error) {
	addr, ok := s.nodes[nodeID]
	if !ok {
		return nil, nil
	}
	return &discovery.NodeInfo{NodeID: nodeID, GRPCAddr: addr}, nil
}

type frameStub struct{}

func (frameStub) BuildPushFrame(_, _, _, _ string, _ any) ([]byte, error) {
	return []byte(`{"cmd":"push.test"}`), nil
}

func startTestGRPC(t *testing.T, local LocalHub) (addr string, stop func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(local, slog.Default(), &metrics.Counters{})
	gs := grpc.NewServer()
	connv1.RegisterConnInternalServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	return lis.Addr().String(), func() {
		gs.Stop()
		_ = lis.Close()
	}
}

func TestClusterRoutePushAndKickRemote(t *testing.T) {
	remoteLocal := &memLocal{}
	addr, stop := startTestGRPC(t, remoteLocal)
	defer stop()

	routes := &memRoutes{}
	now := time.Now().UTC().Unix()
	routes.set("10001", "u_b",
		gateway.OnlineRoute{NodeID: "local", ConnID: "c_local", Platform: "web", ExpireAt: now + 60},
		gateway.OnlineRoute{NodeID: "remote", ConnID: "c_remote", Platform: "ios", ExpireAt: now + 60},
	)

	localHub := &memLocal{}
	pool := NewClientPool(staticResolver{nodes: map[string]string{"remote": addr}}, time.Second)
	// 预拨号验证连通
	cc, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	_ = cc.Close()

	cluster := NewCluster("local", localHub, frameStub{}, routes, memAlive{"local": {}, "remote": {}}, pool, slog.Default(), &metrics.Counters{})
	n := cluster.PushToUser("10001", "u_b", "push.c2c.msg", "p1", map[string]any{"k": "v"})
	if n != 2 {
		t.Fatalf("PushToUser delivered=%d want 2; local=%v remote=%v", n, localHub.delivered, remoteLocal.delivered)
	}

	kicked := cluster.KickMatching("10001", "u_b", "test", func(r gateway.OnlineRoute) bool {
		return r.Platform == "ios"
	})
	if kicked != 1 {
		t.Fatalf("KickMatching kicked=%d want 1; remote=%v", kicked, remoteLocal.kicked)
	}
	_ = pool.Close()
}
