package desk

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"im/internal/c2c"
	"im/internal/mq"
	"im/internal/pkg/errcode"
)

// BotPublisher 定义向 im.desk.bot 投递任务的最小接口。
type BotPublisher interface {
	Publish(ctx context.Context, env mq.Envelope) error
}

// SetBroker 注入 MQ Broker，用于 AfterSend 投递 Bot 任务。
func (s *Service) SetBroker(b BotPublisher) {
	s.broker = b
}

// UpsertBot 管理端创建/更新机器人配置。
func (s *Service) UpsertBot(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	var req struct {
		BotID         string        `json:"bot_id"`
		Name          string        `json:"name"`
		Welcome       string        `json:"welcome"`
		FAQ           []FAQItem     `json:"faq"`
		TransferRules TransferRules `json:"transfer_rules"`
		PromptVersion string        `json:"prompt_version"`
		LLMQuotaDaily int           `json:"llm_quota_daily"`
		Enabled       *bool         `json:"enabled"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.DeskInvalidParam
	}
	botID := strings.TrimSpace(req.BotID)
	if botID == "" {
		botID = s.cfg.Desk.DefaultBotID
	}
	if strings.Contains(botID, ":") || len(botID) > 64 {
		return nil, errcode.DeskInvalidParam
	}
	welcome := strings.TrimSpace(req.Welcome)
	if welcome == "" {
		welcome = "您好，我是智能客服，请问有什么可以帮您？"
	}
	if len(welcome) > 1024 {
		return nil, errcode.DeskInvalidParam
	}
	faq := normalizeFAQ(req.FAQ)
	tr := normalizeTransferRules(req.TransferRules, s.cfg.Desk.FAQMissThreshold)
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	now := time.Now().UTC()
	b := &Bot{
		SDKAppID:      sdkAppID,
		BotID:         botID,
		Name:          strings.TrimSpace(req.Name),
		Welcome:       welcome,
		FAQ:           faq,
		TransferRules: tr,
		PromptVersion: strings.TrimSpace(req.PromptVersion),
		LLMQuotaDaily: req.LLMQuotaDaily,
		Enabled:       enabled,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if b.Name == "" {
		b.Name = botID
	}
	if err := s.store.UpsertBot(ctx, b); err != nil {
		s.log.Error("desk.upsert bot", "err", err)
		return nil, errcode.Internal
	}
	return botView(b), errcode.OK
}

// GetBots 查询机器人列表或单个。
func (s *Service) GetBots(ctx context.Context, sdkAppID, botID string) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	botID = strings.TrimSpace(botID)
	if botID != "" {
		b, err := s.store.GetBot(ctx, sdkAppID, botID)
		if err != nil {
			return nil, errcode.Internal
		}
		if b == nil {
			return nil, errcode.DeskNotFound
		}
		return botView(b), errcode.OK
	}
	list, err := s.store.ListBots(ctx, sdkAppID, 50)
	if err != nil {
		return nil, errcode.Internal
	}
	views := make([]map[string]any, 0, len(list))
	for _, b := range list {
		views = append(views, botView(b))
	}
	return map[string]any{"bots": views}, errcode.OK
}

// UpsertKnowledge 管理端导入/更新知识文档。
func (s *Service) UpsertKnowledge(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	var req struct {
		DocID    string   `json:"doc_id"`
		BotID    string   `json:"bot_id"`
		Title    string   `json:"title"`
		Keywords []string `json:"keywords"`
		Content  string   `json:"content"`
		Source   string   `json:"source"`
		Status   string   `json:"status"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.DeskInvalidParam
	}
	botID := strings.TrimSpace(req.BotID)
	if botID == "" {
		botID = s.cfg.Desk.DefaultBotID
	}
	title := strings.TrimSpace(req.Title)
	content := strings.TrimSpace(req.Content)
	if title == "" || content == "" || strings.Contains(botID, ":") {
		return nil, errcode.DeskInvalidParam
	}
	docID := strings.TrimSpace(req.DocID)
	if docID == "" {
		docID = "kd_" + newID()
	}
	if strings.Contains(docID, ":") {
		return nil, errcode.DeskInvalidParam
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "upload"
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = KnowledgeIndexed
	}
	if status != KnowledgeIndexed && status != KnowledgeFailed && status != KnowledgePending {
		return nil, errcode.DeskInvalidParam
	}
	now := time.Now().UTC()
	d := &KnowledgeDoc{
		SDKAppID:  sdkAppID,
		DocID:     docID,
		BotID:     botID,
		Title:     title,
		Keywords:  normalizeKeywords(req.Keywords),
		Content:   content,
		Source:    source,
		Status:    status,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.UpsertKnowledgeDoc(ctx, d); err != nil {
		s.log.Error("desk.upsert knowledge", "err", err)
		return nil, errcode.Internal
	}
	return knowledgeView(d), errcode.OK
}

// ListKnowledge 按 bot_id 列举知识文档。
func (s *Service) ListKnowledge(ctx context.Context, sdkAppID, botID string) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return nil, errcode.DeskInvalidParam
	}
	list, err := s.store.ListKnowledgeDocs(ctx, sdkAppID, botID, "", 100)
	if err != nil {
		return nil, errcode.Internal
	}
	views := make([]map[string]any, 0, len(list))
	for _, d := range list {
		views = append(views, knowledgeView(d))
	}
	return map[string]any{"docs": views}, errcode.OK
}

