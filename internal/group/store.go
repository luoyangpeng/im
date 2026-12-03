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
	seqKeyFmt  = "seq:group:%s:%s"        // Ã§Â¾Â¤Ã¥ÂºÂÃ¥ÂÂÃ¥ÂÂ·Ã¯Â¼Âseq:group:{sdk_app_id}:{group_id}
	idemKeyFmt = "idem:group:%s:%s:%s:%s" // Ã¥Â¹ÂÃ§Â­ÂÃ¯Â¼Âidem:group:{sdk_app_id}:{group_id}:{from_id}:{client_msg_id}

	// RoamOlder Ã¨Â¡Â¨Ã§Â¤ÂºÃ¥ÂÂÃ¦ÂÂ´Ã¦ÂÂ©Ã¦Â¶ÂÃ¦ÂÂ¯Ã¦ÂÂ¹Ã¥ÂÂÃ¦ÂÂÃ¥ÂÂÃ£ÂÂ
	RoamOlder = "older"
	// RoamNewer Ã¨Â¡Â¨Ã§Â¤ÂºÃ¥ÂÂÃ¦ÂÂ´Ã¦ÂÂ°Ã¦Â¶ÂÃ¦ÂÂ¯Ã¦ÂÂ¹Ã¥ÂÂÃ¦ÂÂÃ¥ÂÂÃ£ÂÂ
	RoamNewer = "newer"

	statusNormal    = "normal"
	statusRevoked   = "revoked"
	statusDismissed = "dismissed"

	// RoleOwner è¡¨ç¤ºç¾¤ä¸»è§è²ã
	RoleOwner = "Owner"
	// RoleAdmin è¡¨ç¤ºç®¡çåè§è²ã
	RoleAdmin = "Admin"
	// RoleMember è¡¨ç¤ºæ®éæåã
	RoleMember = "Member"

	// TypeWork è¡¨ç¤ºå¥½åå·¥ä½ç¾¤ã
	TypeWork = "Work"
	// TypePublic è¡¨ç¤ºéçäººç¤¾äº¤ç¾¤ï¼å¥ç¾¤éå®¡æ¹ï¼ã
	TypePublic = "Public"
	// TypeMeeting è¡¨ç¤ºä¼è®®ç¾¤ï¼èªç±è¿åºï¼å¯çå¥ç¾¤ååå²ï¼ã
	TypeMeeting = "Meeting"
	// TypeAVChatRoom è¡¨ç¤ºç´æ­ç¾¤ï¼å¼±æä¹åï¼ä»å®æ¶å¹¿æ­ï¼ã
	TypeAVChatRoom = "AVChatRoom"

	// ApplyModeFree è¡¨ç¤ºåå®¡æ¹å¥ç¾¤ã
	ApplyModeFree = "free"
	// ApplyModeNeedApprove è¡¨ç¤ºéç¾¤ä¸»/ç®¡çåå®¡æ¹ã
	ApplyModeNeedApprove = "need_approve"

	// InviteModeMember è¡¨ç¤ºä»»ææåå¯éè¯·ã
	InviteModeMember = "member"
	// InviteModeAdminOnly è¡¨ç¤ºä»ç¾¤ä¸»/ç®¡çåå¯éè¯·ã
	InviteModeAdminOnly = "admin_only"

	// JoinPending è¡¨ç¤ºå¥ç¾¤ç³è¯·å¾å¤çã
	JoinPending = "pending"
	// JoinAccepted è¡¨ç¤ºå¥ç¾¤ç³è¯·å·²åæã
	JoinAccepted = "accepted"
	// JoinRejected è¡¨ç¤ºå¥ç¾¤ç³è¯·å·²æç»ã
	JoinRejected = "rejected"

	mysqlErrDuplicateEntry uint16 = 1062
)

