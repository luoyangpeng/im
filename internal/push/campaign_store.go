package push

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CampaignStore 定义运营推送与用户标签持久化接口。
type CampaignStore interface {
	ReplaceUserTags(ctx context.Context, sdkAppID, userID string, tags []string, now time.Time) error
	AddUserTags(ctx context.Context, sdkAppID, userID string, tags []string, now time.Time) error
	RemoveUserTags(ctx context.Context, sdkAppID, userID string, tags []string) error
	ListUserTags(ctx context.Context, sdkAppID, userID string, limit int) ([]string, error)
	CreateCampaign(ctx context.Context, c *Campaign) error
	GetCampaign(ctx context.Context, sdkAppID, campaignID string) (*Campaign, error)
	ListCampaigns(ctx context.Context, sdkAppID string, afterID int64, limit int) ([]*Campaign, bool, error)
	TagStats(ctx context.Context, sdkAppID string, limit int) ([]TagStat, error)
	MarkCampaignRunning(ctx context.Context, sdkAppID, campaignID string, now time.Time) error
	UpdateCampaignProgress(ctx context.Context, sdkAppID, campaignID, cursor string, sentDelta, failDelta int, now time.Time) error
	FinishCampaign(ctx context.Context, sdkAppID, campaignID, status, errMsg string, now time.Time) error
	ListAudience(ctx context.Context, sdkAppID string, cond TagCondition, afterUserID string, limit int) ([]string, error)
	CountAudience(ctx context.Context, sdkAppID string, cond TagCondition) (int, error)
}

// ReplaceUserTags 用给定标签集合替换用户全部标签。
func (s *Store) ReplaceUserTags(ctx context.Context, sdkAppID, userID string, tags []string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace tags: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
DELETE FROM im_user_tags
WHERE sdk_app_id = ? AND user_id = ?`, sdkAppID, userID); err != nil {
		return fmt.Errorf("clear user tags: %w", err)
	}
	if err := insertTagsTx(ctx, tx, sdkAppID, userID, tags, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace tags: %w", err)
	}
	return nil
}

// AddUserTags 追加用户标签（已存在则忽略）。
func (s *Store) AddUserTags(ctx context.Context, sdkAppID, userID string, tags []string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin add tags: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertTagsTx(ctx, tx, sdkAppID, userID, tags, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit add tags: %w", err)
	}
	return nil
}

// RemoveUserTags 删除指定用户标签。
func (s *Store) RemoveUserTags(ctx context.Context, sdkAppID, userID string, tags []string) error {
	if len(tags) == 0 {
		return nil
	}
	args := make([]any, 0, 2+len(tags))
	args = append(args, sdkAppID, userID)
	ph := make([]string, 0, len(tags))
	for _, t := range tags {
		ph = append(ph, "?")
		args = append(args, t)
	}
	q := fmt.Sprintf(`
DELETE FROM im_user_tags
WHERE sdk_app_id = ? AND user_id = ? AND tag IN (%s)`, strings.Join(ph, ","))
	if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("remove user tags: %w", err)
	}
	return nil
}

// ListUserTags 列举用户标签（服务端夹紧 limit）。
func (s *Store) ListUserTags(ctx context.Context, sdkAppID, userID string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT tag
FROM im_user_tags
WHERE sdk_app_id = ? AND user_id = ?
ORDER BY tag ASC
LIMIT ?`, sdkAppID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("list user tags: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, fmt.Errorf("scan user tag: %w", err)
		}
		out = append(out, tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list user tags rows: %w", err)
	}
	return out, nil
}

