package group

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
)

const (
	seqKeyFmt  = "seq:group:%s:%s"        // 群序列号：seq:group:{sdk_app_id}:{group_id}
	idemKeyFmt = "idem:group:%s:%s:%s:%s" // 幂等：idem:group:{sdk_app_id}:{group_id}:{from_id}:{client_msg_id}

	// RoamOlder 表示向更早消息方向拉取。
	RoamOlder = "older"
	// RoamNewer 表示向更新消息方向拉取。
	RoamNewer = "newer"

	statusNormal    = "normal"
	statusRevoked   = "revoked"
	statusDismissed = "dismissed"

	// RoleOwner 表示群主角色。
	RoleOwner = "Owner"
	// RoleAdmin 表示管理员角色（S6 预留，权限等同群主子集）。
	RoleAdmin = "Admin"
	// RoleMember 表示普通成员。
	RoleMember = "Member"

	// TypeWork 表示好友工作群类型（S6 唯一实现）。
	TypeWork = "Work"

	mysqlErrDuplicateEntry uint16 = 1062
)

var (
	// ErrDuplicateKey 表示 MySQL 唯一索引冲突（错误码 1062）。
	ErrDuplicateKey = errors.New("duplicate key")

	incrIfExistsScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 1 then
	return redis.call("INCR", KEYS[1])
end
return 0
`)

	initAndIncrScript = redis.NewScript(`
redis.call("SETNX", KEYS[1], ARGV[1])
return redis.call("INCR", KEYS[1])
`)
)

// Group 表示 im_groups 表中的群实体。
type Group struct {
	SDKAppID     string         `json:"sdk_app_id"`
	GroupID      string         `json:"group_id"`
	Type         string         `json:"type"`
	Name         string         `json:"name"`
	OwnerID      string         `json:"owner_id"`
	Notification string         `json:"notification"`
	FaceURL      string         `json:"face_url"`
	MaxMember    int            `json:"max_member"`
	ApplyMode    string         `json:"apply_mode"`
	InviteMode   string         `json:"invite_mode"`
	Custom       map[string]any `json:"custom,omitempty"`
	MsgSeq       int64          `json:"msg_seq"`
	Status       string         `json:"status"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DismissedAt  *time.Time     `json:"dismissed_at,omitempty"`
}

// Member 表示 im_group_members 表中的成员实体。
type Member struct {
	SDKAppID        string    `json:"sdk_app_id"`
	GroupID         string    `json:"group_id"`
	UserID          string    `json:"user_id"`
	Role            string    `json:"role"`
	MuteUntil       int64     `json:"mute_until"`
	NicknameInGroup string    `json:"nickname_in_group"`
	JoinTime        time.Time `json:"join_time"`
}

// Message 表示 im_group_messages 表中的群消息实体。
type Message struct {
	SDKAppID    string         `json:"sdk_app_id"`
	GroupID     string         `json:"group_id"`
	MsgID       string         `json:"msg_id"`
	ClientMsgID string         `json:"client_msg_id"`
	FromID      string         `json:"from_id"`
	MsgSeq      int64          `json:"msg_seq"`
	MsgType     int            `json:"msg_type"`
	Content     map[string]any `json:"content"`
	Status      string         `json:"status"`
	CreatedAt   time.Time      `json:"created_at"`
	RevokedAt   *time.Time     `json:"revoked_at,omitempty"`
}

// IdemResult 表示缓存在 Redis 中的群消息幂等命中结果。
type IdemResult struct {
	MsgID     string    `json:"msg_id"`
	MsgSeq    int64     `json:"msg_seq"`
	CreatedAt time.Time `json:"created_at"`
}

// GroupListItem 表示「我的群」列表单项（含成员角色）。
type GroupListItem struct {
	Group
	Role        string `json:"role"`
	MemberCount int    `json:"member_count"`
}

