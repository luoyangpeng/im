package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const adminNonceKeyFmt = "admin:nonce:%s:%s" // admin:nonce:{sdk_app_id}:{nonce}

// Account 表示租户下的 IM 注册账号记录。
type Account struct {
	SDKAppID  string    `json:"sdk_app_id"`
	UserID    string    `json:"user_id"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AccountStore 定义账号管理与 Nonce 防重放的最小存储接口。
type AccountStore interface {
	ClaimNonce(ctx context.Context, sdkAppID, nonce string, ttl time.Duration) (bool, error)
	UpsertAccounts(ctx context.Context, sdkAppID string, userIDs []string, now time.Time) (int, error)
	SetAccountStatus(ctx context.Context, sdkAppID, userID, status string, now time.Time) error
	GetAccount(ctx context.Context, sdkAppID, userID string) (*Account, error)
}

// Store 基于 MySQL 与 Redis 实现账号持久化与 Admin Nonce 防重放。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建 Admin 存储实例。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// ClaimNonce 使用 Redis SETNX 原子占领 Nonce；返回 true 表示首次出现，false 表示重放请求。
func (s *Store) ClaimNonce(ctx context.Context, sdkAppID, nonce string, ttl time.Duration) (bool, error) {
	ok, err := s.rdb.SetNX(ctx, fmt.Sprintf(adminNonceKeyFmt, sdkAppID, nonce), "1", ttl).Result()
	if err != nil {
		return false, fmt.Errorf("admin claim nonce: %w", err)
	}
	return ok, nil
}

// UpsertAccounts 在短事务中批量幂等导入租户账号。
func (s *Store) UpsertAccounts(ctx context.Context, sdkAppID string, userIDs []string, now time.Time) (int, error) {
	if len(userIDs) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin upsert accounts tx: %w", err)
	}
	defer func() {
		// 若已提交，Rollback 返回 sql.ErrTxDone，可安全忽略。
		_ = tx.Rollback()
	}()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO im_accounts (sdk_app_id, user_id, status, created_at, updated_at)
VALUES (?, ?, 'active', ?, ?)
ON DUPLICATE KEY UPDATE
	status = 'active',
	updated_at = VALUES(updated_at)`)
	if err != nil {
		return 0, fmt.Errorf("prepare upsert accounts: %w", err)
	}
	defer stmt.Close()

	utcNow := now.UTC().Truncate(time.Microsecond)
	count := 0
	for _, uid := range userIDs {
		if _, err := stmt.ExecContext(ctx, sdkAppID, uid, utcNow, utcNow); err != nil {
			return 0, fmt.Errorf("upsert account %s: %w", uid, err)
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit upsert accounts: %w", err)
	}
	return count, nil
}

// SetAccountStatus 更新或创建账号状态（如 disabled/active）。
func (s *Store) SetAccountStatus(ctx context.Context, sdkAppID, userID, status string, now time.Time) error {
	utcNow := now.UTC().Truncate(time.Microsecond)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO im_accounts (sdk_app_id, user_id, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
	status = VALUES(status),
	updated_at = VALUES(updated_at)`, sdkAppID, userID, status, utcNow, utcNow)
	if err != nil {
		return fmt.Errorf("set account status: %w", err)
	}
	return nil
}

// GetAccount 查询单个租户账号信息；不存在时返回 (nil, nil)。
func (s *Store) GetAccount(ctx context.Context, sdkAppID, userID string) (*Account, error) {
	var a Account
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, user_id, status, created_at, updated_at
FROM im_accounts
WHERE sdk_app_id = ? AND user_id = ?
LIMIT 1`, sdkAppID, userID).Scan(&a.SDKAppID, &a.UserID, &a.Status, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get account: %w", err)
	}
	return &a, nil
}

// IsActiveAccount 判断租户下指定 user_id 是否已导入且 status 为 active。
func (s *Store) IsActiveAccount(ctx context.Context, sdkAppID, userID string) (bool, error) {
	acc, err := s.GetAccount(ctx, sdkAppID, userID)
	if err != nil {
		return false, err
	}
	return acc != nil && acc.Status == "active", nil
}
