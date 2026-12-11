// Package moderation 实现 S11 内容审核：同步敏感词、异步多媒体送审、违规撤回与管理词库 API。
package moderation

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"im/internal/config"
	"im/internal/mq"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

// DataStore 定义审核服务依赖的最小存储接口。
type DataStore interface {
	GetStrategy(ctx context.Context, sdkAppID string) (*Strategy, error)
	UpsertStrategy(ctx context.Context, st *Strategy) error
	ListEnabledWords(ctx context.Context, sdkAppID string) ([]Word, error)
	ListWords(ctx context.Context, sdkAppID, afterWord string, limit int) ([]Word, bool, error)
	UpsertWord(ctx context.Context, w *Word) error
	DeleteWord(ctx context.Context, sdkAppID, word string) (bool, error)
	InsertHit(ctx context.Context, h *Hit) error
	HasHitForMsgAction(ctx context.Context, sdkAppID, msgID, action string) (bool, error)
	ListHits(ctx context.Context, sdkAppID, fromID string, limit int) ([]Hit, error)
	WordsVersion(ctx context.Context, sdkAppID string) (int64, error)
}

// MessageRevoker 定义异步违规后强制撤回消息的最小接口。
type MessageRevoker interface {
	ForceRevokeC2C(ctx context.Context, sdkAppID, msgID string) error
	ForceRevokeGroup(ctx context.Context, sdkAppID, msgID string) error
}

type wordsCacheEntry struct {
	version int64
	words   []Word
	expire  time.Time
}

// Service 编排同步/异步审核与管理接口。
type Service struct {
	cfg       *config.Config
	store     DataStore
	adapter   Adapter
	broker    mq.Broker
	revoker   MessageRevoker
	log       *slog.Logger
	metrics   *metrics.Counters
	mu        sync.Mutex
	wordCache map[string]wordsCacheEntry
}

// New 创建审核服务；adapter 为空时使用 LocalAdapter。
func New(
	cfg *config.Config,
	store DataStore,
	adapter Adapter,
	log *slog.Logger,
	m *metrics.Counters,
) *Service {
	if adapter == nil {
		adapter = LocalAdapter{}
	}
	return &Service{
		cfg:       cfg,
		store:     store,
		adapter:   adapter,
		log:       log,
		metrics:   m,
		wordCache: make(map[string]wordsCacheEntry),
	}
}

// SetBroker 注入 MQ（异步送审）。
func (s *Service) SetBroker(b mq.Broker) {
	s.broker = b
}

// SetRevoker 注入撤回执行器（Worker 异步处置）。
func (s *Service) SetRevoker(r MessageRevoker) {
	s.revoker = r
}

// CheckSend 在发送路径执行同步审核；返回裁决与业务错误码。
// 命中 block 时返回 errcode.ModerationBlocked；引擎异常按 fail_open 决策。
func (s *Service) CheckSend(ctx context.Context, in CheckInput) (*Decision, int) {
	if s == nil || s.cfg == nil || !s.cfg.Moderation.Enabled {
		return &Decision{Action: actionPass}, errcode.OK
	}
	st, err := s.resolveStrategy(ctx, in.SDKAppID)
	if err != nil {
		s.log.Warn("moderation load strategy failed", "sdk_app_id", in.SDKAppID, "err", err)
		if s.failOpen(nil) {
			return &Decision{Action: actionPass}, errcode.OK
		}
		return nil, errcode.ModerationBlocked
	}
	if st == nil || !st.Enabled {
		return &Decision{Action: actionPass}, errcode.OK
	}

	scene := sceneOfMsgType(in.MsgType)
	if scene == sceneText || scene == sceneCustom {
		if !st.Sync.TextKeyword {
			s.metrics.ModerationSyncPass.Add(1)
			return &Decision{Action: actionPass}, errcode.OK
		}
		text := extractText(in.Content)
		if st.Sync.MaxTextLen > 0 && len(text) > st.Sync.MaxTextLen {
			s.metrics.ModerationSyncBlock.Add(1)
			return &Decision{Action: actionBlock, Labels: []string{"max_text_len"}, Detail: "text too long"}, errcode.ModerationBlocked
		}
		words, err := s.loadWords(ctx, in.SDKAppID)
		if err != nil {
			s.log.Warn("moderation load words failed", "sdk_app_id", in.SDKAppID, "err", err)
			if s.failOpen(st) {
				return &Decision{Action: actionPass}, errcode.OK
			}
			return nil, errcode.ModerationBlocked
		}
		hit := matchWords(text, words)
		if hit == nil {
			s.metrics.ModerationSyncPass.Add(1)
			return &Decision{Action: actionPass}, errcode.OK
		}
		dec := &Decision{
			Action: hit.Action,
			Labels: []string{hit.Label},
			Detail: "word:" + hit.Word,
		}
		if dec.Action == "" {
			dec.Action = actionBlock
		}
		if dec.Action == actionReplace {
			masked := replaceMask(text, hit.Word)
			content := cloneContent(in.Content)
			content["text"] = masked
			dec.Content = content
			_ = s.recordHit(ctx, in, scene, dec, "system")
			s.metrics.ModerationSyncPass.Add(1)
			return dec, errcode.OK
		}
		_ = s.recordHit(ctx, in, scene, dec, "system")
		s.metrics.ModerationSyncBlock.Add(1)
		return dec, errcode.ModerationBlocked
	}

	// 富媒体同步阶段默认放行，异步 Worker 再审。
	s.metrics.ModerationSyncPass.Add(1)
	return &Decision{Action: actionPass}, errcode.OK
}

