package push

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"im/internal/mq"
	"im/internal/pkg/errcode"
)

const (
	maxCampaignTitleLen = 128
	maxCampaignDescLen  = 512
	cmdPushCampaign     = "push.campaign"
)

// OnlinePusher 定义运营推送在线下行接口（由 gateway / cluster 实现）。
type OnlinePusher interface {
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// Broker 定义运营推送任务投递接口。
type Broker interface {
	Publish(ctx context.Context, env mq.Envelope) error
}

// SetCampaignStore 注入运营推送存储（可与设备 Store 同一实现）。
func (s *Service) SetCampaignStore(store CampaignStore) {
	s.campaignStore = store
}

// SetBroker 注入 MQ，用于创建任务后投递 im.push.campaign。
func (s *Service) SetBroker(b Broker) {
	s.broker = b
}

// SetOnlinePusher 注入在线推送实现。
func (s *Service) SetOnlinePusher(p OnlinePusher) {
	s.pusher = p
}

// SetUserTagsByAdmin 处理 PUT /users/{id}/tags。
func (s *Service) SetUserTagsByAdmin(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	if s.campaignStore == nil {
		return nil, errcode.Internal
	}
	userID = strings.TrimSpace(userID)
	if !validID(userID) {
		s.metrics.UserTagFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	var req struct {
		Op   string   `json:"op"`
		Tags []string `json:"tags"`
	}
	if len(body) == 0 || json.Unmarshal(body, &req) != nil {
		s.metrics.UserTagFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	op := strings.ToLower(strings.TrimSpace(req.Op))
	if op == "" {
		op = TagOpReplace
	}
	tags, ok := normalizeTags(req.Tags, s.cfg.Campaign.MaxTagsPerUser)
	if !ok {
		s.metrics.UserTagFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	now := time.Now().UTC()
	var err error
	switch op {
	case TagOpReplace:
		err = s.campaignStore.ReplaceUserTags(ctx, sdkAppID, userID, tags, now)
	case TagOpAdd:
		if len(tags) == 0 {
			s.metrics.UserTagFail.Add(1)
			return nil, errcode.PushCampaignInvalidParam
		}
		existing, listErr := s.campaignStore.ListUserTags(ctx, sdkAppID, userID, s.cfg.Campaign.MaxTagsPerUser+len(tags))
		if listErr != nil {
			s.log.Error("list tags before add failed", "sdk_app_id", sdkAppID, "user", userID, "err", listErr)
			s.metrics.UserTagFail.Add(1)
			return nil, errcode.Internal
		}
		merged := uniqueStrings(append(existing, tags...))
		if len(merged) > s.cfg.Campaign.MaxTagsPerUser {
			s.metrics.UserTagFail.Add(1)
			return nil, errcode.PushCampaignInvalidParam
		}
		err = s.campaignStore.AddUserTags(ctx, sdkAppID, userID, tags, now)
	case TagOpRemove:
		if len(tags) == 0 {
			s.metrics.UserTagFail.Add(1)
			return nil, errcode.PushCampaignInvalidParam
		}
		err = s.campaignStore.RemoveUserTags(ctx, sdkAppID, userID, tags)
	default:
		s.metrics.UserTagFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	if err != nil {
		s.log.Error("set user tags failed", "sdk_app_id", sdkAppID, "user", userID, "op", op, "err", err)
		s.metrics.UserTagFail.Add(1)
		return nil, errcode.Internal
	}
	finalTags, err := s.campaignStore.ListUserTags(ctx, sdkAppID, userID, s.cfg.Campaign.MaxTagsPerUser)
	if err != nil {
		s.log.Error("list user tags after write failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.UserTagFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.UserTagOK.Add(1)
	return map[string]any{
		"user_id": userID,
		"tags":    finalTags,
		"op":      op,
	}, errcode.OK
}

// GetUserTagsByAdmin 处理 GET /users/{id}/tags。
func (s *Service) GetUserTagsByAdmin(ctx context.Context, sdkAppID, userID string) (any, int) {
	if s.campaignStore == nil {
		return nil, errcode.Internal
	}
	userID = strings.TrimSpace(userID)
	if !validID(userID) {
		return nil, errcode.PushCampaignInvalidParam
	}
	tags, err := s.campaignStore.ListUserTags(ctx, sdkAppID, userID, s.cfg.Campaign.MaxTagsPerUser)
	if err != nil {
		s.log.Error("get user tags failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{
		"user_id": userID,
		"tags":    tags,
	}, errcode.OK
}

// ListCampaignsByAdmin 处理 GET /push/campaigns（S17）：按 id 倒序游标分页列出任务。
func (s *Service) ListCampaignsByAdmin(ctx context.Context, sdkAppID string, afterID int64, limit int) (any, int) {
	if s.campaignStore == nil {
		return nil, errcode.Internal
	}
	items, hasMore, err := s.campaignStore.ListCampaigns(ctx, sdkAppID, afterID, limit)
	if err != nil {
		s.log.Error("list campaigns failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	campaigns := make([]map[string]any, 0, len(items))
	for _, c := range items {
		campaigns = append(campaigns, map[string]any{
			"campaign_id":   c.CampaignID,
			"title":         c.Title,
			"from_id":       c.FromID,
			"audience_type": c.AudienceType,
			"online_only":   c.OnlineOnly,
			"status":        c.Status,
			"total_targets": c.TotalTargets,
			"sent_count":    c.SentCount,
			"fail_count":    c.FailCount,
			"created_by":    c.CreatedBy,
			"created_at":    c.CreatedAt,
			"updated_at":    c.UpdatedAt,
			"finished_at":   c.FinishedAt,
		})
	}
	resp := map[string]any{"campaigns": campaigns, "has_more": hasMore}
	if hasMore && len(items) > 0 {
		resp["next_cursor"] = strconv.FormatInt(items[len(items)-1].ID, 10)
	}
	return resp, errcode.OK
}

// TagStatsByAdmin 处理 GET /push/tags/stats（S17）：按标签聚合人数。
func (s *Service) TagStatsByAdmin(ctx context.Context, sdkAppID string) (any, int) {
	if s.campaignStore == nil {
		return nil, errcode.Internal
	}
	stats, err := s.campaignStore.TagStats(ctx, sdkAppID, 200)
	if err != nil {
		s.log.Error("tag stats failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{"tags": stats}, errcode.OK
}

// CreateCampaignByAdmin 处理 POST /push/campaigns。
func (s *Service) CreateCampaignByAdmin(ctx context.Context, sdkAppID, adminUser string, body json.RawMessage) (any, int) {
	if !s.cfg.Campaign.Enabled {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.PushCampaignDisabled
	}
	if s.campaignStore == nil || s.broker == nil {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.Internal
	}
	var req struct {
		Title      string          `json:"title"`
		FromID     string          `json:"from_id"`
		OnlineOnly *bool           `json:"online_only"`
		Condition  *TagCondition   `json:"condition"`
		Content    CampaignContent `json:"content"`
	}
	if len(body) == 0 || json.Unmarshal(body, &req) != nil {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	title := strings.TrimSpace(req.Title)
	if utf8.RuneCountInString(title) > maxCampaignTitleLen {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	fromID := strings.TrimSpace(req.FromID)
	if fromID == "" {
		fromID = "admin"
	}
	if !validID(fromID) {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	contentTitle := strings.TrimSpace(req.Content.Title)
	contentDesc := strings.TrimSpace(req.Content.Desc)
	if contentTitle == "" || utf8.RuneCountInString(contentTitle) > maxCampaignTitleLen {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}
	if utf8.RuneCountInString(contentDesc) > maxCampaignDescLen {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.PushCampaignInvalidParam
	}

	var cond TagCondition
	if req.Condition != nil {
		var ok bool
		cond, ok = normalizeCondition(*req.Condition, s.cfg.Campaign.MaxConditionTags)
		if !ok {
			s.metrics.CampaignCreateFail.Add(1)
			return nil, errcode.PushCampaignInvalidParam
		}
	}
	audienceType := AudienceAll
	if !cond.Empty() {
		audienceType = AudienceTags
	}
	onlineOnly := true
	if req.OnlineOnly != nil {
		onlineOnly = *req.OnlineOnly
	}

	pushBody := map[string]any{
		"from_id": fromID,
		"title":   contentTitle,
		"desc":    contentDesc,
	}
	if len(req.Content.Data) > 0 {
		pushBody["data"] = req.Content.Data
	}
	bodyRaw, err := json.Marshal(pushBody)
	if err != nil {
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.Internal
	}

	total, err := s.campaignStore.CountAudience(ctx, sdkAppID, cond)
	if err != nil {
		s.log.Error("count campaign audience failed", "sdk_app_id", sdkAppID, "err", err)
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.Internal
	}

	now := time.Now().UTC()
	campaignID := "camp_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	pushBody["campaign_id"] = campaignID
	bodyRaw, _ = json.Marshal(pushBody)

	c := &Campaign{
		SDKAppID:     sdkAppID,
		CampaignID:   campaignID,
		Title:        title,
		FromID:       fromID,
		BodyJSON:     bodyRaw,
		AudienceType: audienceType,
		Condition:    cond,
		OnlineOnly:   onlineOnly,
		Status:       CampaignPending,
		TotalTargets: total,
		CreatedBy:    adminUser,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.campaignStore.CreateCampaign(ctx, c); err != nil {
		s.log.Error("create campaign failed", "sdk_app_id", sdkAppID, "err", err)
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.Internal
	}

	payload, _ := json.Marshal(mq.CampaignPayload{CampaignID: campaignID})
	topic := s.cfg.MQ.TopicPushCampaign
	if topic == "" {
		topic = mq.TopicPushCampaign
	}
	if err := s.broker.Publish(ctx, mq.Envelope{
		Topic:    topic,
		SDKAppID: sdkAppID,
		Payload:  payload,
	}); err != nil {
		s.log.Error("publish campaign task failed", "sdk_app_id", sdkAppID, "campaign_id", campaignID, "err", err)
		_ = s.campaignStore.FinishCampaign(ctx, sdkAppID, campaignID, CampaignFailed, "publish mq failed", time.Now().UTC())
		s.metrics.CampaignCreateFail.Add(1)
		return nil, errcode.Internal
	}

	s.metrics.CampaignCreateOK.Add(1)
	return map[string]any{
		"campaign_id":   campaignID,
		"status":        CampaignPending,
		"audience_type": audienceType,
		"total_targets": total,
		"online_only":   onlineOnly,
	}, errcode.OK
}

// GetCampaignByAdmin 处理 GET /push/campaigns/{id}。
func (s *Service) GetCampaignByAdmin(ctx context.Context, sdkAppID, campaignID string) (any, int) {
	if s.campaignStore == nil {
		return nil, errcode.Internal
	}
	campaignID = strings.TrimSpace(campaignID)
	if !validID(campaignID) {
		return nil, errcode.PushCampaignInvalidParam
	}
	c, err := s.campaignStore.GetCampaign(ctx, sdkAppID, campaignID)
	if err != nil {
		s.log.Error("get campaign failed", "sdk_app_id", sdkAppID, "campaign_id", campaignID, "err", err)
		return nil, errcode.Internal
	}
	if c == nil {
		return nil, errcode.PushCampaignNotFound
	}
	return campaignToMap(c), errcode.OK
}

// HandleCampaign 消费 im.push.campaign：处理一批目标后必要时续跑。
func (s *Service) HandleCampaign(ctx context.Context, env mq.Envelope) error {
	if s.campaignStore == nil {
		return fmt.Errorf("campaign store not configured")
	}
	var p mq.CampaignPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode campaign payload: %w", err)
	}
	campaignID := strings.TrimSpace(p.CampaignID)
	if campaignID == "" {
		return fmt.Errorf("empty campaign_id")
	}
	c, err := s.campaignStore.GetCampaign(ctx, env.SDKAppID, campaignID)
	if err != nil {
		s.metrics.CampaignBatchFail.Add(1)
		return fmt.Errorf("load campaign: %w", err)
	}
	if c == nil {
		s.metrics.CampaignBatchFail.Add(1)
		return fmt.Errorf("campaign not found: %s", campaignID)
	}
	if c.Status == CampaignDone || c.Status == CampaignFailed || c.Status == CampaignCancelled {
		return nil
	}

	now := time.Now().UTC()
	if err := s.campaignStore.MarkCampaignRunning(ctx, env.SDKAppID, campaignID, now); err != nil {
		s.metrics.CampaignBatchFail.Add(1)
		return fmt.Errorf("mark running: %w", err)
	}

	batchSize := s.cfg.Campaign.BatchSize
	if batchSize <= 0 {
		batchSize = 200
	}
	users, err := s.campaignStore.ListAudience(ctx, env.SDKAppID, c.Condition, c.CursorUserID, batchSize)
	if err != nil {
		s.metrics.CampaignBatchFail.Add(1)
		_ = s.campaignStore.FinishCampaign(ctx, env.SDKAppID, campaignID, CampaignFailed, err.Error(), time.Now().UTC())
		return fmt.Errorf("list audience: %w", err)
	}
	if len(users) == 0 {
		if err := s.campaignStore.FinishCampaign(ctx, env.SDKAppID, campaignID, CampaignDone, "", time.Now().UTC()); err != nil {
			s.metrics.CampaignBatchFail.Add(1)
			return fmt.Errorf("finish campaign: %w", err)
		}
		s.metrics.CampaignBatchOK.Add(1)
		return nil
	}

	var body map[string]any
	if err := json.Unmarshal(c.BodyJSON, &body); err != nil {
		s.metrics.CampaignBatchFail.Add(1)
		_ = s.campaignStore.FinishCampaign(ctx, env.SDKAppID, campaignID, CampaignFailed, "invalid body_json", time.Now().UTC())
		return fmt.Errorf("decode body_json: %w", err)
	}

	sent, fail := 0, 0
	for _, uid := range users {
		if err := ctx.Err(); err != nil {
			return err
		}
		pushID := "p_camp_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		delivered := 0
		if s.pusher != nil {
			delivered = s.pusher.PushToUser(env.SDKAppID, uid, cmdPushCampaign, pushID, body)
		}
		if delivered > 0 {
			sent++
			s.metrics.CampaignDeliverOK.Add(1)
			continue
		}
		if !c.OnlineOnly {
			// 离线 stub：复用设备列举写日志，与聊天离线推送隔离计数。
			devs, listErr := s.ListOfflineDevices(ctx, env.SDKAppID, uid)
			if listErr != nil {
				s.log.Warn("campaign list offline devices failed", "sdk_app_id", env.SDKAppID, "user", uid, "err", listErr)
				fail++
				s.metrics.CampaignDeliverFail.Add(1)
				continue
			}
			for _, d := range devs {
				s.log.Info("campaign offline push stub",
					"sdk_app_id", env.SDKAppID,
					"campaign_id", campaignID,
					"user", uid,
					"device_id", d.DeviceID,
					"vendor", d.Vendor,
					"token_tail", d.TokenTail,
				)
			}
			sent++
			s.metrics.CampaignDeliverOK.Add(1)
			if s.metrics != nil {
				s.metrics.OfflinePushStub.Add(int64(len(devs)))
			}
			continue
		}
		// 仅在线：无连接视为本批跳过，计入 fail 便于观测。
		fail++
		s.metrics.CampaignDeliverFail.Add(1)
	}

	cursor := users[len(users)-1]
	if err := s.campaignStore.UpdateCampaignProgress(ctx, env.SDKAppID, campaignID, cursor, sent, fail, time.Now().UTC()); err != nil {
		s.metrics.CampaignBatchFail.Add(1)
		return fmt.Errorf("update progress: %w", err)
	}

	if len(users) < batchSize {
		if err := s.campaignStore.FinishCampaign(ctx, env.SDKAppID, campaignID, CampaignDone, "", time.Now().UTC()); err != nil {
			s.metrics.CampaignBatchFail.Add(1)
			return fmt.Errorf("finish campaign: %w", err)
		}
		s.metrics.CampaignBatchOK.Add(1)
		return nil
	}

	// 还有后续批次：限流后自续投递，保持与聊天推送 topic 隔离。
	if s.cfg.Campaign.BatchInterval > 0 {
		timer := time.NewTimer(s.cfg.Campaign.BatchInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	if s.broker == nil {
		s.metrics.CampaignBatchFail.Add(1)
		return fmt.Errorf("broker not configured for campaign continue")
	}
	payload, _ := json.Marshal(mq.CampaignPayload{CampaignID: campaignID})
	topic := s.cfg.MQ.TopicPushCampaign
	if topic == "" {
		topic = mq.TopicPushCampaign
	}
	if err := s.broker.Publish(ctx, mq.Envelope{
		Topic:    topic,
		SDKAppID: env.SDKAppID,
		TraceID:  env.TraceID,
		Payload:  payload,
	}); err != nil {
		s.metrics.CampaignBatchFail.Add(1)
		return fmt.Errorf("republish campaign: %w", err)
	}
	s.metrics.CampaignBatchOK.Add(1)
	return nil
}

func campaignToMap(c *Campaign) map[string]any {
	out := map[string]any{
		"campaign_id":    c.CampaignID,
		"title":          c.Title,
		"from_id":        c.FromID,
		"audience_type":  c.AudienceType,
		"condition":      c.Condition,
		"online_only":    c.OnlineOnly,
		"status":         c.Status,
		"total_targets":  c.TotalTargets,
		"sent_count":     c.SentCount,
		"fail_count":     c.FailCount,
		"cursor_user_id": c.CursorUserID,
		"created_by":     c.CreatedBy,
		"error_message":  c.ErrorMessage,
		"created_at":     c.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":     c.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
	if c.FinishedAt != nil {
		out["finished_at"] = c.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	var body any
	if json.Unmarshal(c.BodyJSON, &body) == nil {
		out["content"] = body
	}
	return out
}

func normalizeTags(in []string, maxN int) ([]string, bool) {
	if maxN <= 0 {
		maxN = 20
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		t := strings.TrimSpace(raw)
		if t == "" || strings.Contains(t, ":") || utf8.RuneCountInString(t) > 64 {
			return nil, false
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	if len(out) > maxN {
		return nil, false
	}
	return out, true
}

func normalizeCondition(c TagCondition, maxN int) (TagCondition, bool) {
	and, ok := normalizeTags(c.TagsAnd, maxN)
	if !ok {
		return TagCondition{}, false
	}
	or, ok := normalizeTags(c.TagsOr, maxN)
	if !ok {
		return TagCondition{}, false
	}
	not, ok := normalizeTags(c.TagsNot, maxN)
	if !ok {
		return TagCondition{}, false
	}
	return TagCondition{TagsAnd: and, TagsOr: or, TagsNot: not}, true
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