func insertTagsTx(ctx context.Context, tx *sql.Tx, sdkAppID, userID string, tags []string, now time.Time) error {
	if len(tags) == 0 {
		return nil
	}
	utcNow := now.UTC().Truncate(time.Microsecond)
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO im_user_tags (sdk_app_id, user_id, tag, created_at)
VALUES (?, ?, ?, ?)
ON DUPLICATE KEY UPDATE created_at = created_at`)
	if err != nil {
		return fmt.Errorf("prepare insert tags: %w", err)
	}
	defer stmt.Close()
	for _, tag := range tags {
		if _, err := stmt.ExecContext(ctx, sdkAppID, userID, tag, utcNow); err != nil {
			return fmt.Errorf("insert tag %s: %w", tag, err)
		}
	}
	return nil
}

// CreateCampaign 插入运营推送任务。
func (s *Store) CreateCampaign(ctx context.Context, c *Campaign) error {
	condRaw, err := json.Marshal(c.Condition)
	if err != nil {
		return fmt.Errorf("marshal campaign condition: %w", err)
	}
	onlineOnly := 0
	if c.OnlineOnly {
		onlineOnly = 1
	}
	createdAt := c.CreatedAt.UTC().Truncate(time.Microsecond)
	updatedAt := c.UpdatedAt.UTC().Truncate(time.Microsecond)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_push_campaigns (
	sdk_app_id, campaign_id, title, from_id, body_json, audience_type, condition_json,
	online_only, status, total_targets, sent_count, fail_count, cursor_user_id,
	created_by, error_message, created_at, updated_at, finished_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, '', ?, '', ?, ?, NULL)`,
		c.SDKAppID, c.CampaignID, c.Title, c.FromID, []byte(c.BodyJSON), c.AudienceType, condRaw,
		onlineOnly, c.Status, c.TotalTargets, c.CreatedBy, createdAt, updatedAt)
	if err != nil {
		return fmt.Errorf("create campaign: %w", err)
	}
	return nil
}