// Store 封装 Work 群资料、成员与消息在 MySQL / Redis 中的持久化操作（S6）。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建群存储实例。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// CreateGroup 在事务中创建群并写入初始成员（含群主）。
func (s *Store) CreateGroup(ctx context.Context, g *Group, members []*Member) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create group: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	customJSON, err := marshalJSONOrNull(g.Custom)
	if err != nil {
		return fmt.Errorf("marshal group custom: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO im_groups (
	sdk_app_id, group_id, type, name, owner_id, notification, face_url,
	max_member, apply_mode, invite_mode, custom, msg_seq, status, created_at, updated_at, dismissed_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.SDKAppID, g.GroupID, g.Type, g.Name, g.OwnerID, g.Notification, g.FaceURL,
		g.MaxMember, g.ApplyMode, g.InviteMode, customJSON, g.MsgSeq, g.Status,
		g.CreatedAt.UTC(), g.UpdatedAt.UTC(), g.DismissedAt,
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry {
			return fmt.Errorf("insert group: %w", ErrDuplicateKey)
		}
		return fmt.Errorf("insert group: %w", err)
	}
	for _, m := range members {
		if err := insertMemberTx(ctx, tx, m); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit create group: %w", err)
	}
	return nil
}

func insertMemberTx(ctx context.Context, tx *sql.Tx, m *Member) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO im_group_members (
	sdk_app_id, group_id, user_id, role, mute_until, nickname_in_group, join_time
) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.SDKAppID, m.GroupID, m.UserID, m.Role, m.MuteUntil, m.NicknameInGroup, m.JoinTime.UTC(),
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry {
			return fmt.Errorf("insert member: %w", ErrDuplicateKey)
		}
		return fmt.Errorf("insert member: %w", err)
	}
	return nil
}

