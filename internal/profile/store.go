// Package profile 实现用户资料管理、双向好友申请/审批/列表及黑名单拦截能力（S8）。
package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// RelationFriend 表示双向好友关系类型。
	RelationFriend = "friend"
	// RelationBlacklist 表示单向拉黑记录类型（发消息时双向拦截）。
	RelationBlacklist = "blacklist"

	// RequestPending 表示待处理的好友申请。
	RequestPending = "pending"
	// RequestAccepted 表示已同意的好友申请。
	RequestAccepted = "accepted"
	// RequestRejected 表示已拒绝的好友申请。
	RequestRejected = "rejected"
)

// Profile 表示租户下用户的资料视图。
type Profile struct {
	SDKAppID  string         `json:"sdk_app_id,omitempty"`
	UserID    string         `json:"user_id"`
	Nick      string         `json:"nick"`
	Avatar    string         `json:"avatar"`
	Gender    int            `json:"gender"`
	Signature string         `json:"signature"`
	Custom    map[string]any `json:"custom,omitempty"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Relation 表示一条好友或黑名单关系记录。
type Relation struct {
	SDKAppID  string    `json:"sdk_app_id,omitempty"`
	UserID    string    `json:"user_id"`
	PeerID    string    `json:"peer_id"`
	Type      string    `json:"type"`
	Remark    string    `json:"remark,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// FriendRequest 表示一条好友申请记录。
type FriendRequest struct {
	SDKAppID  string     `json:"sdk_app_id,omitempty"`
	RequestID string     `json:"request_id"`
	FromID    string     `json:"from_id"`
	ToID      string     `json:"to_id"`
	Message   string     `json:"message"`
	Remark    string     `json:"remark,omitempty"`
	Status    string     `json:"status"`
	ExpireAt  time.Time  `json:"expire_at"`
	CreatedAt time.Time  `json:"created_at"`
	HandledAt *time.Time `json:"handled_at,omitempty"`
}

// DataStore 定义资料与关系链领域的最小持久化接口，便于单测替换。
type DataStore interface {
	GetProfiles(ctx context.Context, sdkAppID string, userIDs []string) ([]*Profile, error)
	UpsertProfile(ctx context.Context, p *Profile) error
	CreateFriendRequest(ctx context.Context, req *FriendRequest) error
	GetFriendRequest(ctx context.Context, sdkAppID, requestID string) (*FriendRequest, error)
	ListFriendRequests(ctx context.Context, sdkAppID, toID, status string, limit int) ([]*FriendRequest, error)
	AcceptFriendRequest(ctx context.Context, sdkAppID, requestID, toID, toRemark string, now time.Time) (*FriendRequest, bool, error)
	RejectFriendRequest(ctx context.Context, sdkAppID, requestID, toID string, now time.Time) (bool, error)
	DeleteFriendBidirectional(ctx context.Context, sdkAppID, userA, userB string) error
	ListRelations(ctx context.Context, sdkAppID, userID, relType, afterPeerID string, limit int) ([]*Relation, error)
	AddBlacklist(ctx context.Context, sdkAppID, userID, peerID string, now time.Time) error
	RemoveBlacklist(ctx context.Context, sdkAppID, userID, peerID string) error
	IsBlocked(ctx context.Context, sdkAppID, userA, userB string) (bool, error)
	IsFriend(ctx context.Context, sdkAppID, userA, userB string) (bool, error)
}

// Store 基于 MySQL 实现资料与关系链持久化。
type Store struct {
	db *sql.DB
}

// NewStore 创建资料与关系链存储实例。
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// GetProfiles 按 user_ids 批量查询用户资料（单次上限由服务层夹紧）。
func (s *Store) GetProfiles(ctx context.Context, sdkAppID string, userIDs []string) ([]*Profile, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	placeholders := strings.Repeat("?,", len(userIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, 0, len(userIDs)+1)
	args = append(args, sdkAppID)
	for _, id := range userIDs {
		args = append(args, id)
	}
	query := fmt.Sprintf(`
SELECT sdk_app_id, user_id, nick, avatar, gender, signature, custom, updated_at
FROM im_profiles
WHERE sdk_app_id = ? AND user_id IN (%s)`, placeholders)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get profiles: %w", err)
	}
	defer rows.Close()

	out := make([]*Profile, 0, len(userIDs))
	for rows.Next() {
		var p Profile
		var customRaw sql.NullString
		if err := rows.Scan(&p.SDKAppID, &p.UserID, &p.Nick, &p.Avatar, &p.Gender, &p.Signature, &customRaw, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan profile: %w", err)
		}
		if customRaw.Valid && customRaw.String != "" {
			var m map[string]any
			if err := json.Unmarshal([]byte(customRaw.String), &m); err == nil {
				p.Custom = m
			}
		}
		out = append(out, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get profiles rows: %w", err)
	}
	return out, nil
}

// UpsertProfile 幂等写入或更新用户资料。
func (s *Store) UpsertProfile(ctx context.Context, p *Profile) error {
	var customVal any
	if p.Custom != nil {
		raw, err := json.Marshal(p.Custom)
		if err != nil {
			return fmt.Errorf("marshal profile custom: %w", err)
		}
		customVal = string(raw)
	}
	now := p.UpdatedAt.UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Microsecond)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO im_profiles (sdk_app_id, user_id, nick, avatar, gender, signature, custom, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
	nick = VALUES(nick),
	avatar = VALUES(avatar),
	gender = VALUES(gender),
	signature = VALUES(signature),
	custom = VALUES(custom),
	updated_at = VALUES(updated_at)`,
		p.SDKAppID, p.UserID, p.Nick, p.Avatar, p.Gender, p.Signature, customVal, now, now)
	if err != nil {
		return fmt.Errorf("upsert profile: %w", err)
	}
	return nil
}

// CreateFriendRequest 插入一条新的好友申请记录。
func (s *Store) CreateFriendRequest(ctx context.Context, req *FriendRequest) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO im_friend_requests (
	sdk_app_id, request_id, from_id, to_id, message, remark, status, expire_at, created_at, handled_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		req.SDKAppID, req.RequestID, req.FromID, req.ToID, req.Message, req.Remark,
		req.Status, req.ExpireAt.UTC(), req.CreatedAt.UTC())
	if err != nil {
		return fmt.Errorf("create friend request: %w", err)
	}
	return nil
}

// GetFriendRequest 按 request_id 查询好友申请；不存在时返回 (nil, nil)。
func (s *Store) GetFriendRequest(ctx context.Context, sdkAppID, requestID string) (*FriendRequest, error) {
	var r FriendRequest
	var handledAt sql.NullTime
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, request_id, from_id, to_id, message, remark, status, expire_at, created_at, handled_at
FROM im_friend_requests
WHERE sdk_app_id = ? AND request_id = ?
LIMIT 1`, sdkAppID, requestID).Scan(
		&r.SDKAppID, &r.RequestID, &r.FromID, &r.ToID, &r.Message, &r.Remark,
		&r.Status, &r.ExpireAt, &r.CreatedAt, &handledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get friend request: %w", err)
	}
	if handledAt.Valid {
		t := handledAt.Time.UTC()
		r.HandledAt = &t
	}
	return &r, nil
}

// ListFriendRequests 查询发给指定用户的好友申请列表（status 为空或 all 时返回全部状态）。
func (s *Store) ListFriendRequests(ctx context.Context, sdkAppID, toID, status string, limit int) ([]*FriendRequest, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if status != "" && status != "all" {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, request_id, from_id, to_id, message, remark, status, expire_at, created_at, handled_at
FROM im_friend_requests
WHERE sdk_app_id = ? AND to_id = ? AND status = ?
ORDER BY created_at DESC, id DESC
LIMIT ?`, sdkAppID, toID, status, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, request_id, from_id, to_id, message, remark, status, expire_at, created_at, handled_at
FROM im_friend_requests
WHERE sdk_app_id = ? AND to_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ?`, sdkAppID, toID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list friend requests: %w", err)
	}
	defer rows.Close()

	out := make([]*FriendRequest, 0, limit)
	for rows.Next() {
		var r FriendRequest
		var handledAt sql.NullTime
		if err := rows.Scan(
			&r.SDKAppID, &r.RequestID, &r.FromID, &r.ToID, &r.Message, &r.Remark,
			&r.Status, &r.ExpireAt, &r.CreatedAt, &handledAt); err != nil {
			return nil, fmt.Errorf("scan friend request: %w", err)
		}
		if handledAt.Valid {
			t := handledAt.Time.UTC()
			r.HandledAt = &t
		}
		out = append(out, &r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list friend requests rows: %w", err)
	}
	return out, nil
}

// AcceptFriendRequest 在短事务中将待处理申请置为 accepted 并按固定用户序双向写入好友关系。
func (s *Store) AcceptFriendRequest(ctx context.Context, sdkAppID, requestID, toID, toRemark string, now time.Time) (*FriendRequest, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("begin accept friend tx: %w", err)
	}
	defer func() {
		// 事务已提交时 Rollback 返回 sql.ErrTxDone，安全忽略。
		_ = tx.Rollback()
	}()

	var r FriendRequest
	var handledAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
SELECT sdk_app_id, request_id, from_id, to_id, message, remark, status, expire_at, created_at, handled_at
FROM im_friend_requests
WHERE sdk_app_id = ? AND request_id = ?
LIMIT 1 FOR UPDATE`, sdkAppID, requestID).Scan(
		&r.SDKAppID, &r.RequestID, &r.FromID, &r.ToID, &r.Message, &r.Remark,
		&r.Status, &r.ExpireAt, &r.CreatedAt, &handledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("lock friend request: %w", err)
	}
	if r.ToID != toID || r.Status != RequestPending {
		return &r, false, nil
	}

	utcNow := now.UTC().Truncate(time.Microsecond)
	if _, err := tx.ExecContext(ctx, `
UPDATE im_friend_requests
SET status = ?, handled_at = ?
WHERE sdk_app_id = ? AND request_id = ? AND status = ?`,
		RequestAccepted, utcNow, sdkAppID, requestID, RequestPending); err != nil {
		return nil, false, fmt.Errorf("update friend request accepted: %w", err)
	}

	// 按固定用户序写入两条双向好友关系，避免并发双向操作产生死锁。
	type pair struct {
		userID string
		peerID string
		remark string
	}
	p1 := pair{userID: r.FromID, peerID: r.ToID, remark: r.Remark}
	p2 := pair{userID: r.ToID, peerID: r.FromID, remark: toRemark}
	if p1.userID > p2.userID {
		p1, p2 = p2, p1
	}
	for _, p := range []pair{p1, p2} {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO im_relations (sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, 'normal', ?, ?)
ON DUPLICATE KEY UPDATE
	remark = VALUES(remark),
	status = 'normal',
	updated_at = VALUES(updated_at)`,
			sdkAppID, p.userID, p.peerID, RelationFriend, p.remark, utcNow, utcNow); err != nil {
			return nil, false, fmt.Errorf("upsert bidirectional friend: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit accept friend tx: %w", err)
	}
	r.Status = RequestAccepted
	r.HandledAt = &utcNow
	return &r, true, nil
}

