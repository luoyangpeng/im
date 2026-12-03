package avsignal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	callKeyFmt     = "call:%s:%s"    // call:{sdk_app_id}:{call_id}
	userCallKeyFmt = "av:user:%s:%s" // av:user:{sdk_app_id}:{user_id}
	timeoutKeyFmt  = "av:timeout:%s" // av:timeout:{sdk_app_id}
)

// DataStore 定义通话信令持久化与热状态最小接口。
type DataStore interface {
	SaveCall(ctx context.Context, call *Call, ttl time.Duration) error
	GetCall(ctx context.Context, sdkAppID, callID string) (*Call, error)
	DeleteCall(ctx context.Context, sdkAppID, callID string) error
	SetUserCall(ctx context.Context, sdkAppID, userID, callID string, ttl time.Duration) error
	GetUserCall(ctx context.Context, sdkAppID, userID string) (string, error)
	ClearUserCall(ctx context.Context, sdkAppID, userID, expectCallID string) error
	ScheduleTimeout(ctx context.Context, sdkAppID, callID, userID string, deadline time.Time) error
	RemoveTimeout(ctx context.Context, sdkAppID, callID, userID string) error
	PopDueTimeouts(ctx context.Context, sdkAppID string, now time.Time, limit int64) ([]TimeoutItem, error)
	InsertCallRecord(ctx context.Context, rec *CallRecord) error
	UpdateCallRecord(ctx context.Context, rec *CallRecord) error
}

// TimeoutItem 表示一条到期的振铃超时任务。
type TimeoutItem struct {
	CallID string
	UserID string
}

// Store 基于 Redis（进行态）+ MySQL（详单）实现通话信令存储。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建音视频信令存储。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// SaveCall 写入 Redis 通话快照并刷新 TTL。
func (s *Store) SaveCall(ctx context.Context, call *Call, ttl time.Duration) error {
	raw, err := json.Marshal(call)
	if err != nil {
		return fmt.Errorf("marshal call: %w", err)
	}
	key := fmt.Sprintf(callKeyFmt, call.SDKAppID, call.CallID)
	if err := s.rdb.Set(ctx, key, raw, ttl).Err(); err != nil {
		return fmt.Errorf("save call: %w", err)
	}
	return nil
}

// GetCall 读取 Redis 通话快照；不存在返回 nil, nil。
func (s *Store) GetCall(ctx context.Context, sdkAppID, callID string) (*Call, error) {
	key := fmt.Sprintf(callKeyFmt, sdkAppID, callID)
	raw, err := s.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get call: %w", err)
	}
	var call Call
	if err := json.Unmarshal(raw, &call); err != nil {
		return nil, fmt.Errorf("unmarshal call: %w", err)
	}
	return &call, nil
}

// DeleteCall 删除 Redis 通话快照。
func (s *Store) DeleteCall(ctx context.Context, sdkAppID, callID string) error {
	key := fmt.Sprintf(callKeyFmt, sdkAppID, callID)
	if err := s.rdb.Del(ctx, key).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("delete call: %w", err)
	}
	return nil
}

// SetUserCall 绑定用户当前进行中通话。
func (s *Store) SetUserCall(ctx context.Context, sdkAppID, userID, callID string, ttl time.Duration) error {
	key := fmt.Sprintf(userCallKeyFmt, sdkAppID, userID)
	if err := s.rdb.Set(ctx, key, callID, ttl).Err(); err != nil {
		return fmt.Errorf("set user call: %w", err)
	}
	return nil
}

// GetUserCall 读取用户当前进行中 call_id；无则返回空串。
func (s *Store) GetUserCall(ctx context.Context, sdkAppID, userID string) (string, error) {
	key := fmt.Sprintf(userCallKeyFmt, sdkAppID, userID)
	val, err := s.rdb.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get user call: %w", err)
	}
	return val, nil
}