// GetGroup 按 (sdk_app_id, group_id) 查询群；未命中返回 (nil, nil)。
func (s *Store) GetGroup(ctx context.Context, sdkAppID, groupID string) (*Group, error) {
	var (
		g         Group
		customRaw []byte
		createdAt time.Time
		updatedAt time.Time
		dismissed sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, group_id, type, name, owner_id, notification, face_url,
       max_member, apply_mode, invite_mode, custom, msg_seq, status, created_at, updated_at, dismissed_at
FROM im_groups
WHERE sdk_app_id = ? AND group_id = ?
LIMIT 1`, sdkAppID, groupID,
	).Scan(
		&g.SDKAppID, &g.GroupID, &g.Type, &g.Name, &g.OwnerID, &g.Notification, &g.FaceURL,
		&g.MaxMember, &g.ApplyMode, &g.InviteMode, &customRaw, &g.MsgSeq, &g.Status,
		&createdAt, &updatedAt, &dismissed,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get group: %w", err)
	}
	if err := unmarshalJSONMap(customRaw, &g.Custom); err != nil {
		return nil, err
	}
	g.CreatedAt = createdAt.UTC()
	g.UpdatedAt = updatedAt.UTC()
	if dismissed.Valid {
		t := dismissed.Time.UTC()
		g.DismissedAt = &t
	}
	return &g, nil
}

// DismissGroup 将群标记为已解散并清空成员（事务）。
func (s *Store) DismissGroup(ctx context.Context, sdkAppID, groupID string, now time.Time) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin dismiss group: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
UPDATE im_groups
SET status = ?, updated_at = ?, dismissed_at = ?
WHERE sdk_app_id = ? AND group_id = ? AND status = ?`,
		statusDismissed, now.UTC(), now.UTC(), sdkAppID, groupID, statusNormal,
	)
	if err != nil {
		return 0, fmt.Errorf("dismiss group: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("dismiss group rows: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM im_group_members WHERE sdk_app_id = ? AND group_id = ?`,
		sdkAppID, groupID,
	); err != nil {
		return 0, fmt.Errorf("clear members on dismiss: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit dismiss group: %w", err)
	}
	return n, nil
}

// AddMembers 批量加入成员；遇唯一键冲突返回 ErrDuplicateKey。
func (s *Store) AddMembers(ctx context.Context, members []*Member) error {
	if len(members) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin add members: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range members {
		if err := insertMemberTx(ctx, tx, m); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit add members: %w", err)
	}
	return nil
}

// RemoveMember 移除单个成员，返回受影响行数。
func (s *Store) RemoveMember(ctx context.Context, sdkAppID, groupID, userID string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
DELETE FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?`,
		sdkAppID, groupID, userID,
	)
	if err != nil {
		return 0, fmt.Errorf("remove member: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("remove member rows: %w", err)
	}
	return n, nil
}

// GetMember 查询单个成员；未命中返回 (nil, nil)。
func (s *Store) GetMember(ctx context.Context, sdkAppID, groupID, userID string) (*Member, error) {
	var (
		m        Member
		joinTime time.Time
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, group_id, user_id, role, mute_until, nickname_in_group, join_time
FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?
LIMIT 1`, sdkAppID, groupID, userID,
	).Scan(&m.SDKAppID, &m.GroupID, &m.UserID, &m.Role, &m.MuteUntil, &m.NicknameInGroup, &joinTime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get member: %w", err)
	}
	m.JoinTime = joinTime.UTC()
	return &m, nil
}

// CountMembers 统计群当前成员数。
func (s *Store) CountMembers(ctx context.Context, sdkAppID, groupID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ?`, sdkAppID, groupID,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count members: %w", err)
	}
	return n, nil
}

// ListMemberIDs 返回群全部成员 user_id（小群写扩散用；上限由调用方保证群规模）。
func (s *Store) ListMemberIDs(ctx context.Context, sdkAppID, groupID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT user_id FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ?
ORDER BY join_time ASC, user_id ASC
LIMIT 5000`, sdkAppID, groupID,
	)
	if err != nil {
		return nil, fmt.Errorf("list member ids: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, 64)
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("scan member id: %w", err)
		}
		out = append(out, uid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate member ids: %w", err)
	}
	return out, nil
}

// ListMembers 分页拉取成员列表；cursor 为上一页末位 user_id（空表示从头）。
func (s *Store) ListMembers(ctx context.Context, sdkAppID, groupID, cursor string, limit int) ([]*Member, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("list members: invalid limit %d", limit)
	}
	fetchLimit := limit + 1
	var (
		rows *sql.Rows
		err  error
	)
	if cursor == "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, group_id, user_id, role, mute_until, nickname_in_group, join_time
FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ?
ORDER BY join_time ASC, user_id ASC
LIMIT ?`, sdkAppID, groupID, fetchLimit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, group_id, user_id, role, mute_until, nickname_in_group, join_time
FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ?
  AND (join_time, user_id) > (
    SELECT join_time, user_id FROM im_group_members
    WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?
    LIMIT 1
  )
ORDER BY join_time ASC, user_id ASC
LIMIT ?`, sdkAppID, groupID, sdkAppID, groupID, cursor, fetchLimit)
	}
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer rows.Close()
	return scanMembers(rows, fetchLimit)
}

// ListUserGroups 分页拉取用户已加入且未解散的群。
func (s *Store) ListUserGroups(ctx context.Context, sdkAppID, userID, cursor string, limit int) ([]*GroupListItem, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("list user groups: invalid limit %d", limit)
	}
	fetchLimit := limit + 1
	var (
		rows *sql.Rows
		err  error
	)
	if cursor == "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT g.sdk_app_id, g.group_id, g.type, g.name, g.owner_id, g.notification, g.face_url,
       g.max_member, g.apply_mode, g.invite_mode, g.custom, g.msg_seq, g.status,
       g.created_at, g.updated_at, g.dismissed_at, m.role,
       (SELECT COUNT(*) FROM im_group_members gm WHERE gm.sdk_app_id = g.sdk_app_id AND gm.group_id = g.group_id) AS member_count
FROM im_group_members m
INNER JOIN im_groups g ON g.sdk_app_id = m.sdk_app_id AND g.group_id = m.group_id
WHERE m.sdk_app_id = ? AND m.user_id = ? AND g.status = ?
ORDER BY m.join_time DESC, g.group_id DESC
LIMIT ?`, sdkAppID, userID, statusNormal, fetchLimit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT g.sdk_app_id, g.group_id, g.type, g.name, g.owner_id, g.notification, g.face_url,
       g.max_member, g.apply_mode, g.invite_mode, g.custom, g.msg_seq, g.status,
       g.created_at, g.updated_at, g.dismissed_at, m.role,
       (SELECT COUNT(*) FROM im_group_members gm WHERE gm.sdk_app_id = g.sdk_app_id AND gm.group_id = g.group_id) AS member_count
FROM im_group_members m
INNER JOIN im_groups g ON g.sdk_app_id = m.sdk_app_id AND g.group_id = m.group_id
WHERE m.sdk_app_id = ? AND m.user_id = ? AND g.status = ?
  AND (m.join_time, g.group_id) < (
    SELECT m2.join_time, m2.group_id FROM im_group_members m2
    WHERE m2.sdk_app_id = ? AND m2.user_id = ? AND m2.group_id = ?
    LIMIT 1
  )
ORDER BY m.join_time DESC, g.group_id DESC
LIMIT ?`, sdkAppID, userID, statusNormal, sdkAppID, userID, cursor, fetchLimit)
	}
	if err != nil {
		return nil, fmt.Errorf("list user groups: %w", err)
	}
	defer rows.Close()

	out := make([]*GroupListItem, 0, fetchLimit)
	for rows.Next() {
		var (
			item      GroupListItem
			customRaw []byte
			createdAt time.Time
			updatedAt time.Time
			dismissed sql.NullTime
		)
		if err := rows.Scan(
			&item.SDKAppID, &item.GroupID, &item.Type, &item.Name, &item.OwnerID, &item.Notification, &item.FaceURL,
			&item.MaxMember, &item.ApplyMode, &item.InviteMode, &customRaw, &item.MsgSeq, &item.Status,
			&createdAt, &updatedAt, &dismissed, &item.Role, &item.MemberCount,
		); err != nil {
			return nil, fmt.Errorf("scan user group: %w", err)
		}
		if err := unmarshalJSONMap(customRaw, &item.Custom); err != nil {
			return nil, err
		}
		item.CreatedAt = createdAt.UTC()
		item.UpdatedAt = updatedAt.UTC()
		if dismissed.Valid {
			t := dismissed.Time.UTC()
			item.DismissedAt = &t
		}
		cp := item
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user groups: %w", err)
	}
	return out, nil
}

// SetMuteUntil 更新成员禁言截止时间。
func (s *Store) SetMuteUntil(ctx context.Context, sdkAppID, groupID, userID string, muteUntil int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_group_members
SET mute_until = ?
WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?`,
		muteUntil, sdkAppID, groupID, userID,
	)
	if err != nil {
		return 0, fmt.Errorf("set mute until: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("set mute until rows: %w", err)
	}
	return n, nil
}

// NextSeq 为群分配严格单调递增的 msg_seq。
func (s *Store) NextSeq(ctx context.Context, sdkAppID, groupID string) (int64, error) {
	key := fmt.Sprintf(seqKeyFmt, sdkAppID, groupID)
	seq, err := incrIfExistsScript.Run(ctx, s.rdb, []string{key}).Int64()
	if err != nil {
		return 0, fmt.Errorf("incr group seq: %w", err)
	}
	if seq > 0 {
		return seq, nil
	}
	maxSeq, err := s.maxSeqFromMySQL(ctx, sdkAppID, groupID)
	if err != nil {
		return 0, fmt.Errorf("load max group seq: %w", err)
	}
	seq, err = initAndIncrScript.Run(ctx, s.rdb, []string{key}, maxSeq).Int64()
	if err != nil {
		return 0, fmt.Errorf("init and incr group seq: %w", err)
	}
	return seq, nil
}

func (s *Store) maxSeqFromMySQL(ctx context.Context, sdkAppID, groupID string) (int64, error) {
	var maxSeq int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(msg_seq), 0) FROM im_group_messages WHERE sdk_app_id = ? AND group_id = ?`,
		sdkAppID, groupID,
	).Scan(&maxSeq)
	if err != nil {
		return 0, err
	}
	return maxSeq, nil
}

// InsertMessage 写入群消息；唯一键冲突返回 ErrDuplicateKey。
func (s *Store) InsertMessage(ctx context.Context, msg *Message) error {
	contentJSON, err := json.Marshal(msg.Content)
	if err != nil {
		return fmt.Errorf("marshal group message content: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_group_messages (
	sdk_app_id, group_id, msg_id, client_msg_id, from_id,
	msg_seq, msg_type, content, status, created_at, revoked_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.SDKAppID, msg.GroupID, msg.MsgID, msg.ClientMsgID, msg.FromID,
		msg.MsgSeq, msg.MsgType, contentJSON, msg.Status, msg.CreatedAt.UTC(), msg.RevokedAt,
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry {
			return fmt.Errorf("insert group message: %w", ErrDuplicateKey)
		}
		return fmt.Errorf("insert group message: %w", err)
	}
	return nil
}

// FindByClientMsgID 按幂等键回查群消息；未命中返回 (nil, nil)。
func (s *Store) FindByClientMsgID(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*Message, error) {
	return s.scanOneMessage(ctx, `
SELECT sdk_app_id, group_id, msg_id, client_msg_id, from_id,
       msg_seq, msg_type, content, status, created_at, revoked_at
FROM im_group_messages
WHERE sdk_app_id = ? AND group_id = ? AND from_id = ? AND client_msg_id = ?
LIMIT 1`, sdkAppID, groupID, fromID, clientMsgID)
}

// FindByMsgID 按 msg_id 精确定位群消息；未命中返回 (nil, nil)。
func (s *Store) FindByMsgID(ctx context.Context, sdkAppID, msgID string) (*Message, error) {
	return s.scanOneMessage(ctx, `
SELECT sdk_app_id, group_id, msg_id, client_msg_id, from_id,
       msg_seq, msg_type, content, status, created_at, revoked_at
FROM im_group_messages
WHERE sdk_app_id = ? AND msg_id = ?
LIMIT 1`, sdkAppID, msgID)
}

func (s *Store) scanOneMessage(ctx context.Context, query string, args ...any) (*Message, error) {
	var (
		msg        Message
		contentRaw []byte
		createdAt  time.Time
		revokedAt  sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&msg.SDKAppID, &msg.GroupID, &msg.MsgID, &msg.ClientMsgID, &msg.FromID,
		&msg.MsgSeq, &msg.MsgType, &contentRaw, &msg.Status, &createdAt, &revokedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan group message: %w", err)
	}
	if err := json.Unmarshal(contentRaw, &msg.Content); err != nil {
		return nil, fmt.Errorf("unmarshal group message content: %w", err)
	}
	msg.CreatedAt = createdAt.UTC()
	if revokedAt.Valid {
		t := revokedAt.Time.UTC()
		msg.RevokedAt = &t
	}
	return &msg, nil
}

// ListByGroupSeq 按群游标分页拉取消息；实际 LIMIT=limit+1 供 has_more 判断。
func (s *Store) ListByGroupSeq(ctx context.Context, sdkAppID, groupID string, lastSeq int64, limit int, direction string) ([]*Message, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("list by group seq: invalid limit %d", limit)
	}
	fetchLimit := limit + 1
	var (
		rows *sql.Rows
		err  error
	)
	switch direction {
	case RoamNewer:
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, group_id, msg_id, client_msg_id, from_id,
       msg_seq, msg_type, content, status, created_at, revoked_at
FROM im_group_messages
WHERE sdk_app_id = ? AND group_id = ? AND msg_seq > ?
ORDER BY msg_seq ASC
LIMIT ?`, sdkAppID, groupID, lastSeq, fetchLimit)
	default:
		upper := lastSeq
		if upper <= 0 {
			upper = 1<<63 - 1
		}
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, group_id, msg_id, client_msg_id, from_id,
       msg_seq, msg_type, content, status, created_at, revoked_at
FROM im_group_messages
WHERE sdk_app_id = ? AND group_id = ? AND msg_seq < ?
ORDER BY msg_seq DESC
LIMIT ?`, sdkAppID, groupID, upper, fetchLimit)
	}
	if err != nil {
		return nil, fmt.Errorf("list by group seq: %w", err)
	}
	defer rows.Close()

	out := make([]*Message, 0, fetchLimit)
	for rows.Next() {
		var (
			msg        Message
			contentRaw []byte
			createdAt  time.Time
			revokedAt  sql.NullTime
		)
		if err := rows.Scan(
			&msg.SDKAppID, &msg.GroupID, &msg.MsgID, &msg.ClientMsgID, &msg.FromID,
			&msg.MsgSeq, &msg.MsgType, &contentRaw, &msg.Status, &createdAt, &revokedAt,
		); err != nil {
			return nil, fmt.Errorf("scan group roam row: %w", err)
		}
		if err := json.Unmarshal(contentRaw, &msg.Content); err != nil {
			return nil, fmt.Errorf("unmarshal group roam content: %w", err)
		}
		msg.CreatedAt = createdAt.UTC()
		if revokedAt.Valid {
			t := revokedAt.Time.UTC()
			msg.RevokedAt = &t
		}
		cp := msg
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate group roam rows: %w", err)
	}
	return out, nil
}

// MarkRevoked 将群消息标记为撤回；仅 status=normal 时成功。
func (s *Store) MarkRevoked(ctx context.Context, sdkAppID, msgID string, revokedAt time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_group_messages
SET status = ?, revoked_at = ?
WHERE sdk_app_id = ? AND msg_id = ? AND status = ?`,
		statusRevoked, revokedAt.UTC(), sdkAppID, msgID, statusNormal,
	)
	if err != nil {
		return 0, fmt.Errorf("mark group revoked: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("mark group revoked rows: %w", err)
	}
	return n, nil
}