// RejectFriendRequest 将待处理好友申请标记为 rejected。
func (s *Store) RejectFriendRequest(ctx context.Context, sdkAppID, requestID, toID string, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_friend_requests
SET status = ?, handled_at = ?
WHERE sdk_app_id = ? AND request_id = ? AND to_id = ? AND status = ?`,
		RequestRejected, now.UTC().Truncate(time.Microsecond), sdkAppID, requestID, toID, RequestPending)
	if err != nil {
		return false, fmt.Errorf("reject friend request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reject friend request rows: %w", err)
	}
	return n > 0, nil
}

// DeleteFriendBidirectional 在短事务中按固定用户序双向解除好友关系。
func (s *Store) DeleteFriendBidirectional(ctx context.Context, sdkAppID, userA, userB string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete friend tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	u1, u2 := userA, userB
	if u1 > u2 {
		u1, u2 = u2, u1
	}
	for _, pair := range [][2]string{{u1, u2}, {u2, u1}} {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM im_relations
WHERE sdk_app_id = ? AND user_id = ? AND peer_id = ? AND type = ?`,
			sdkAppID, pair[0], pair[1], RelationFriend); err != nil {
			return fmt.Errorf("delete friend relation: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete friend tx: %w", err)
	}
	return nil
}

// ListRelations 按 peer_id 游标分页查询指定类型的关系列表（多取 1 条用于判断 has_more）。
func (s *Store) ListRelations(ctx context.Context, sdkAppID, userID, relType, afterPeerID string, limit int) ([]*Relation, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if afterPeerID != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at
FROM im_relations
WHERE sdk_app_id = ? AND user_id = ? AND type = ? AND peer_id > ?
ORDER BY peer_id ASC
LIMIT ?`, sdkAppID, userID, relType, afterPeerID, limit+1)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at
FROM im_relations
WHERE sdk_app_id = ? AND user_id = ? AND type = ?
ORDER BY peer_id ASC
LIMIT ?`, sdkAppID, userID, relType, limit+1)
	}
	if err != nil {
		return nil, fmt.Errorf("list relations: %w", err)
	}
	defer rows.Close()

	out := make([]*Relation, 0, limit)
	for rows.Next() {
		var r Relation
		if err := rows.Scan(&r.SDKAppID, &r.UserID, &r.PeerID, &r.Type, &r.Remark, &r.Status, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan relation: %w", err)
		}
		out = append(out, &r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list relations rows: %w", err)
	}
	return out, nil
}

