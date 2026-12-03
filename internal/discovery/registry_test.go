package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRegistryRegisterResolveDeregister(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379", DB: 15})
	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skip("redis unavailable:", err)
	}
	t.Cleanup(func() {
		_ = rdb.FlushDB(ctx).Err()
		_ = rdb.Close()
	})
	_ = rdb.FlushDB(ctx).Err()

	reg := NewRegistry(rdb, 2*time.Second)
	info := NodeInfo{NodeID: "n1", GRPCAddr: "127.0.0.1:19080", RegionID: "r1"}
	if err := reg.Register(ctx, info); err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err := reg.Resolve(ctx, "n1")
	if err != nil || got == nil || got.GRPCAddr != info.GRPCAddr {
		t.Fatalf("Resolve got=%v err=%v", got, err)
	}
	alive, err := reg.AliveSet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := alive["n1"]; !ok {
		t.Fatal("expected n1 alive")
	}
	if err := reg.Deregister(ctx, "n1"); err != nil {
		t.Fatal(err)
	}
	got, err = reg.Resolve(ctx, "n1")
	if err != nil || got != nil {
		t.Fatalf("after deregister got=%v err=%v", got, err)
	}
}
