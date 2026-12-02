// usersig 为本地开发与联调签发测试 UserSig 的命令行工具。
// 用法：go run ./scripts/usersig -user u_a [-app 10001] [-secret dev_secret_change_me] [-ttl 24h]
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"im/internal/auth"
)

func main() {
	sdkAppID := flag.String("app", "10001", "sdk_app_id")
	userID := flag.String("user", "", "user_id")
	secret := flag.String("secret", "dev_secret_change_me", "app secret")
	ttl := flag.Duration("ttl", 24*time.Hour, "validity duration")
	flag.Parse()

	if *userID == "" {
		fmt.Fprintln(os.Stderr, "usage: usersig -user <user_id> [-app 10001] [-secret ...] [-ttl 24h]")
		os.Exit(2)
	}
	now := time.Now().UTC()
	issuedAt := now.Unix()
	expireAt := now.Add(*ttl).Unix()
	sig := auth.SignWithIssuedAt(*secret, *sdkAppID, *userID, issuedAt, expireAt)
	fmt.Printf("%s\n", sig)
	fmt.Fprintf(os.Stderr, "sdk_app_id=%s user_id=%s issued_at=%d expire_at=%d\n", *sdkAppID, *userID, issuedAt, expireAt)
}