// PublishAudit 在消息落库成功后投递异步审核任务（富媒体或开启 text_model 时）。
func (s *Service) PublishAudit(ctx context.Context, in CheckInput) error {
	if s == nil || s.cfg == nil || !s.cfg.Moderation.Enabled || s.broker == nil {
		return nil
	}
	st, err := s.resolveStrategy(ctx, in.SDKAppID)
	if err != nil || st == nil || !st.Enabled {
		return nil
	}
	if !s.needAsync(st, in.MsgType) {
		return nil
	}
	payload, err := json.Marshal(mq.MsgAuditPayload{
		ChatType:  in.ChatType,
		MsgID:     in.MsgID,
		FromID:    in.FromID,
		TargetID:  in.TargetID,
		MsgType:   in.MsgType,
		Content:   in.Content,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return fmt.Errorf("marshal audit payload: %w", err)
	}
	topic := s.cfg.MQ.TopicMsgAudit
	if topic == "" {
		topic = mq.TopicMsgAudit
	}
	return s.broker.Publish(ctx, mq.Envelope{
		Topic:    topic,
		SDKAppID: in.SDKAppID,
		TraceID:  uuid.NewString(),
		Payload:  payload,
	})
}

// HandleAudit 消费 im.msg.audit：调用 Adapter，违规则写命中并强制撤回。
func (s *Service) HandleAudit(ctx context.Context, env mq.Envelope) error {
	if s == nil || !s.cfg.Moderation.Enabled {
		return nil
	}
	var p mq.MsgAuditPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode audit payload: %w", err)
	}
	if p.MsgID == "" || p.ChatType == "" {
		return fmt.Errorf("invalid audit payload")
	}
	st, err := s.resolveStrategy(ctx, env.SDKAppID)
	if err != nil {
		s.metrics.ModerationAsyncFail.Add(1)
		return fmt.Errorf("resolve strategy: %w", err)
	}
	if st == nil || !st.Enabled {
		return nil
	}

	dec, err := s.runAsyncCheck(ctx, st, p)
	if err != nil {
		s.metrics.ModerationAsyncFail.Add(1)
		if s.failOpen(st) {
			s.log.Warn("moderation async check failed, fail-open", "sdk_app_id", env.SDKAppID, "msg_id", p.MsgID, "err", err)
			return nil
		}
		return err
	}
	if dec == nil || dec.Action == actionPass || dec.Action == "" {
		s.metrics.ModerationAsyncOK.Add(1)
		return nil
	}
	if dec.Action == actionReview {
		in := CheckInput{
			SDKAppID: env.SDKAppID, ChatType: p.ChatType, FromID: p.FromID,
			TargetID: p.TargetID, MsgType: p.MsgType, Content: p.Content, MsgID: p.MsgID,
		}
		_ = s.recordHit(ctx, in, sceneOfMsgType(p.MsgType), dec, "system")
		s.metrics.ModerationAsyncOK.Add(1)
		return nil
	}

	// block / 其他违规：先幂等查询，再撤回（可重入），最后写命中记录
	done, err := s.store.HasHitForMsgAction(ctx, env.SDKAppID, p.MsgID, actionRevoke)
	if err != nil {
		s.metrics.ModerationAsyncFail.Add(1)
		return err
	}
	if done {
		return nil
	}
	dec.Action = actionRevoke
	if s.revoker != nil && s.wantAction(st.Actions.OnBlock, actionRevoke) {
		switch p.ChatType {
		case chatTypeC2C:
			if err := s.revoker.ForceRevokeC2C(ctx, env.SDKAppID, p.MsgID); err != nil {
				s.metrics.ModerationAsyncFail.Add(1)
				return fmt.Errorf("force revoke c2c: %w", err)
			}
		case chatTypeGroup:
			if err := s.revoker.ForceRevokeGroup(ctx, env.SDKAppID, p.MsgID); err != nil {
				s.metrics.ModerationAsyncFail.Add(1)
				return fmt.Errorf("force revoke group: %w", err)
			}
		}
	}
	in := CheckInput{
		SDKAppID: env.SDKAppID, ChatType: p.ChatType, FromID: p.FromID,
		TargetID: p.TargetID, MsgType: p.MsgType, Content: p.Content, MsgID: p.MsgID,
	}
	if err := s.recordHit(ctx, in, sceneOfMsgType(p.MsgType), dec, "system"); err != nil {
		s.metrics.ModerationAsyncFail.Add(1)
		return err
	}
	s.metrics.ModerationAsyncBlock.Add(1)
	s.log.Info("moderation async revoke",
		"sdk_app_id", env.SDKAppID,
		"msg_id", p.MsgID,
		"chat_type", p.ChatType,
		"labels", dec.Labels,
	)
	return nil
}

