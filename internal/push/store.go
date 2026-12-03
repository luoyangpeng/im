package push

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Device 表示一条离线推送设备 Token 绑定记录。
type Device struct {
	SDKAppID  string    `json:"sdk_app_id,omitempty"`
	UserID    string    `json:"user_id"`
	DeviceID  string    `json:"device_id"`
	Platform  string    `json:"platform"`
	Vendor    string    `json:"vendor"`
	Token     string    `json:"token,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DataStore 定义推送设备持久化最小接口，便于单测替换。
type DataStore interface {
	UpsertDevice(ctx context.Context, d *Device) error
	DeleteDevice(ctx context.Context, sdkAppID, userID, deviceID string) (bool, error)
	ListDevices(ctx context.Context, sdkAppID, userID string, limit int) ([]*Device, error)
}

// Store 基于 MySQL 实现推送设备 Token 持久化。
type Store struct {
	db *sql.DB
}

// NewStore 创建推送设备存储实例。
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// UpsertDevice 绑定设备 Token：先清除同 vendor+token 旧绑定防串推，再按 user+device upsert。
func (s *Store) UpsertDevice(ctx context.Context, d *Device) error {
	now := d.UpdatedAt.UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Microsecond)
	}
	createdAt := d.CreatedAt.UTC().Truncate(time.Microsecond)
	if createdAt.IsZero() {
		createdAt = now
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin upsert device: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 同一物理 Token 只能绑定一个账号/设备，先解绑旧记录防止串推。
	if _, err := tx.ExecContext(ctx, `
DELETE FROM im_devices
WHERE sdk_app_id = ? AND vendor = ? AND token = ?`,
		d.SDKAppID, d.Vendor, d.Token); err != nil {
		return fmt.Errorf("clear vendor token: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
INSERT INTO im_devices (
	sdk_app_id, user_id, device_id, platform, vendor, token, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
	platform = VALUES(platform),
	vendor = VALUES(vendor),
	token = VALUES(token),
	updated_at = VALUES(updated_at)`,
		d.SDKAppID, d.UserID, d.DeviceID, d.Platform, d.Vendor, d.Token, createdAt, now); err != nil {
		return fmt.Errorf("upsert device: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit upsert device: %w", err)
	}
	d.CreatedAt = createdAt
	d.UpdatedAt = now
	return nil
}

// DeleteDevice 删除指定用户设备绑定；返回是否实际删除了记录。
func (s *Store) DeleteDevice(ctx context.Context, sdkAppID, userID, deviceID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
DELETE FROM im_devices
WHERE sdk_app_id = ? AND user_id = ? AND device_id = ?`,
		sdkAppID, userID, deviceID)
	if err != nil {
		return false, fmt.Errorf("delete device: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete device rows: %w", err)
	}
	return n > 0, nil
}

// ListDevices 按用户列举设备绑定（服务端夹紧 limit）。
func (s *Store) ListDevices(ctx context.Context, sdkAppID, userID string, limit int) ([]*Device, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT sdk_app_id, user_id, device_id, platform, vendor, token, created_at, updated_at
FROM im_devices
WHERE sdk_app_id = ? AND user_id = ?
ORDER BY updated_at DESC, device_id DESC
LIMIT ?`, sdkAppID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()

	out := make([]*Device, 0)
	for rows.Next() {
		var d Device
		if err := rows.Scan(
			&d.SDKAppID, &d.UserID, &d.DeviceID, &d.Platform, &d.Vendor, &d.Token,
			&d.CreatedAt, &d.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		out = append(out, &d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list devices rows: %w", err)
	}
	return out, nil
}