// GetCampaign 按业务 ID 查询任务；不存在返回 (nil, nil)。
func (s *Store) GetCampaign(ctx context.Context, sdkAppID, campaignID string) (*Campaign, error) {
	var (
		c          Campaign
		condRaw    []byte
		bodyRaw    []byte
		onlineOnly int
		finishedAt sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, campaign_id, title, from_id, body_json, audience_type, condition_json,
	online_only, status, total_targets, sent_count, fail_count, cursor_user_id,
	created_by, error_message, created_at, updated_at, finished_at
FROM im_push_campaigns
WHERE sdk_app_id = ? AND campaign_id = ?
LIMIT 1`, sdkAppID, campaignID).Scan(
		&c.SDKAppID, &c.CampaignID, &c.Title, &c.FromID, &bodyRaw, &c.AudienceType, &condRaw,
		&onlineOnly, &c.Status, &c.TotalTargets, &c.SentCount, &c.FailCount, &c.CursorUserID,
		&c.CreatedBy, &c.ErrorMessage, &c.CreatedAt, &c.UpdatedAt, &finishedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get campaign: %w", err)
	}
	c.BodyJSON = append(json.RawMessage(nil), bodyRaw...)
	c.OnlineOnly = onlineOnly == 1
	if len(condRaw) > 0 {
		_ = json.Unmarshal(condRaw, &c.Condition)
	}
	if finishedAt.Valid {
		t := finishedAt.Time.UTC()
		c.FinishedAt = &t
	}
	return &c, nil
}

// ListCampaigns 按 id 倒序游标分页列出运营推送任务（管理后台 S17）。
func (s *Store) ListCampaigns(ctx context.Context, sdkAppID string, afterID int64, limit int) ([]*Campaign, bool, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, sdk_app_id, campaign_id, title, from_id, audience_type, online_only, status,
	total_targets, sent_count, fail_count, created_by, created_at, updated_at, finished_at
FROM im_push_campaigns
WHERE sdk_app_id = ? AND id < ?
ORDER BY id DESC
LIMIT ?`, sdkAppID, afterID, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list campaigns: %w", err)
	}
	defer rows.Close()

	out := make([]*Campaign, 0, limit)
	for rows.Next() {
		var (
			c          Campaign
			onlineOnly int
			finishedAt sql.NullTime
		)
		if err := rows.Scan(
			&c.ID, &c.SDKAppID, &c.CampaignID, &c.Title, &c.FromID, &c.AudienceType, &onlineOnly, &c.Status,
			&c.TotalTargets, &c.SentCount, &c.FailCount, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &finishedAt,
		); err != nil {
			return nil, false, fmt.Errorf("scan campaign: %w", err)
		}
		c.OnlineOnly = onlineOnly == 1
		c.CreatedAt = c.CreatedAt.UTC()
		c.UpdatedAt = c.UpdatedAt.UTC()
		if finishedAt.Valid {
			t := finishedAt.Time.UTC()
			c.FinishedAt = &t
		}
		out = append(out, &c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list campaigns rows: %w", err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// TagStat 表示单个运营标签的人数统计。
type TagStat struct {
	Tag   string `json:"name"`
	Count int64  `json:"count"`
}

// TagStats 按标签聚合人数（命中 idx_app_tag_user 覆盖索引）。
func (s *Store) TagStats(ctx context.Context, sdkAppID string, limit int) ([]TagStat, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT tag, COUNT(DISTINCT user_id)
FROM im_user_tags
WHERE sdk_app_id = ?
GROUP BY tag
ORDER BY COUNT(DISTINCT user_id) DESC, tag ASC
LIMIT ?`, sdkAppID, limit)
	if err != nil {
		return nil, fmt.Errorf("tag stats: %w", err)
	}
	defer rows.Close()

	out := make([]TagStat, 0)
	for rows.Next() {
		var t TagStat
		if err := rows.Scan(&t.Tag, &t.Count); err != nil {
			return nil, fmt.Errorf("scan tag stat: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tag stats rows: %w", err)
	}
	return out, nil
}

// MarkCampaignRunning 将 pending 任务标记为 running（幂等允许已 running）。
func (s *Store) MarkCampaignRunning(ctx context.Context, sdkAppID, campaignID string, now time.Time) error {
	utcNow := now.UTC().Truncate(time.Microsecond)
	_, err := s.db.ExecContext(ctx, `
UPDATE im_push_campaigns
SET status = ?, updated_at = ?
WHERE sdk_app_id = ? AND campaign_id = ? AND status IN (?, ?)`,
		CampaignRunning, utcNow, sdkAppID, campaignID, CampaignPending, CampaignRunning)
	if err != nil {
		return fmt.Errorf("mark campaign running: %w", err)
	}
	return nil
}

// UpdateCampaignProgress 累加发送计数并推进游标。
func (s *Store) UpdateCampaignProgress(ctx context.Context, sdkAppID, campaignID, cursor string, sentDelta, failDelta int, now time.Time) error {
	utcNow := now.UTC().Truncate(time.Microsecond)
	_, err := s.db.ExecContext(ctx, `
UPDATE im_push_campaigns
SET cursor_user_id = ?,
	sent_count = sent_count + ?,
	fail_count = fail_count + ?,
	updated_at = ?
WHERE sdk_app_id = ? AND campaign_id = ?`,
		cursor, sentDelta, failDelta, utcNow, sdkAppID, campaignID)
	if err != nil {
		return fmt.Errorf("update campaign progress: %w", err)
	}
	return nil
}

// FinishCampaign 结束任务（done/failed/cancelled）。
func (s *Store) FinishCampaign(ctx context.Context, sdkAppID, campaignID, status, errMsg string, now time.Time) error {
	utcNow := now.UTC().Truncate(time.Microsecond)
	if len(errMsg) > 512 {
		errMsg = errMsg[:512]
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE im_push_campaigns
SET status = ?, error_message = ?, updated_at = ?, finished_at = ?
WHERE sdk_app_id = ? AND campaign_id = ?`,
		status, errMsg, utcNow, utcNow, sdkAppID, campaignID)
	if err != nil {
		return fmt.Errorf("finish campaign: %w", err)
	}
	return nil
}

// ListAudience 按条件分页列出目标用户（游标 afterUserID，不含该用户）。
func (s *Store) ListAudience(ctx context.Context, sdkAppID string, cond TagCondition, afterUserID string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 200
	}
	if cond.Empty() {
		return s.listActiveAccounts(ctx, sdkAppID, afterUserID, limit)
	}
	return s.listTaggedUsers(ctx, sdkAppID, cond, afterUserID, limit)
}

// CountAudience 统计受众规模；标签组合条件为近似上限扫描（最多 10000），创建接口不阻塞。
func (s *Store) CountAudience(ctx context.Context, sdkAppID string, cond TagCondition) (int, error) {
	if cond.Empty() {
		var n int
		err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM im_accounts
WHERE sdk_app_id = ? AND status = 'active'`, sdkAppID).Scan(&n)
		if err != nil {
			return 0, fmt.Errorf("count active accounts: %w", err)
		}
		return n, nil
	}
	const maxScan = 10000
	users, err := s.ListAudience(ctx, sdkAppID, cond, "", maxScan)
	if err != nil {
		return 0, err
	}
	return len(users), nil
}

func (s *Store) listActiveAccounts(ctx context.Context, sdkAppID, afterUserID string, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT user_id
FROM im_accounts
WHERE sdk_app_id = ? AND status = 'active' AND user_id > ?
ORDER BY user_id ASC
LIMIT ?`, sdkAppID, afterUserID, limit)
	if err != nil {
		return nil, fmt.Errorf("list active accounts: %w", err)
	}
	defer rows.Close()
	return scanUserIDs(rows)
}

func (s *Store) listTaggedUsers(ctx context.Context, sdkAppID string, cond TagCondition, afterUserID string, limit int) ([]string, error) {
	// 放大拉取后在内存过滤 TagsNot / 组合条件，避免复杂 SQL 与索引失配。
	fetchLimit := limit * 4
	if fetchLimit < limit {
		fetchLimit = limit
	}
	if fetchLimit > 2000 {
		fetchLimit = 2000
	}

	var candidates []string
	var err error
	switch {
	case len(cond.TagsAnd) > 0:
		candidates, err = s.listUsersTagsAnd(ctx, sdkAppID, cond.TagsAnd, afterUserID, fetchLimit)
	case len(cond.TagsOr) > 0:
		candidates, err = s.listUsersTagsOr(ctx, sdkAppID, cond.TagsOr, afterUserID, fetchLimit)
	default:
		// 仅 TagsNot：从全员过滤
		candidates, err = s.listActiveAccounts(ctx, sdkAppID, afterUserID, fetchLimit)
	}
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, limit)
	cursor := afterUserID
	for len(out) < limit {
		for _, uid := range candidates {
			if uid <= cursor {
				continue
			}
			ok, err := s.userMatchesCondition(ctx, sdkAppID, uid, cond)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			out = append(out, uid)
			if len(out) >= limit {
				break
			}
		}
		if len(candidates) < fetchLimit {
			break
		}
		cursor = candidates[len(candidates)-1]
		switch {
		case len(cond.TagsAnd) > 0:
			candidates, err = s.listUsersTagsAnd(ctx, sdkAppID, cond.TagsAnd, cursor, fetchLimit)
		case len(cond.TagsOr) > 0:
			candidates, err = s.listUsersTagsOr(ctx, sdkAppID, cond.TagsOr, cursor, fetchLimit)
		default:
			candidates, err = s.listActiveAccounts(ctx, sdkAppID, cursor, fetchLimit)
		}
		if err != nil {
			return nil, err
		}
		if len(candidates) == 0 {
			break
		}
	}
	return out, nil
}