func (s *Service) runAsyncCheck(ctx context.Context, st *Strategy, p mq.MsgAuditPayload) (*Decision, error) {
	scene := sceneOfMsgType(p.MsgType)
	switch scene {
	case sceneImage:
		if !st.Async.Image {
			return &Decision{Action: actionPass}, nil
		}
		return s.adapter.CheckImage(ctx, extractURL(p.Content))
	case sceneAudio:
		if !st.Async.Audio {
			return &Decision{Action: actionPass}, nil
		}
		return s.adapter.CheckAudio(ctx, extractURL(p.Content))
	case sceneVideo:
		if !st.Async.Video {
			return &Decision{Action: actionPass}, nil
		}
		return s.adapter.CheckVideo(ctx, extractURL(p.Content))
	case sceneFile:
		// 文件沿用图片适配器：按 URL 标记判定（本地 Mock）
		if !st.Async.Image {
			return &Decision{Action: actionPass}, nil
		}
		return s.adapter.CheckImage(ctx, extractURL(p.Content))
	case sceneText, sceneCustom:
		if !st.Async.TextModel {
			return &Decision{Action: actionPass}, nil
		}
		return s.adapter.CheckText(ctx, extractText(p.Content))
	default:
		return &Decision{Action: actionPass}, nil
	}
}

func (s *Service) needAsync(st *Strategy, msgType int) bool {
	switch sceneOfMsgType(msgType) {
	case sceneImage:
		return st.Async.Image
	case sceneAudio:
		return st.Async.Audio
	case sceneVideo:
		return st.Async.Video
	case sceneFile:
		return st.Async.Image
	case sceneText, sceneCustom:
		return st.Async.TextModel
	default:
		return false
	}
}

func (s *Service) resolveStrategy(ctx context.Context, sdkAppID string) (*Strategy, error) {
	st, err := s.store.GetStrategy(ctx, sdkAppID)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return DefaultStrategy(sdkAppID), nil
	}
	return st, nil
}

func (s *Service) failOpen(st *Strategy) bool {
	if st != nil && st.FailMode == failModeClosed {
		return false
	}
	if st != nil && st.FailMode == failModeOpen {
		return true
	}
	return s.cfg.Moderation.FailOpen
}