func idemKey(sdkAppID, groupID, fromID, clientMsgID string) string {
	return fmt.Sprintf(idemKeyFmt, sdkAppID, groupID, fromID, clientMsgID)
}

// GetIdem 查询群消息 Redis 幂等缓存。
func (s *Store) GetIdem(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*IdemResult, error) {
	val, err := s.rdb.Get(ctx, idemKey(sdkAppID, groupID, fromID, clientMsgID)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get group idem: %w", err)
	}
	var res IdemResult
	if err := json.Unmarshal([]byte(val), &res); err != nil {
		return nil, fmt.Errorf("unmarshal group idem: %w", err)
	}
	return &res, nil
}

// SetIdem 写入群消息 Redis 幂等缓存。
func (s *Store) SetIdem(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string, res IdemResult, ttl time.Duration) error {
	data, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("marshal group idem: %w", err)
	}
	if err := s.rdb.Set(ctx, idemKey(sdkAppID, groupID, fromID, clientMsgID), data, ttl).Err(); err != nil {
		return fmt.Errorf("set group idem: %w", err)
	}
	return nil
}

func scanMembers(rows *sql.Rows, capHint int) ([]*Member, error) {
	out := make([]*Member, 0, capHint)
	for rows.Next() {
		var (
			m        Member
			joinTime time.Time
		)
		if err := rows.Scan(&m.SDKAppID, &m.GroupID, &m.UserID, &m.Role, &m.MuteUntil, &m.NicknameInGroup, &joinTime); err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		m.JoinTime = joinTime.UTC()
		cp := m
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate members: %w", err)
	}
	return out, nil
}

func marshalJSONOrNull(v map[string]any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func unmarshalJSONMap(raw []byte, dst *map[string]any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("unmarshal json map: %w", err)
	}
	return nil
}

// NormalizeUserIDs 去重、去空并校验 ID 不含冒号，保持首次出现顺序。
func NormalizeUserIDs(ids []string) ([]string, bool) {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, ":") {
			return nil, false
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, true
}