// AddBlacklist 幂等将目标用户加入黑名单。
func (s *Store) AddBlacklist(ctx context.Context, sdkAppID, userID, peerID string, now time.Time) error {
	utcNow := now.UTC().Truncate(time.Microsecond)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO im_relations (sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at)
VALUES (?, ?, ?, ?, '', 'normal', ?, ?)
ON DUPLICATE KEY UPDATE
	status = 'normal',
	updated_at = VALUES(updated_at)`,
		sdkAppID, userID, peerID, RelationBlacklist, utcNow, utcNow)
	if err != nil {
		return fmt.Errorf("add blacklist: %w", err)
	}
	return nil
}

// RemoveBlacklist 将目标用户移出黑名单。
func (s *Store) RemoveBlacklist(ctx context.Context, sdkAppID, userID, peerID string) error {
	_, err := s.db.ExecContext(ctx, `
DELETE FROM im_relations
WHERE sdk_app_id = ? AND user_id = ? AND peer_id = ? AND type = ?`,
		sdkAppID, userID, peerID, RelationBlacklist)
	if err != nil {
		return fmt.Errorf("remove blacklist: %w", err)
	}
	return nil
}

// IsBlocked 判断 userA 与 userB 之间任意方向是否存在生效黑名单关系（命中 uniq_app_user_peer_type 索引）。
func (s *Store) IsBlocked(ctx context.Context, sdkAppID, userA, userB string) (bool, error) {
	var hit int
	err := s.db.QueryRowContext(ctx, `
SELECT 1 FROM im_relations
WHERE sdk_app_id = ? AND type = ? AND (
	(user_id = ? AND peer_id = ?) OR (user_id = ? AND peer_id = ?)
)
LIMIT 1`, sdkAppID, RelationBlacklist, userA, userB, userB, userA).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check blacklist: %w", err)
	}
	return true, nil
}

// IsFriend 判断双方是否存在双向好友关系（检查 userA→userB 的 friend 行即可，写入时成对插入）。
func (s *Store) IsFriend(ctx context.Context, sdkAppID, userA, userB string) (bool, error) {
	var hit int
	err := s.db.QueryRowContext(ctx, `
SELECT 1 FROM im_relations
WHERE sdk_app_id = ? AND user_id = ? AND peer_id = ? AND type = ?
LIMIT 1`, sdkAppID, userA, userB, RelationFriend).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check friend: %w", err)
	}
	return true, nil
}