func (s *Service) loadWords(ctx context.Context, sdkAppID string) ([]Word, error) {
	ver, err := s.store.WordsVersion(ctx, sdkAppID)
	if err != nil {
		ver = 0
	}
	ttl := s.cfg.Moderation.WordCacheTTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	now := time.Now()
	s.mu.Lock()
	if ent, ok := s.wordCache[sdkAppID]; ok && ent.version == ver && now.Before(ent.expire) {
		words := ent.words
		s.mu.Unlock()
		return words, nil
	}
	s.mu.Unlock()

	words, err := s.store.ListEnabledWords(ctx, sdkAppID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.wordCache[sdkAppID] = wordsCacheEntry{version: ver, words: words, expire: now.Add(ttl)}
	s.mu.Unlock()
	return words, nil
}

func (s *Service) recordHit(ctx context.Context, in CheckInput, scene string, dec *Decision, operator string) error {
	if dec == nil {
		return nil
	}
	h := &Hit{
		SDKAppID: in.SDKAppID,
		MsgID:    in.MsgID,
		ChatType: in.ChatType,
		FromID:   in.FromID,
		TargetID: in.TargetID,
		Scene:    scene,
		Labels:   dec.Labels,
		Action:   dec.Action,
		Operator: operator,
		Detail:   truncate(dec.Detail, 500),
	}
	if h.Labels == nil {
		h.Labels = []string{}
	}
	return s.store.InsertHit(ctx, h)
}

func (s *Service) wantAction(actions []string, name string) bool {
	if len(actions) == 0 {
		return name == actionRevoke
	}
	for _, a := range actions {
		if a == name {
			return true
		}
	}
	return false
}

func cloneContent(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func truncate(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return s[:n]
}

// --- Admin API ---

// UpsertStrategyReq 为 Admin 写入策略请求体。
type UpsertStrategyReq struct {
	Sync     *SyncConfig    `json:"sync"`
	Async    *AsyncConfig   `json:"async"`
	Actions  *ActionsConfig `json:"actions"`
	FailMode string         `json:"fail_mode"`
	Enabled  *bool          `json:"enabled"`
}

// UpsertStrategyByAdmin 配置租户审核策略。
func (s *Service) UpsertStrategyByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	var req UpsertStrategyReq
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.ModerationInvalidParam
	}
	st, err := s.resolveStrategy(ctx, sdkAppID)
	if err != nil {
		s.log.Error("moderation admin get strategy failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	if req.Sync != nil {
		st.Sync = *req.Sync
	}
	if req.Async != nil {
		st.Async = *req.Async
	}
	if req.Actions != nil {
		st.Actions = *req.Actions
	}
	if req.FailMode != "" {
		if req.FailMode != failModeOpen && req.FailMode != failModeClosed {
			return nil, errcode.ModerationInvalidParam
		}
		st.FailMode = req.FailMode
	}
	if req.Enabled != nil {
		st.Enabled = *req.Enabled
	}
	st.SDKAppID = sdkAppID
	if err := s.store.UpsertStrategy(ctx, st); err != nil {
		s.log.Error("moderation admin upsert strategy failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{
		"sdk_app_id": sdkAppID,
		"sync":       st.Sync,
		"async":      st.Async,
		"actions":    st.Actions,
		"fail_mode":  st.FailMode,
		"enabled":    st.Enabled,
		"updated_at": st.UpdatedAt,
	}, errcode.OK
}

// UpsertWordsReq 为 Admin 维护词库请求体。
type UpsertWordsReq struct {
	Op    string `json:"op"` // upsert | delete；默认 upsert
	Words []struct {
		Word      string `json:"word"`
		MatchMode string `json:"match_mode"`
		Label     string `json:"label"`
		Action    string `json:"action"`
		Enabled   *bool  `json:"enabled"`
	} `json:"words"`
}

// UpsertWordsByAdmin 批量增删改敏感词。
func (s *Service) UpsertWordsByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	var req UpsertWordsReq
	if err := json.Unmarshal(body, &req); err != nil || len(req.Words) == 0 {
		return nil, errcode.ModerationInvalidParam
	}
	if req.Op == "" {
		req.Op = "upsert"
	}
	if req.Op != "upsert" && req.Op != "delete" {
		return nil, errcode.ModerationInvalidParam
	}
	affected := 0
	for _, item := range req.Words {
		word := strings.TrimSpace(item.Word)
		if word == "" || len(word) > 128 || strings.Contains(word, ":") {
			return nil, errcode.ModerationInvalidParam
		}
		if req.Op == "delete" {
			ok, err := s.store.DeleteWord(ctx, sdkAppID, word)
			if err != nil {
				s.log.Error("moderation delete word failed", "sdk_app_id", sdkAppID, "err", err)
				return nil, errcode.Internal
			}
			if ok {
				affected++
			}
			continue
		}
		matchMode := item.MatchMode
		if matchMode == "" {
			matchMode = matchFuzzy
		}
		if matchMode != matchExact && matchMode != matchFuzzy {
			return nil, errcode.ModerationInvalidParam
		}
		action := item.Action
		if action == "" {
			action = actionBlock
		}
		if action != actionBlock && action != actionReplace {
			return nil, errcode.ModerationInvalidParam
		}
		label := item.Label
		if label == "" {
			label = "default"
		}
		enabled := true
		if item.Enabled != nil {
			enabled = *item.Enabled
		}
		w := &Word{
			SDKAppID:  sdkAppID,
			Word:      word,
			MatchMode: matchMode,
			Label:     label,
			Action:    action,
			Enabled:   enabled,
		}
		if err := s.store.UpsertWord(ctx, w); err != nil {
			s.log.Error("moderation upsert word failed", "sdk_app_id", sdkAppID, "err", err)
			return nil, errcode.Internal
		}
		affected++
	}
	s.mu.Lock()
	delete(s.wordCache, sdkAppID)
	s.mu.Unlock()
	return map[string]any{"affected": affected, "op": req.Op}, errcode.OK
}

// GetStrategyByAdmin 回读租户当前审核策略（未落库时返回运行默认策略）。
func (s *Service) GetStrategyByAdmin(ctx context.Context, sdkAppID string) (any, int) {
	st, err := s.resolveStrategy(ctx, sdkAppID)
	if err != nil {
		s.log.Error("moderation admin get strategy failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{
		"sdk_app_id": sdkAppID,
		"sync":       st.Sync,
		"async":      st.Async,
		"actions":    st.Actions,
		"fail_mode":  st.FailMode,
		"enabled":    st.Enabled,
		"updated_at": st.UpdatedAt,
	}, errcode.OK
}

// ListWordsByAdmin 按 word 升序游标分页列出敏感词库（含禁用词）。
func (s *Service) ListWordsByAdmin(ctx context.Context, sdkAppID, afterWord string, limit int) (any, int) {
	words, hasMore, err := s.store.ListWords(ctx, sdkAppID, afterWord, limit)
	if err != nil {
		s.log.Error("moderation admin list words failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	items := make([]map[string]any, 0, len(words))
	for _, w := range words {
		items = append(items, map[string]any{
			"word":       w.Word,
			"match_mode": w.MatchMode,
			"label":      w.Label,
			"action":     w.Action,
			"enabled":    w.Enabled,
			"version":    w.Version,
			"updated_at": w.UpdatedAt,
		})
	}
	resp := map[string]any{"words": items, "has_more": hasMore}
	if hasMore && len(words) > 0 {
		resp["next_cursor"] = words[len(words)-1].Word
	}
	return resp, errcode.OK
}

// ListHitsByAdmin 查询命中记录。
func (s *Service) ListHitsByAdmin(ctx context.Context, sdkAppID, fromID string, limit int) (any, int) {
	hits, err := s.store.ListHits(ctx, sdkAppID, fromID, limit)
	if err != nil {
		s.log.Error("moderation list hits failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	items := make([]map[string]any, 0, len(hits))
	for _, h := range hits {
		items = append(items, map[string]any{
			"id":         h.ID,
			"msg_id":     h.MsgID,
			"chat_type":  h.ChatType,
			"from_id":    h.FromID,
			"target_id":  h.TargetID,
			"scene":      h.Scene,
			"labels":     h.Labels,
			"action":     h.Action,
			"operator":   h.Operator,
			"detail":     h.Detail,
			"created_at": h.CreatedAt,
		})
	}
	return map[string]any{"hits": items}, errcode.OK
}