var (
	// ErrDuplicateKey Ã¨Â¡Â¨Ã§Â¤Âº MySQL Ã¥ÂÂ¯Ã¤Â¸ÂÃ§Â´Â¢Ã¥Â¼ÂÃ¥ÂÂ²Ã§ÂªÂÃ¯Â¼ÂÃ©ÂÂÃ¨Â¯Â¯Ã§Â Â 1062Ã¯Â¼ÂÃ£ÂÂ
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

// Group Ã¨Â¡Â¨Ã§Â¤Âº im_groups Ã¨Â¡Â¨Ã¤Â¸Â­Ã§ÂÂÃ§Â¾Â¤Ã¥Â®ÂÃ¤Â½ÂÃ£ÂÂ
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

// Member Ã¨Â¡Â¨Ã§Â¤Âº im_group_members Ã¨Â¡Â¨Ã¤Â¸Â­Ã§ÂÂÃ¦ÂÂÃ¥ÂÂÃ¥Â®ÂÃ¤Â½ÂÃ£ÂÂ
type Member struct {
	SDKAppID        string    `json:"sdk_app_id"`
	GroupID         string    `json:"group_id"`
	UserID          string    `json:"user_id"`
	Role            string    `json:"role"`
	MuteUntil       int64     `json:"mute_until"`
	NicknameInGroup string    `json:"nickname_in_group"`
	JoinTime        time.Time `json:"join_time"`
}

// Message Ã¨Â¡Â¨Ã§Â¤Âº im_group_messages Ã¨Â¡Â¨Ã¤Â¸Â­Ã§ÂÂÃ§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯Ã¥Â®ÂÃ¤Â½ÂÃ£ÂÂ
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

// IdemResult Ã¨Â¡Â¨Ã§Â¤ÂºÃ§Â¼ÂÃ¥Â­ÂÃ¥ÂÂ¨ Redis Ã¤Â¸Â­Ã§ÂÂÃ§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯Ã¥Â¹ÂÃ§Â­ÂÃ¥ÂÂ½Ã¤Â¸Â­Ã§Â»ÂÃ¦ÂÂÃ£ÂÂ
type IdemResult struct {
	MsgID     string    `json:"msg_id"`
	MsgSeq    int64     `json:"msg_seq"`
	CreatedAt time.Time `json:"created_at"`
}

// GroupListItem Ã¨Â¡Â¨Ã§Â¤ÂºÃ£ÂÂÃ¦ÂÂÃ§ÂÂÃ§Â¾Â¤Ã£ÂÂÃ¥ÂÂÃ¨Â¡Â¨Ã¥ÂÂÃ©Â¡Â¹Ã¯Â¼ÂÃ¥ÂÂ«Ã¦ÂÂÃ¥ÂÂÃ¨Â§ÂÃ¨ÂÂ²Ã¯Â¼ÂÃ£ÂÂ
type GroupListItem struct {
	Group
	Role        string `json:"role"`
	MemberCount int    `json:"member_count"`
}

// JoinRequest 表示 im_group_join_requests 表中的入群申请实体。
type JoinRequest struct {
	SDKAppID  string     `json:"sdk_app_id"`
	RequestID string     `json:"request_id"`
	GroupID   string     `json:"group_id"`
	FromID    string     `json:"from_id"`
	Message   string     `json:"message"`
	Status    string     `json:"status"`
	HandledBy string     `json:"handled_by,omitempty"`
	ExpireAt  time.Time  `json:"expire_at"`
	CreatedAt time.Time  `json:"created_at"`
	HandledAt *time.Time `json:"handled_at,omitempty"`
}

// Store 封装群资料、成员与消息在 MySQL / Redis 中的持久化操作。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore Ã¥ÂÂÃ¥Â»ÂºÃ§Â¾Â¤Ã¥Â­ÂÃ¥ÂÂ¨Ã¥Â®ÂÃ¤Â¾ÂÃ£ÂÂ
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// CreateGroup Ã¥ÂÂ¨Ã¤ÂºÂÃ¥ÂÂ¡Ã¤Â¸Â­Ã¥ÂÂÃ¥Â»ÂºÃ§Â¾Â¤Ã¥Â¹Â¶Ã¥ÂÂÃ¥ÂÂ¥Ã¥ÂÂÃ¥Â§ÂÃ¦ÂÂÃ¥ÂÂÃ¯Â¼ÂÃ¥ÂÂ«Ã§Â¾Â¤Ã¤Â¸Â»Ã¯Â¼ÂÃ£ÂÂ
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

// GetGroup Ã¦ÂÂ (sdk_app_id, group_id) Ã¦ÂÂ¥Ã¨Â¯Â¢Ã§Â¾Â¤Ã¯Â¼ÂÃ¦ÂÂªÃ¥ÂÂ½Ã¤Â¸Â­Ã¨Â¿ÂÃ¥ÂÂ (nil, nil)Ã£ÂÂ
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

// DismissGroup Ã¥Â°ÂÃ§Â¾Â¤Ã¦Â ÂÃ¨Â®Â°Ã¤Â¸ÂºÃ¥Â·Â²Ã¨Â§Â£Ã¦ÂÂ£Ã¥Â¹Â¶Ã¦Â¸ÂÃ§Â©ÂºÃ¦ÂÂÃ¥ÂÂÃ¯Â¼ÂÃ¤ÂºÂÃ¥ÂÂ¡Ã¯Â¼ÂÃ£ÂÂ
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

// AddMembers Ã¦ÂÂ¹Ã©ÂÂÃ¥ÂÂ Ã¥ÂÂ¥Ã¦ÂÂÃ¥ÂÂÃ¯Â¼ÂÃ©ÂÂÃ¥ÂÂ¯Ã¤Â¸ÂÃ©ÂÂ®Ã¥ÂÂ²Ã§ÂªÂÃ¨Â¿ÂÃ¥ÂÂ ErrDuplicateKeyÃ£ÂÂ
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

// RemoveMember Ã§Â§Â»Ã©ÂÂ¤Ã¥ÂÂÃ¤Â¸ÂªÃ¦ÂÂÃ¥ÂÂÃ¯Â¼ÂÃ¨Â¿ÂÃ¥ÂÂÃ¥ÂÂÃ¥Â½Â±Ã¥ÂÂÃ¨Â¡ÂÃ¦ÂÂ°Ã£ÂÂ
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

// GetMember Ã¦ÂÂ¥Ã¨Â¯Â¢Ã¥ÂÂÃ¤Â¸ÂªÃ¦ÂÂÃ¥ÂÂÃ¯Â¼ÂÃ¦ÂÂªÃ¥ÂÂ½Ã¤Â¸Â­Ã¨Â¿ÂÃ¥ÂÂ (nil, nil)Ã£ÂÂ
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

// CountMembers Ã§Â»ÂÃ¨Â®Â¡Ã§Â¾Â¤Ã¥Â½ÂÃ¥ÂÂÃ¦ÂÂÃ¥ÂÂÃ¦ÂÂ°Ã£ÂÂ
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

// ListMemberIDs Ã¨Â¿ÂÃ¥ÂÂÃ§Â¾Â¤Ã¥ÂÂ¨Ã©ÂÂ¨Ã¦ÂÂÃ¥ÂÂ user_idÃ¯Â¼ÂÃ¥Â°ÂÃ§Â¾Â¤Ã¥ÂÂÃ¦ÂÂ©Ã¦ÂÂ£Ã§ÂÂ¨Ã¯Â¼ÂÃ¤Â¸ÂÃ©ÂÂÃ§ÂÂ±Ã¨Â°ÂÃ§ÂÂ¨Ã¦ÂÂ¹Ã¤Â¿ÂÃ¨Â¯ÂÃ§Â¾Â¤Ã¨Â§ÂÃ¦Â¨Â¡Ã¯Â¼ÂÃ£ÂÂ
func (s *Store) ListMemberIDs(ctx context.Context, sdkAppID, groupID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT user_id FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ?
ORDER BY join_time ASC, user_id ASC
LIMIT 100000`, sdkAppID, groupID,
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

// ListMembers Ã¥ÂÂÃ©Â¡ÂµÃ¦ÂÂÃ¥ÂÂÃ¦ÂÂÃ¥ÂÂÃ¥ÂÂÃ¨Â¡Â¨Ã¯Â¼Âcursor Ã¤Â¸ÂºÃ¤Â¸ÂÃ¤Â¸ÂÃ©Â¡ÂµÃ¦ÂÂ«Ã¤Â½Â user_idÃ¯Â¼ÂÃ§Â©ÂºÃ¨Â¡Â¨Ã§Â¤ÂºÃ¤Â»ÂÃ¥Â¤Â´Ã¯Â¼ÂÃ£ÂÂ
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

// ListUserGroups Ã¥ÂÂÃ©Â¡ÂµÃ¦ÂÂÃ¥ÂÂÃ§ÂÂ¨Ã¦ÂÂ·Ã¥Â·Â²Ã¥ÂÂ Ã¥ÂÂ¥Ã¤Â¸ÂÃ¦ÂÂªÃ¨Â§Â£Ã¦ÂÂ£Ã§ÂÂÃ§Â¾Â¤Ã£ÂÂ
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

// ListGroupsByApp 按租户分页列出群（Admin）；cursor 为上一页末条 group_id。
func (s *Store) ListGroupsByApp(ctx context.Context, sdkAppID string, f AdminListFilter) ([]*GroupListItem, error) {
	if f.Limit <= 0 {
		return nil, fmt.Errorf("list groups by app: invalid limit %d", f.Limit)
	}
	fetchLimit := f.Limit + 1
	args := []any{sdkAppID}
	var b strings.Builder
	b.WriteString(`
SELECT g.sdk_app_id, g.group_id, g.type, g.name, g.owner_id, g.notification, g.face_url,
       g.max_member, g.apply_mode, g.invite_mode, g.custom, g.msg_seq, g.status,
       g.created_at, g.updated_at, g.dismissed_at, '' AS role,
       (SELECT COUNT(*) FROM im_group_members gm WHERE gm.sdk_app_id = g.sdk_app_id AND gm.group_id = g.group_id) AS member_count
FROM im_groups g
WHERE g.sdk_app_id = ?`)
	if f.Status != "" && f.Status != "all" {
		b.WriteString(` AND g.status = ?`)
		args = append(args, f.Status)
	}
	if f.Type != "" {
		b.WriteString(` AND g.type = ?`)
		args = append(args, f.Type)
	}
	if f.OwnerID != "" {
		b.WriteString(` AND g.owner_id = ?`)
		args = append(args, f.OwnerID)
	}
	if f.Query != "" {
		like := f.Query + "%"
		b.WriteString(` AND (g.group_id LIKE ? OR g.name LIKE ?)`)
		args = append(args, like, like)
	}
	if f.Cursor != "" {
		b.WriteString(` AND g.group_id > ?`)
		args = append(args, f.Cursor)
	}
	b.WriteString(` ORDER BY g.group_id ASC LIMIT ?`)
	args = append(args, fetchLimit)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("list groups by app: %w", err)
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
			return nil, fmt.Errorf("scan admin group: %w", err)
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
		return nil, fmt.Errorf("iterate admin groups: %w", err)
	}
	return out, nil
}

// SetMuteUntil Ã¦ÂÂ´Ã¦ÂÂ°Ã¦ÂÂÃ¥ÂÂÃ§Â¦ÂÃ¨Â¨ÂÃ¦ÂÂªÃ¦Â­Â¢Ã¦ÂÂ¶Ã©ÂÂ´Ã£ÂÂ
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

// NextSeq Ã¤Â¸ÂºÃ§Â¾Â¤Ã¥ÂÂÃ©ÂÂÃ¤Â¸Â¥Ã¦Â Â¼Ã¥ÂÂÃ¨Â°ÂÃ©ÂÂÃ¥Â¢ÂÃ§ÂÂ msg_seqÃ£ÂÂ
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

// InsertMessage Ã¥ÂÂÃ¥ÂÂ¥Ã§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯Ã¯Â¼ÂÃ¥ÂÂ¯Ã¤Â¸ÂÃ©ÂÂ®Ã¥ÂÂ²Ã§ÂªÂÃ¨Â¿ÂÃ¥ÂÂ ErrDuplicateKeyÃ£ÂÂ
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

// FindByClientMsgID Ã¦ÂÂÃ¥Â¹ÂÃ§Â­ÂÃ©ÂÂ®Ã¥ÂÂÃ¦ÂÂ¥Ã§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯Ã¯Â¼ÂÃ¦ÂÂªÃ¥ÂÂ½Ã¤Â¸Â­Ã¨Â¿ÂÃ¥ÂÂ (nil, nil)Ã£ÂÂ
func (s *Store) FindByClientMsgID(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*Message, error) {
	return s.scanOneMessage(ctx, `
SELECT sdk_app_id, group_id, msg_id, client_msg_id, from_id,
       msg_seq, msg_type, content, status, created_at, revoked_at
FROM im_group_messages
WHERE sdk_app_id = ? AND group_id = ? AND from_id = ? AND client_msg_id = ?
LIMIT 1`, sdkAppID, groupID, fromID, clientMsgID)
}

// FindByMsgID Ã¦ÂÂ msg_id Ã§Â²Â¾Ã§Â¡Â®Ã¥Â®ÂÃ¤Â½ÂÃ§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯Ã¯Â¼ÂÃ¦ÂÂªÃ¥ÂÂ½Ã¤Â¸Â­Ã¨Â¿ÂÃ¥ÂÂ (nil, nil)Ã£ÂÂ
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

// ListByGroupSeq Ã¦ÂÂÃ§Â¾Â¤Ã¦Â¸Â¸Ã¦Â ÂÃ¥ÂÂÃ©Â¡ÂµÃ¦ÂÂÃ¥ÂÂÃ¦Â¶ÂÃ¦ÂÂ¯Ã¯Â¼ÂÃ¥Â®ÂÃ©ÂÂ LIMIT=limit+1 Ã¤Â¾Â has_more Ã¥ÂÂ¤Ã¦ÂÂ­Ã£ÂÂ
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

// MarkRevoked Ã¥Â°ÂÃ§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯Ã¦Â ÂÃ¨Â®Â°Ã¤Â¸ÂºÃ¦ÂÂ¤Ã¥ÂÂÃ¯Â¼ÂÃ¤Â»Â status=normal Ã¦ÂÂ¶Ã¦ÂÂÃ¥ÂÂÃ£ÂÂ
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

// GetIdem Ã¦ÂÂ¥Ã¨Â¯Â¢Ã§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯ Redis Ã¥Â¹ÂÃ§Â­ÂÃ§Â¼ÂÃ¥Â­ÂÃ£ÂÂ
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

// SetIdem Ã¥ÂÂÃ¥ÂÂ¥Ã§Â¾Â¤Ã¦Â¶ÂÃ¦ÂÂ¯ Redis Ã¥Â¹ÂÃ§Â­ÂÃ§Â¼ÂÃ¥Â­ÂÃ£ÂÂ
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

// SetMemberRole 更新成员角色。
func (s *Store) SetMemberRole(ctx context.Context, sdkAppID, groupID, userID, role string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_group_members
SET role = ?
WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?`,
		role, sdkAppID, groupID, userID,
	)
	if err != nil {
		return 0, fmt.Errorf("set member role: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("set member role rows: %w", err)
	}
	return n, nil
}

// TransferOwner 在短事务中转让群主：更新 groups.owner_id，并将原主降为 Member、新主升为 Owner。
func (s *Store) TransferOwner(ctx context.Context, sdkAppID, groupID, oldOwnerID, newOwnerID string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transfer owner: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
UPDATE im_groups
SET owner_id = ?, updated_at = ?
WHERE sdk_app_id = ? AND group_id = ? AND owner_id = ? AND status = ?`,
		newOwnerID, now.UTC(), sdkAppID, groupID, oldOwnerID, statusNormal,
	)
	if err != nil {
		return fmt.Errorf("update group owner: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update group owner rows: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("transfer owner: group owner mismatch or dismissed")
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE im_group_members SET role = ?
WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?`,
		RoleMember, sdkAppID, groupID, oldOwnerID,
	); err != nil {
		return fmt.Errorf("demote old owner: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE im_group_members SET role = ?
WHERE sdk_app_id = ? AND group_id = ? AND user_id = ?`,
		RoleOwner, sdkAppID, groupID, newOwnerID,
	); err != nil {
		return fmt.Errorf("promote new owner: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transfer owner: %w", err)
	}
	return nil
}

// ListAdminIDs 返回群主与管理员的 user_id 列表。
func (s *Store) ListAdminIDs(ctx context.Context, sdkAppID, groupID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT user_id FROM im_group_members
WHERE sdk_app_id = ? AND group_id = ? AND role IN (?, ?)
ORDER BY role ASC, user_id ASC
LIMIT 1000`, sdkAppID, groupID, RoleOwner, RoleAdmin,
	)
	if err != nil {
		return nil, fmt.Errorf("list admin ids: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0, 8)
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("scan admin id: %w", err)
		}
		out = append(out, uid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate admin ids: %w", err)
	}
	return out, nil
}

// CreateJoinRequest 插入一条入群申请。
func (s *Store) CreateJoinRequest(ctx context.Context, req *JoinRequest) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO im_group_join_requests (
	sdk_app_id, request_id, group_id, from_id, message, status, handled_by, expire_at, created_at, handled_at
) VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, NULL)`,
		req.SDKAppID, req.RequestID, req.GroupID, req.FromID, req.Message, req.Status,
		req.ExpireAt.UTC(), req.CreatedAt.UTC(),
	)
	if err != nil {
		return fmt.Errorf("create join request: %w", err)
	}
	return nil
}

// GetJoinRequest 按 request_id 查询入群申请；未命中返回 (nil, nil)。
func (s *Store) GetJoinRequest(ctx context.Context, sdkAppID, requestID string) (*JoinRequest, error) {
	var (
		r         JoinRequest
		handledAt sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, request_id, group_id, from_id, message, status, handled_by, expire_at, created_at, handled_at
FROM im_group_join_requests
WHERE sdk_app_id = ? AND request_id = ?
LIMIT 1`, sdkAppID, requestID,
	).Scan(
		&r.SDKAppID, &r.RequestID, &r.GroupID, &r.FromID, &r.Message, &r.Status, &r.HandledBy,
		&r.ExpireAt, &r.CreatedAt, &handledAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get join request: %w", err)
	}
	r.ExpireAt = r.ExpireAt.UTC()
	r.CreatedAt = r.CreatedAt.UTC()
	if handledAt.Valid {
		t := handledAt.Time.UTC()
		r.HandledAt = &t
	}
	return &r, nil
}