func (s *Store) listUsersTagsAnd(ctx context.Context, sdkAppID string, tags []string, afterUserID string, limit int) ([]string, error) {
	args := make([]any, 0, 3+len(tags))
	args = append(args, sdkAppID)
	ph := make([]string, 0, len(tags))
	for _, t := range tags {
		ph = append(ph, "?")
		args = append(args, t)
	}
	args = append(args, afterUserID, len(tags), limit)
	q := fmt.Sprintf(`
SELECT user_id
FROM im_user_tags
WHERE sdk_app_id = ? AND tag IN (%s) AND user_id > ?
GROUP BY user_id
HAVING COUNT(DISTINCT tag) = ?
ORDER BY user_id ASC
LIMIT ?`, strings.Join(ph, ","))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list users tags_and: %w", err)
	}
	defer rows.Close()
	return scanUserIDs(rows)
}

func (s *Store) listUsersTagsOr(ctx context.Context, sdkAppID string, tags []string, afterUserID string, limit int) ([]string, error) {
	args := make([]any, 0, 3+len(tags))
	args = append(args, sdkAppID)
	ph := make([]string, 0, len(tags))
	for _, t := range tags {
		ph = append(ph, "?")
		args = append(args, t)
	}
	args = append(args, afterUserID, limit)
	q := fmt.Sprintf(`
SELECT DISTINCT user_id
FROM im_user_tags
WHERE sdk_app_id = ? AND tag IN (%s) AND user_id > ?
ORDER BY user_id ASC
LIMIT ?`, strings.Join(ph, ","))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list users tags_or: %w", err)
	}
	defer rows.Close()
	return scanUserIDs(rows)
}

func (s *Store) userMatchesCondition(ctx context.Context, sdkAppID, userID string, cond TagCondition) (bool, error) {
	tags, err := s.ListUserTags(ctx, sdkAppID, userID, 100)
	if err != nil {
		return false, err
	}
	set := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		set[t] = struct{}{}
	}
	for _, t := range cond.TagsAnd {
		if _, ok := set[t]; !ok {
			return false, nil
		}
	}
	if len(cond.TagsOr) > 0 {
		hit := false
		for _, t := range cond.TagsOr {
			if _, ok := set[t]; ok {
				hit = true
				break
			}
		}
		if !hit {
			return false, nil
		}
	}
	for _, t := range cond.TagsNot {
		if _, ok := set[t]; ok {
			return false, nil
		}
	}
	return true, nil
}

func scanUserIDs(rows *sql.Rows) ([]string, error) {
	out := make([]string, 0)
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("scan user_id: %w", err)
		}
		out = append(out, uid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("user_id rows: %w", err)
	}
	return out, nil
}