// OnC2CAfterSend 实现 c2c.AfterSendHook：过滤发往虚拟客服号且处于 bot_serving 的消息，投递 im.desk.bot。
func (s *Service) OnC2CAfterSend(ctx context.Context, ev c2c.AfterSendEvent) {
	if !s.cfg.Desk.Enabled || s.broker == nil {
		return
	}
	if ev.FromID == "" || ev.ToID == "" || ev.MsgType != c2c.MsgText {
		return
	}
	// 机器人/坐席代发消息带 bot_id 或 agent_id，避免回环。
	if ev.Content != nil {
		if _, ok := ev.Content["bot_id"]; ok {
			return
		}
		if _, ok := ev.Content["agent_id"]; ok {
			return
		}
	}
	sess, err := s.store.FindOpenSessionByUser(ctx, ev.SDKAppID, ev.FromID)
	if err != nil || sess == nil {
		return
	}
	if sess.State != StateBotServing || sess.ImPeerID != ev.ToID {
		return
	}
	botID := sess.BotID
	if botID == "" {
		botID = s.cfg.Desk.DefaultBotID
	}
	payload, err := json.Marshal(mq.DeskBotPayload{
		SessionID: sess.SessionID,
		BotID:     botID,
		UserID:    sess.UserID,
		ImPeerID:  sess.ImPeerID,
		MsgID:     ev.MsgID,
		MsgType:   ev.MsgType,
		Content:   ev.Content,
		CreatedAt: ev.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		s.metrics.DeskBotPublishFail.Add(1)
		return
	}
	topic := s.cfg.MQ.TopicDeskBot
	if topic == "" {
		topic = mq.TopicDeskBot
	}
	if err := s.broker.Publish(ctx, mq.Envelope{
		Topic:    topic,
		SDKAppID: ev.SDKAppID,
		Payload:  payload,
	}); err != nil {
		s.log.Warn("desk.bot publish failed",
			"sdk_app_id", ev.SDKAppID,
			"session_id", sess.SessionID,
			"err", err,
		)
		s.metrics.DeskBotPublishFail.Add(1)
		return
	}
	s.metrics.DeskBotPublishOK.Add(1)
}

// HandleBot 消费 im.desk.bot：FAQ/知识库匹配回复或按规则转人工。
func (s *Service) HandleBot(ctx context.Context, env mq.Envelope) error {
	var p mq.DeskBotPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode desk bot payload: %w", err)
	}
	if p.SessionID == "" || p.UserID == "" || p.ImPeerID == "" {
		return fmt.Errorf("invalid desk bot payload")
	}
	sess, err := s.store.GetSession(ctx, env.SDKAppID, p.SessionID)
	if err != nil {
		s.metrics.DeskBotReplyFail.Add(1)
		return fmt.Errorf("get session: %w", err)
	}
	if sess == nil || sess.State != StateBotServing {
		return nil
	}
	botID := p.BotID
	if botID == "" {
		botID = sess.BotID
	}
	if botID == "" {
		botID = s.cfg.Desk.DefaultBotID
	}
	bot, err := s.resolveBot(ctx, env.SDKAppID, botID)
	if err != nil {
		s.metrics.DeskBotReplyFail.Add(1)
		return err
	}
	if bot == nil || !bot.Enabled {
		_, code := s.enterQueue(ctx, sess, time.Now().UTC())
		if code != errcode.OK {
			s.metrics.DeskBotReplyFail.Add(1)
			return fmt.Errorf("transfer when bot disabled code=%d", code)
		}
		s.metrics.DeskBotTransferOK.Add(1)
		return nil
	}

	text := extractText(p.Content)
	if text == "" {
		return nil
	}
	norm := normalizeQuery(text)

	if matchKeywords(norm, bot.TransferRules.Keywords) {
		_ = s.store.ResetBotMiss(ctx, env.SDKAppID, sess.SessionID)
		_ = s.sendBotTip(ctx, sess, bot.BotID, "正在为您转接人工客服…")
		_, code := s.enterQueue(ctx, sess, time.Now().UTC())
		if code != errcode.OK {
			s.metrics.DeskBotReplyFail.Add(1)
			return fmt.Errorf("transfer human code=%d", code)
		}
		s.metrics.DeskBotTransferOK.Add(1)
		return nil
	}

	if answer := matchFAQ(norm, bot.FAQ); answer != "" {
		_ = s.store.ResetBotMiss(ctx, env.SDKAppID, sess.SessionID)
		if err := s.sendBotText(ctx, sess, bot.BotID, answer); err != nil {
			s.metrics.DeskBotReplyFail.Add(1)
			return err
		}
		s.metrics.DeskBotReplyOK.Add(1)
		return nil
	}

	docs, err := s.store.ListKnowledgeDocs(ctx, env.SDKAppID, bot.BotID, KnowledgeIndexed, 100)
	if err != nil {
		s.metrics.DeskBotReplyFail.Add(1)
		return fmt.Errorf("list knowledge: %w", err)
	}
	if answer := matchKnowledge(norm, docs); answer != "" {
		_ = s.store.ResetBotMiss(ctx, env.SDKAppID, sess.SessionID)
		if err := s.sendBotText(ctx, sess, bot.BotID, answer); err != nil {
			s.metrics.DeskBotReplyFail.Add(1)
			return err
		}
		s.metrics.DeskBotReplyOK.Add(1)
		return nil
	}

	miss, err := s.store.IncrBotMiss(ctx, env.SDKAppID, sess.SessionID, s.cfg.Desk.SessionTTL)
	if err != nil {
		s.metrics.DeskBotReplyFail.Add(1)
		return fmt.Errorf("incr bot miss: %w", err)
	}
	threshold := bot.TransferRules.FAQMissThreshold
	if threshold <= 0 {
		threshold = s.cfg.Desk.FAQMissThreshold
	}
	if int(miss) >= threshold {
		_ = s.store.ResetBotMiss(ctx, env.SDKAppID, sess.SessionID)
		_ = s.sendBotTip(ctx, sess, bot.BotID, "未能解答您的问题，正在为您转接人工客服…")
		_, code := s.enterQueue(ctx, sess, time.Now().UTC())
		if code != errcode.OK {
			s.metrics.DeskBotReplyFail.Add(1)
			return fmt.Errorf("transfer on faq miss code=%d", code)
		}
		s.metrics.DeskBotTransferOK.Add(1)
		return nil
	}
	fallback := strings.TrimSpace(bot.TransferRules.FallbackReply)
	if fallback == "" {
		fallback = "抱歉未能理解您的问题，您可以换个问法或回复「人工」转接坐席。"
	}
	if err := s.sendBotText(ctx, sess, bot.BotID, fallback); err != nil {
		s.metrics.DeskBotReplyFail.Add(1)
		return err
	}
	s.metrics.DeskBotReplyOK.Add(1)
	return nil
}