// ClearUserCall 仅当绑定值等于 expectCallID 时清除用户忙线标记。
func (s *Store) ClearUserCall(ctx context.Context, sdkAppID, userID, expectCallID string) error {
	key := fmt.Sprintf(userCallKeyFmt, sdkAppID, userID)
	script := redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("DEL", KEYS[1])
end
return 0
`)
	if err := script.Run(ctx, s.rdb, []string{key}, expectCallID).Err(); err != nil {
		return fmt.Errorf("clear user call: %w", err)
	}
	return nil
}

// ScheduleTimeout 将参与者振铃截止写入延迟 ZSet。
func (s *Store) ScheduleTimeout(ctx context.Context, sdkAppID, callID, userID string, deadline time.Time) error {
	key := fmt.Sprintf(timeoutKeyFmt, sdkAppID)
	member := timeoutMember(callID, userID)
	score := float64(deadline.UnixMilli())
	if err := s.rdb.ZAdd(ctx, key, redis.Z{Score: score, Member: member}).Err(); err != nil {
		return fmt.Errorf("schedule timeout: %w", err)
	}
	return nil
}

// RemoveTimeout 移除尚未触发的超时任务。
func (s *Store) RemoveTimeout(ctx context.Context, sdkAppID, callID, userID string) error {
	key := fmt.Sprintf(timeoutKeyFmt, sdkAppID)
	member := timeoutMember(callID, userID)
	if err := s.rdb.ZRem(ctx, key, member).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("remove timeout: %w", err)
	}
	return nil
}

// PopDueTimeouts 原子弹出已到期的超时任务（最多 limit 条）。
func (s *Store) PopDueTimeouts(ctx context.Context, sdkAppID string, now time.Time, limit int64) ([]TimeoutItem, error) {
	if limit <= 0 {
		limit = 32
	}
	key := fmt.Sprintf(timeoutKeyFmt, sdkAppID)
	script := redis.NewScript(`
local items = redis.call("ZRANGEBYSCORE", KEYS[1], "-inf", ARGV[1], "LIMIT", 0, tonumber(ARGV[2]))
for i = 1, #items do
  redis.call("ZREM", KEYS[1], items[i])
end
return items
`)
	res, err := script.Run(ctx, s.rdb, []string{key}, strconv.FormatInt(now.UnixMilli(), 10), strconv.FormatInt(limit, 10)).Result()
	if err != nil {
		return nil, fmt.Errorf("pop due timeouts: %w", err)
	}
	rawItems, ok := res.([]any)
	if !ok || len(rawItems) == 0 {
		return nil, nil
	}
	out := make([]TimeoutItem, 0, len(rawItems))
	for _, it := range rawItems {
		s, ok := it.(string)
		if !ok {
			continue
		}
		callID, userID, ok := parseTimeoutMember(s)
		if !ok {
			continue
		}
		out = append(out, TimeoutItem{CallID: callID, UserID: userID})
	}
	return out, nil
}

// InsertCallRecord 写入通话详单。
func (s *Store) InsertCallRecord(ctx context.Context, rec *CallRecord) error {
	calleesRaw, err := json.Marshal(rec.Callees)
	if err != nil {
		return fmt.Errorf("marshal callees: %w", err)
	}
	partsRaw, err := json.Marshal(rec.Participants)
	if err != nil {
		return fmt.Errorf("marshal participants: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_av_calls (
  sdk_app_id, call_id, media_type, caller_id, callees_json, participants_json,
  state, media_room_id, timeout_sec, timeout_at, end_reason, created_at, updated_at, ended_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.SDKAppID, rec.CallID, rec.MediaType, rec.CallerID, calleesRaw, partsRaw,
		rec.State, rec.MediaRoomID, rec.TimeoutSec, rec.TimeoutAt, rec.EndReason,
		rec.CreatedAt, rec.UpdatedAt, rec.EndedAt,
	)
	if err != nil {
		return fmt.Errorf("insert av call: %w", err)
	}
	return nil
}

// UpdateCallRecord 更新通话详单终态/参与者快照。
func (s *Store) UpdateCallRecord(ctx context.Context, rec *CallRecord) error {
	partsRaw, err := json.Marshal(rec.Participants)
	if err != nil {
		return fmt.Errorf("marshal participants: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE im_av_calls
SET participants_json = ?, state = ?, media_room_id = ?, end_reason = ?, updated_at = ?, ended_at = ?
WHERE sdk_app_id = ? AND call_id = ?`,
		partsRaw, rec.State, rec.MediaRoomID, rec.EndReason, rec.UpdatedAt, rec.EndedAt,
		rec.SDKAppID, rec.CallID,
	)
	if err != nil {
		return fmt.Errorf("update av call: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update av call rows: %w", err)
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func timeoutMember(callID, userID string) string {
	return callID + ":" + userID
}

func parseTimeoutMember(member string) (callID, userID string, ok bool) {
	idx := strings.IndexByte(member, ':')
	if idx <= 0 || idx >= len(member)-1 {
		return "", "", false
	}
	return member[:idx], member[idx+1:], true
}

func callToRecord(call *Call) (*CallRecord, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, call.CreatedAt)
	if err != nil {
		createdAt = time.Now().UTC()
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, call.UpdatedAt)
	if err != nil {
		updatedAt = createdAt
	}
	rec := &CallRecord{
		SDKAppID:     call.SDKAppID,
		CallID:       call.CallID,
		MediaType:    call.MediaType,
		CallerID:     call.CallerID,
		Callees:      append([]string(nil), call.Callees...),
		Participants: append([]Participant(nil), call.Participants...),
		State:        call.State,
		MediaRoomID:  call.MediaRoomID,
		TimeoutSec:   call.TimeoutSec,
		EndReason:    call.EndReason,
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
	}
	if call.TimeoutAt != "" {
		t, err := time.Parse(time.RFC3339Nano, call.TimeoutAt)
		if err == nil {
			rec.TimeoutAt = &t
		}
	}
	if call.EndedAt != "" {
		t, err := time.Parse(time.RFC3339Nano, call.EndedAt)
		if err == nil {
			rec.EndedAt = &t
		}
	}
	return rec, nil
}