// FindPendingJoinRequest 查询同一申请人在同一群上的待处理申请。
func (s *Store) FindPendingJoinRequest(ctx context.Context, sdkAppID, groupID, fromID string) (*JoinRequest, error) {
	var (
		r         JoinRequest
		handledAt sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, request_id, group_id, from_id, message, status, handled_by, expire_at, created_at, handled_at
FROM im_group_join_requests
WHERE sdk_app_id = ? AND group_id = ? AND from_id = ? AND status = ?
ORDER BY created_at DESC, id DESC
LIMIT 1`, sdkAppID, groupID, fromID, JoinPending,
	).Scan(
		&r.SDKAppID, &r.RequestID, &r.GroupID, &r.FromID, &r.Message, &r.Status, &r.HandledBy,
		&r.ExpireAt, &r.CreatedAt, &handledAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find pending join request: %w", err)
	}
	r.ExpireAt = r.ExpireAt.UTC()
	r.CreatedAt = r.CreatedAt.UTC()
	if handledAt.Valid {
		t := handledAt.Time.UTC()
		r.HandledAt = &t
	}
	return &r, nil
}

// AcceptJoinRequest 在短事务中将待处理申请置为 accepted，并写入新成员。
func (s *Store) AcceptJoinRequest(ctx context.Context, sdkAppID, requestID, handlerID string, member *Member, now time.Time) (*JoinRequest, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("begin accept join: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		r         JoinRequest
		handledAt sql.NullTime
	)
	err = tx.QueryRowContext(ctx, `
SELECT sdk_app_id, request_id, group_id, from_id, message, status, handled_by, expire_at, created_at, handled_at
FROM im_group_join_requests
WHERE sdk_app_id = ? AND request_id = ?
LIMIT 1 FOR UPDATE`, sdkAppID, requestID,
	).Scan(
		&r.SDKAppID, &r.RequestID, &r.GroupID, &r.FromID, &r.Message, &r.Status, &r.HandledBy,
		&r.ExpireAt, &r.CreatedAt, &handledAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("lock join request: %w", err)
	}
	if r.Status != JoinPending {
		return &r, false, nil
	}

	utcNow := now.UTC().Truncate(time.Microsecond)
	res, err := tx.ExecContext(ctx, `
UPDATE im_group_join_requests
SET status = ?, handled_by = ?, handled_at = ?
WHERE sdk_app_id = ? AND request_id = ? AND status = ?`,
		JoinAccepted, handlerID, utcNow, sdkAppID, requestID, JoinPending,
	)
	if err != nil {
		return nil, false, fmt.Errorf("update join request accepted: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("update join request rows: %w", err)
	}
	if n == 0 {
		return &r, false, nil
	}
	if err := insertMemberTx(ctx, tx, member); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit accept join: %w", err)
	}
	r.Status = JoinAccepted
	r.HandledBy = handlerID
	r.HandledAt = &utcNow
	return &r, true, nil
}

// RejectJoinRequest 将待处理入群申请标记为 rejected。
func (s *Store) RejectJoinRequest(ctx context.Context, sdkAppID, requestID, handlerID string, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_group_join_requests
SET status = ?, handled_by = ?, handled_at = ?
WHERE sdk_app_id = ? AND request_id = ? AND status = ?`,
		JoinRejected, handlerID, now.UTC().Truncate(time.Microsecond), sdkAppID, requestID, JoinPending,
	)
	if err != nil {
		return false, fmt.Errorf("reject join request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reject join request rows: %w", err)
	}
	return n > 0, nil
}

// NormalizeUserIDs Ã¥ÂÂ»Ã©ÂÂÃ£ÂÂÃ¥ÂÂ»Ã§Â©ÂºÃ¥Â¹Â¶Ã¦Â Â¡Ã©ÂªÂ ID Ã¤Â¸ÂÃ¥ÂÂ«Ã¥ÂÂÃ¥ÂÂ·Ã¯Â¼ÂÃ¤Â¿ÂÃ¦ÂÂÃ©Â¦ÂÃ¦Â¬Â¡Ã¥ÂÂºÃ§ÂÂ°Ã©Â¡ÂºÃ¥ÂºÂÃ£ÂÂ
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