func (s *Service) enterBotServing(ctx context.Context, sess *Session, botID string, now time.Time) (SessionView, int) {
	bot, err := s.resolveBot(ctx, sess.SDKAppID, botID)
	if err != nil {
		return SessionView{}, errcode.Internal
	}
	if bot == nil {
		return SessionView{}, errcode.DeskNotFound
	}
	if !bot.Enabled {
		return s.enterQueue(ctx, sess, now)
	}
	sess.State = StateBotServing
	sess.BotID = bot.BotID
	sess.UpdatedAt = now
	if err := s.persistSession(ctx, sess); err != nil {
		return SessionView{}, errcode.Internal
	}
	s.pushSessionEvent(sess, EventBotServing, 0, "")
	_ = s.sendBotText(ctx, sess, bot.BotID, bot.Welcome)
	return sess.toView(0), errcode.OK
}

func (s *Service) resolveBot(ctx context.Context, sdkAppID, botID string) (*Bot, error) {
	if botID == "" {
		botID = s.cfg.Desk.DefaultBotID
	}
	b, err := s.store.GetBot(ctx, sdkAppID, botID)
	if err != nil {
		return nil, err
	}
	if b != nil {
		return b, nil
	}
	if botID != s.cfg.Desk.DefaultBotID {
		return nil, nil
	}
	now := time.Now().UTC()
	b = &Bot{
		SDKAppID: sdkAppID,
		BotID:    s.cfg.Desk.DefaultBotID,
		Name:     "默认机器人",
		Welcome:  "您好，我是智能客服，请问有什么可以帮您？回复「人工」可转接坐席。",
		FAQ:      nil,
		TransferRules: TransferRules{
			Keywords:         []string{"人工", "转人工", "客服"},
			FAQMissThreshold: s.cfg.Desk.FAQMissThreshold,
			FallbackReply:    "抱歉未能理解您的问题，您可以换个问法或回复「人工」转接坐席。",
		},
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.UpsertBot(ctx, b); err != nil {
		return nil, err
	}
	return b, nil
}

func (s *Service) sendBotText(ctx context.Context, sess *Session, botID, text string) error {
	if s.c2c == nil || sess.ImPeerID == "" || sess.UserID == "" {
		return nil
	}
	_, code := s.c2c.SendSystem(ctx, sess.SDKAppID, sess.ImPeerID, c2c.SendReq{
		To:   sess.UserID,
		Type: c2c.MsgText,
		Content: map[string]any{
			"text":       text,
			"session_id": sess.SessionID,
			"bot_id":     botID,
		},
		ClientMsgID: "desk_bot_" + uuid.NewString(),
	}, c2c.SystemSendOptions{SkipBlacklist: true, SkipBeforeCallback: true})
	if code != errcode.OK {
		return fmt.Errorf("send bot text code=%d", code)
	}
	return nil
}

func (s *Service) sendBotTip(ctx context.Context, sess *Session, botID, text string) error {
	if s.c2c == nil || sess.ImPeerID == "" || sess.UserID == "" {
		return nil
	}
	_, code := s.c2c.SendSystem(ctx, sess.SDKAppID, sess.ImPeerID, c2c.SendReq{
		To:   sess.UserID,
		Type: c2c.MsgDeskTips,
		Content: map[string]any{
			"text":       text,
			"session_id": sess.SessionID,
			"bot_id":     botID,
		},
		ClientMsgID: "desk_bot_tip_" + uuid.NewString(),
	}, c2c.SystemSendOptions{SkipBlacklist: true, SkipBeforeCallback: true, SkipModeration: true})
	if code != errcode.OK {
		return fmt.Errorf("send bot tip code=%d", code)
	}
	return nil
}

func extractText(content map[string]any) string {
	if content == nil {
		return ""
	}
	if v, ok := content["text"]; ok {
		switch t := v.(type) {
		case string:
			return strings.TrimSpace(t)
		}
	}
	return ""
}

func normalizeQuery(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func normalizeKeywords(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, k := range in {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	return out
}

func normalizeFAQ(in []FAQItem) []FAQItem {
	out := make([]FAQItem, 0, len(in))
	for _, item := range in {
		answer := strings.TrimSpace(item.Answer)
		kws := normalizeKeywords(item.Keywords)
		if answer == "" || len(kws) == 0 {
			continue
		}
		out = append(out, FAQItem{Keywords: kws, Answer: answer})
	}
	return out
}

func normalizeTransferRules(in TransferRules, defaultMiss int) TransferRules {
	tr := TransferRules{
		Keywords:         normalizeKeywords(in.Keywords),
		FAQMissThreshold: in.FAQMissThreshold,
		FallbackReply:    strings.TrimSpace(in.FallbackReply),
	}
	if len(tr.Keywords) == 0 {
		tr.Keywords = []string{"人工", "转人工", "客服"}
	}
	if tr.FAQMissThreshold <= 0 {
		tr.FAQMissThreshold = defaultMiss
	}
	if tr.FallbackReply == "" {
		tr.FallbackReply = "抱歉未能理解您的问题，您可以换个问法或回复「人工」转接坐席。"
	}
	return tr
}

func matchKeywords(normQuery string, keywords []string) bool {
	for _, kw := range keywords {
		n := normalizeQuery(kw)
		if n != "" && strings.Contains(normQuery, n) {
			return true
		}
	}
	return false
}

func matchFAQ(normQuery string, faq []FAQItem) string {
	for _, item := range faq {
		if matchKeywords(normQuery, item.Keywords) {
			return item.Answer
		}
	}
	return ""
}

func matchKnowledge(normQuery string, docs []*KnowledgeDoc) string {
	for _, d := range docs {
		if d == nil || d.Status != KnowledgeIndexed {
			continue
		}
		if normalizeQuery(d.Title) != "" && strings.Contains(normQuery, normalizeQuery(d.Title)) {
			return d.Content
		}
		if matchKeywords(normQuery, d.Keywords) {
			return d.Content
		}
	}
	return ""
}

func botView(b *Bot) map[string]any {
	return map[string]any{
		"bot_id":          b.BotID,
		"name":            b.Name,
		"welcome":         b.Welcome,
		"faq":             b.FAQ,
		"transfer_rules":  b.TransferRules,
		"prompt_version":  b.PromptVersion,
		"llm_quota_daily": b.LLMQuotaDaily,
		"enabled":         b.Enabled,
		"updated_at":      b.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

func knowledgeView(d *KnowledgeDoc) map[string]any {
	return map[string]any{
		"doc_id":     d.DocID,
		"bot_id":     d.BotID,
		"title":      d.Title,
		"keywords":   d.Keywords,
		"content":    d.Content,
		"source":     d.Source,
		"status":     d.Status,
		"updated_at": d.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}
