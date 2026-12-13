package desk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

// Pusher 定义向在线用户投递 Desk 状态下行的最小接口。
type Pusher interface {
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// C2CSender 定义 Desk 以虚拟客服号代发单聊的最小接口。
type C2CSender interface {
	SendSystem(ctx context.Context, sdkAppID, fromID string, req c2c.SendReq, opts c2c.SystemSendOptions) (*c2c.SendResp, int)
}

// AccountRegistrar 定义将虚拟客服号写入 im_accounts 的最小接口，避免用户向 im_peer_id 发信时被账号校验拒绝。
type AccountRegistrar interface {
	UpsertAccounts(ctx context.Context, sdkAppID string, userIDs []string, now time.Time) (int, error)
}

// Service 编排客服会话状态机、技能组排队、坐席分配与 Bot FAQ。
type Service struct {
	cfg      *config.Config
	store    DataStore
	c2c      C2CSender
	pusher   Pusher
	accounts AccountRegistrar
	broker   BotPublisher
	log      *slog.Logger
	metrics  *metrics.Counters
}

// New 创建 Desk 服务。
func New(cfg *config.Config, store DataStore, sender C2CSender, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{
		cfg:     cfg,
		store:   store,
		c2c:     sender,
		pusher:  pusher,
		log:     log,
		metrics: m,
	}
}

// SetAccountRegistrar 注入虚拟客服号账号登记器（由装配阶段调用；可为空）。
func (s *Service) SetAccountRegistrar(reg AccountRegistrar) {
	s.accounts = reg
}

// StartSession 处理 desk.session.start：创建会话；默认按 skip_bot_on_start 进入排队，with_bot 可强制进 Bot。
func (s *Service) StartSession(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, errcode.DeskDisabled
	}
	var req struct {
		Channel      string         `json:"channel"`
		SkillGroupID string         `json:"skill_group_id"`
		BotID        string         `json:"bot_id"`
		WithBot      *bool          `json:"with_bot"`
		Extra        map[string]any `json:"extra"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.DeskSessionStartFail.Add(1)
			return nil, errcode.DeskInvalidParam
		}
	}
	channel := strings.TrimSpace(req.Channel)
	if channel == "" {
		channel = "app"
	}
	if strings.Contains(channel, ":") || len(channel) > 32 {
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	skillGroupID := strings.TrimSpace(req.SkillGroupID)
	if skillGroupID == "" {
		skillGroupID = s.cfg.Desk.DefaultSkillGroup
	}
	if strings.Contains(skillGroupID, ":") {
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	botID := strings.TrimSpace(req.BotID)
	if botID == "" {
		botID = s.cfg.Desk.DefaultBotID
	}
	if strings.Contains(botID, ":") {
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}

	open, err := s.store.FindOpenSessionByUser(ctx, sdkAppID, userID)
	if err != nil {
		s.log.Error("desk.start find open", "sdk_app_id", sdkAppID, "user_id", userID, "err", err)
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, errcode.Internal
	}
	if open != nil {
		pos, _ := s.store.QueuePosition(ctx, sdkAppID, open.SkillGroupID, open.SessionID)
		s.metrics.DeskSessionStartOK.Add(1)
		return open.toView(pos), errcode.OK
	}

	sg, code := s.resolveSkillGroup(ctx, sdkAppID, skillGroupID)
	if code != errcode.OK {
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, code
	}

	now := time.Now().UTC()
	sess := &Session{
		SDKAppID:     sdkAppID,
		SessionID:    "ds_" + newID(),
		UserID:       userID,
		Channel:      channel,
		SkillGroupID: sg.SkillGroupID,
		State:        StateCreated,
		BotID:        botID,
		ImPeerID:     sg.ImPeerID,
		Extra:        req.Extra,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.InsertSession(ctx, sess); err != nil {
		s.log.Error("desk.start insert", "sdk_app_id", sdkAppID, "err", err)
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, errcode.Internal
	}

	useBot := !s.cfg.Desk.SkipBotOnStart
	if req.WithBot != nil {
		useBot = *req.WithBot
	}
	if !useBot {
		view, code := s.enterQueue(ctx, sess, now)
		if code != errcode.OK {
			s.metrics.DeskSessionStartFail.Add(1)
			return nil, code
		}
		s.metrics.DeskSessionStartOK.Add(1)
		return view, errcode.OK
	}

	view, code := s.enterBotServing(ctx, sess, botID, now)
	if code != errcode.OK {
		s.metrics.DeskSessionStartFail.Add(1)
		return nil, code
	}
	s.metrics.DeskSessionStartOK.Add(1)
	return view, errcode.OK
}

// TransferHuman 处理 desk.transfer.human：进入技能组排队。
func (s *Service) TransferHuman(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskDisabled
	}
	var req struct {
		SessionID    string `json:"session_id"`
		SkillGroupID string `json:"skill_group_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	sess, code := s.loadUserSession(ctx, sdkAppID, userID, req.SessionID)
	if code != errcode.OK {
		s.metrics.DeskReqFail.Add(1)
		return nil, code
	}
	switch sess.State {
	case StateQueuing, StateAgentServing:
		pos, _ := s.store.QueuePosition(ctx, sdkAppID, sess.SkillGroupID, sess.SessionID)
		return sess.toView(pos), errcode.OK
	case StateClosed:
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskStateConflict
	}
	if sgID := strings.TrimSpace(req.SkillGroupID); sgID != "" {
		sg, code := s.resolveSkillGroup(ctx, sdkAppID, sgID)
		if code != errcode.OK {
			s.metrics.DeskReqFail.Add(1)
			return nil, code
		}
		sess.SkillGroupID = sg.SkillGroupID
		sess.ImPeerID = sg.ImPeerID
	}
	view, code := s.enterQueue(ctx, sess, time.Now().UTC())
	if code != errcode.OK {
		s.metrics.DeskReqFail.Add(1)
		return nil, code
	}
	return view, errcode.OK
}

// CloseSession 处理 desk.session.close。
func (s *Service) CloseSession(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskDisabled
	}
	var req struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	sess, code := s.loadUserSession(ctx, sdkAppID, userID, req.SessionID)
	if code != errcode.OK {
		s.metrics.DeskReqFail.Add(1)
		return nil, code
	}
	if sess.State == StateClosed {
		return sess.toView(0), errcode.OK
	}
	if err := s.closeSession(ctx, sess, time.Now().UTC()); err != nil {
		s.log.Error("desk.close", "sdk_app_id", sdkAppID, "session_id", sess.SessionID, "err", err)
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.Internal
	}
	s.pushSessionEvent(sess, EventClosed, 0, "")
	s.metrics.DeskCloseOK.Add(1)
	return sess.toView(0), errcode.OK
}

// RateSession 处理 desk.rate。
func (s *Service) RateSession(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskDisabled
	}
	var req struct {
		SessionID string `json:"session_id"`
		Score     int    `json:"score"`
		Comment   string `json:"comment"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	if req.Score < 1 || req.Score > 5 {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	sess, code := s.loadUserSession(ctx, sdkAppID, userID, req.SessionID)
	if code != errcode.OK {
		s.metrics.DeskReqFail.Add(1)
		return nil, code
	}
	if sess.State != StateClosed {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.DeskStateConflict
	}
	score := req.Score
	sess.RateScore = &score
	sess.RateComment = strings.TrimSpace(req.Comment)
	if len(sess.RateComment) > 512 {
		sess.RateComment = sess.RateComment[:512]
	}
	sess.UpdatedAt = time.Now().UTC()
	if err := s.persistSession(ctx, sess); err != nil {
		s.metrics.DeskReqFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.DeskRateOK.Add(1)
	return sess.toView(0), errcode.OK
}

// UpsertSkillGroup 管理端创建/更新技能组。
func (s *Service) UpsertSkillGroup(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	var req struct {
		SkillGroupID    string         `json:"skill_group_id"`
		Name            string         `json:"name"`
		ImPeerID        string         `json:"im_peer_id"`
		QueueTimeoutSec int            `json:"queue_timeout_sec"`
		Extra           map[string]any `json:"extra"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.DeskInvalidParam
	}
	id := strings.TrimSpace(req.SkillGroupID)
	name := strings.TrimSpace(req.Name)
	peer := strings.TrimSpace(req.ImPeerID)
	if id == "" || name == "" || peer == "" || strings.Contains(id, ":") || strings.Contains(peer, ":") {
		return nil, errcode.DeskInvalidParam
	}
	timeout := req.QueueTimeoutSec
	if timeout <= 0 {
		timeout = s.cfg.Desk.QueueTimeoutSec
	}
	now := time.Now().UTC()
	g := &SkillGroup{
		SDKAppID:        sdkAppID,
		SkillGroupID:    id,
		Name:            name,
		ImPeerID:        peer,
		QueueTimeoutSec: timeout,
		Extra:           req.Extra,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.store.UpsertSkillGroup(ctx, g); err != nil {
		s.log.Error("desk.upsert skill group", "err", err)
		return nil, errcode.Internal
	}
	if err := s.ensurePeerAccount(ctx, sdkAppID, peer); err != nil {
		s.log.Error("desk.ensure peer account", "sdk_app_id", sdkAppID, "im_peer_id", peer, "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{
		"skill_group_id":    g.SkillGroupID,
		"name":              g.Name,
		"im_peer_id":        g.ImPeerID,
		"queue_timeout_sec": g.QueueTimeoutSec,
	}, errcode.OK
}

// UpsertAgent 管理端创建/更新坐席。
func (s *Service) UpsertAgent(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	var req struct {
		AgentID       string   `json:"agent_id"`
		UserID        string   `json:"user_id"`
		DisplayName   string   `json:"display_name"`
		SkillGroupIDs []string `json:"skill_group_ids"`
		MaxConcurrent int      `json:"max_concurrent"`
		Status        string   `json:"status"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.DeskInvalidParam
	}
	agentID := strings.TrimSpace(req.AgentID)
	userID := strings.TrimSpace(req.UserID)
	if agentID == "" || userID == "" || strings.Contains(agentID, ":") || strings.Contains(userID, ":") {
		return nil, errcode.DeskInvalidParam
	}
	sgs := make([]string, 0, len(req.SkillGroupIDs))
	for _, id := range req.SkillGroupIDs {
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, ":") {
			continue
		}
		sgs = append(sgs, id)
	}
	if len(sgs) == 0 {
		sgs = []string{s.cfg.Desk.DefaultSkillGroup}
	}
	maxC := req.MaxConcurrent
	if maxC <= 0 {
		maxC = 5
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = AgentOffline
	}
	if status != AgentReady && status != AgentBusy && status != AgentOffline {
		return nil, errcode.DeskInvalidParam
	}
	now := time.Now().UTC()
	a := &Agent{
		SDKAppID:      sdkAppID,
		AgentID:       agentID,
		UserID:        userID,
		DisplayName:   strings.TrimSpace(req.DisplayName),
		SkillGroupIDs: sgs,
		MaxConcurrent: maxC,
		Status:        status,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.store.UpsertAgent(ctx, a); err != nil {
		s.log.Error("desk.upsert agent", "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{
		"agent_id":        a.AgentID,
		"user_id":         a.UserID,
		"display_name":    a.DisplayName,
		"skill_group_ids": a.SkillGroupIDs,
		"max_concurrent":  a.MaxConcurrent,
		"status":          a.Status,
	}, errcode.OK
}

// SetAgentPresence 坐席置忙/置闲/离线；置 ready 时尝试自动接单。
func (s *Service) SetAgentPresence(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	var req struct {
		AgentID string `json:"agent_id"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.DeskInvalidParam
	}
	agentID := strings.TrimSpace(req.AgentID)
	status := strings.TrimSpace(req.Status)
	if agentID == "" || (status != AgentReady && status != AgentBusy && status != AgentOffline) {
		return nil, errcode.DeskInvalidParam
	}
	agent, err := s.store.GetAgent(ctx, sdkAppID, agentID)
	if err != nil {
		return nil, errcode.Internal
	}
	if agent == nil {
		return nil, errcode.DeskNotFound
	}
	now := time.Now().UTC()
	if err := s.store.UpdateAgentStatus(ctx, sdkAppID, agentID, status, now); err != nil {
		return nil, errcode.Internal
	}
	agent.Status = status
	assigned := 0
	if status == AgentReady {
		for _, sgID := range agent.SkillGroupIDs {
			if s.tryAssignFromQueue(ctx, sdkAppID, sgID, agent) {
				assigned++
				break
			}
		}
	}
	return map[string]any{
		"agent_id": agentID,
		"status":   status,
		"assigned": assigned,
	}, errcode.OK
}

// AgentQueue 拉取排队列表与坐席进行中会话。
func (s *Service) AgentQueue(ctx context.Context, sdkAppID, agentID string) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, errcode.DeskInvalidParam
	}
	agent, err := s.store.GetAgent(ctx, sdkAppID, agentID)
	if err != nil {
		return nil, errcode.Internal
	}
	if agent == nil {
		return nil, errcode.DeskNotFound
	}
	serving, err := s.store.ListSessionsByAgentState(ctx, sdkAppID, agentID, StateAgentServing, 50)
	if err != nil {
		return nil, errcode.Internal
	}
	servingViews := make([]SessionView, 0, len(serving))
	for _, sess := range serving {
		servingViews = append(servingViews, sess.toView(0))
	}
	queuedViews := make([]SessionView, 0)
	for _, sgID := range agent.SkillGroupIDs {
		ids, err := s.store.PeekQueue(ctx, sdkAppID, sgID, 50)
		if err != nil {
			return nil, errcode.Internal
		}
		for i, sid := range ids {
			sess, err := s.store.GetSession(ctx, sdkAppID, sid)
			if err != nil || sess == nil {
				continue
			}
			queuedViews = append(queuedViews, sess.toView(i+1))
		}
	}
	return map[string]any{
		"agent_id": agentID,
		"status":   agent.Status,
		"queued":   queuedViews,
		"serving":  servingViews,
	}, errcode.OK
}

// AssignSession 手动分配/转接会话给坐席。
func (s *Service) AssignSession(ctx context.Context, sdkAppID, sessionID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.DeskDisabled
	}
	var req struct {
		AgentID string `json:"agent_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.AgentID) == "" {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	sess, err := s.store.GetSession(ctx, sdkAppID, sessionID)
	if err != nil {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.Internal
	}
	if sess == nil {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.DeskNotFound
	}
	if sess.State != StateQueuing && sess.State != StateAgentServing {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.DeskStateConflict
	}
	agent, err := s.store.GetAgent(ctx, sdkAppID, strings.TrimSpace(req.AgentID))
	if err != nil {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.Internal
	}
	if agent == nil {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.DeskNotFound
	}
	if !agentInSkillGroup(agent, sess.SkillGroupID) {
		s.metrics.DeskAssignFail.Add(1)
		return nil, errcode.DeskPermissionDenied
	}
	if err := s.assignToAgent(ctx, sess, agent, time.Now().UTC()); err != nil {
		s.log.Error("desk.assign", "err", err)
		s.metrics.DeskAssignFail.Add(1)
		if err == errAgentBusy {
			return nil, errcode.DeskAgentBusy
		}
		return nil, errcode.Internal
	}
	s.metrics.DeskAssignOK.Add(1)
	return sess.toView(0), errcode.OK
}

// ReplySession 坐席回复：以会话 im_peer_id 代发 C2C。
func (s *Service) ReplySession(ctx context.Context, sdkAppID, sessionID string, body json.RawMessage) (any, int) {
	if !s.cfg.Desk.Enabled {
		s.metrics.DeskReplyFail.Add(1)
		return nil, errcode.DeskDisabled
	}
	var req struct {
		AgentID     string         `json:"agent_id"`
		Type        int            `json:"type"`
		Content     map[string]any `json:"content"`
		ClientMsgID string         `json:"client_msg_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.DeskReplyFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" || req.Content == nil {
		s.metrics.DeskReplyFail.Add(1)
		return nil, errcode.DeskInvalidParam
	}
	sess, err := s.store.GetSession(ctx, sdkAppID, sessionID)
	if err != nil {
		s.metrics.DeskReplyFail.Add(1)
		return nil, errcode.Internal
	}
	if sess == nil {
		s.metrics.DeskReplyFail.Add(1)
		return nil, errcode.DeskNotFound
	}
	if sess.State != StateAgentServing || sess.AgentID != agentID {
		s.metrics.DeskReplyFail.Add(1)
		return nil, errcode.DeskPermissionDenied
	}
	content := cloneMap(req.Content)
	content["session_id"] = sess.SessionID
	content["agent_id"] = agentID
	msgType := req.Type
	if msgType == 0 {
		msgType = c2c.MsgText
	}
	clientMsgID := strings.TrimSpace(req.ClientMsgID)
	if clientMsgID == "" {
		clientMsgID = "desk_" + uuid.NewString()
	}
	resp, code := s.c2c.SendSystem(ctx, sdkAppID, sess.ImPeerID, c2c.SendReq{
		To:          sess.UserID,
		Type:        msgType,
		Content:     content,
		ClientMsgID: clientMsgID,
	}, c2c.SystemSendOptions{SkipBlacklist: true})
	if code != errcode.OK {
		s.metrics.DeskReplyFail.Add(1)
		return nil, code
	}
	s.metrics.DeskReplyOK.Add(1)
	return map[string]any{
		"session_id": sess.SessionID,
		"msg_id":     resp.MsgID,
		"msg_seq":    resp.MsgSeq,
		"created_at": resp.CreatedAt,
		"im_peer_id": sess.ImPeerID,
	}, errcode.OK
}

// ListSessions 管理端查询会话列表。
func (s *Service) ListSessions(ctx context.Context, sdkAppID, userID, agentID, state string, limit int) (any, int) {
	if !s.cfg.Desk.Enabled {
		return nil, errcode.DeskDisabled
	}
	list, err := s.store.ListSessions(ctx, sdkAppID, userID, agentID, state, limit)
	if err != nil {
		return nil, errcode.Internal
	}
	views := make([]SessionView, 0, len(list))
	for _, sess := range list {
		pos := 0
		if sess.State == StateQueuing {
			pos, _ = s.store.QueuePosition(ctx, sdkAppID, sess.SkillGroupID, sess.SessionID)
		}
		views = append(views, sess.toView(pos))
	}
	return map[string]any{"sessions": views}, errcode.OK
}

// CreateSessionAdmin 管理端代建会话（走与用户进线相同排队逻辑）。
func (s *Service) CreateSessionAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	var req struct {
		UserID       string         `json:"user_id"`
		Channel      string         `json:"channel"`
		SkillGroupID string         `json:"skill_group_id"`
		Extra        map[string]any `json:"extra"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.UserID) == "" {
		return nil, errcode.DeskInvalidParam
	}
	raw, _ := json.Marshal(map[string]any{
		"channel":        req.Channel,
		"skill_group_id": req.SkillGroupID,
		"extra":          req.Extra,
	})
	return s.StartSession(ctx, sdkAppID, strings.TrimSpace(req.UserID), raw)
}

func (s *Service) enterQueue(ctx context.Context, sess *Session, now time.Time) (SessionView, int) {
	qLen, err := s.store.QueueLen(ctx, sess.SDKAppID, sess.SkillGroupID)
	if err != nil {
		s.log.Error("desk.queue len", "err", err)
		return SessionView{}, errcode.Internal
	}
	if int(qLen) >= s.cfg.Desk.MaxQueueSize {
		return SessionView{}, errcode.DeskQueueFull
	}
	joined := now
	sess.State = StateQueuing
	sess.QueueJoinedAt = &joined
	sess.AgentID = ""
	sess.AssignedAt = nil
	sess.UpdatedAt = now
	if err := s.store.Enqueue(ctx, sess.SDKAppID, sess.SkillGroupID, sess.SessionID, joined); err != nil {
		s.log.Error("desk.enqueue", "err", err)
		return SessionView{}, errcode.Internal
	}
	if err := s.persistSession(ctx, sess); err != nil {
		return SessionView{}, errcode.Internal
	}

	if agent := s.pickReadyAgent(ctx, sess.SDKAppID, sess.SkillGroupID); agent != nil {
		if err := s.assignToAgent(ctx, sess, agent, now); err == nil {
			return sess.toView(0), errcode.OK
		}
	}
	pos, _ := s.store.QueuePosition(ctx, sess.SDKAppID, sess.SkillGroupID, sess.SessionID)
	s.pushSessionEvent(sess, EventQueued, pos, "")
	return sess.toView(pos), errcode.OK
}

func (s *Service) assignToAgent(ctx context.Context, sess *Session, agent *Agent, now time.Time) error {
	concurrent, err := s.store.GetAgentConcurrent(ctx, sess.SDKAppID, agent.AgentID)
	if err != nil {
		return err
	}
	if agent.Status != AgentReady || int(concurrent) >= agent.MaxConcurrent {
		return errAgentBusy
	}
	prevAgent := sess.AgentID
	_ = s.store.Dequeue(ctx, sess.SDKAppID, sess.SkillGroupID, sess.SessionID)
	if prevAgent != "" && prevAgent != agent.AgentID {
		_, _ = s.store.IncrAgentConcurrent(ctx, sess.SDKAppID, prevAgent, -1, s.cfg.Desk.SessionTTL)
	}
	if prevAgent != agent.AgentID {
		if _, err := s.store.IncrAgentConcurrent(ctx, sess.SDKAppID, agent.AgentID, 1, s.cfg.Desk.SessionTTL); err != nil {
			return err
		}
	}
	sess.State = StateAgentServing
	sess.AgentID = agent.AgentID
	assigned := now
	sess.AssignedAt = &assigned
	sess.UpdatedAt = now
	if err := s.persistSession(ctx, sess); err != nil {
		return err
	}
	s.pushSessionEvent(sess, EventAssigned, 0, agent.DisplayName)
	_ = s.sendDeskTip(ctx, sess, fmt.Sprintf("已为您接入客服%s", displayOrID(agent)))
	if agent.UserID != "" && s.pusher != nil {
		s.pusher.PushToUser(sess.SDKAppID, agent.UserID, PushCmdSession, "desk_"+uuid.NewString(), map[string]any{
			"event":          EventAssigned,
			"session_id":     sess.SessionID,
			"user_id":        sess.UserID,
			"agent_id":       agent.AgentID,
			"im_peer_id":     sess.ImPeerID,
			"skill_group_id": sess.SkillGroupID,
			"state":          sess.State,
		})
	}
	return nil
}

func (s *Service) tryAssignFromQueue(ctx context.Context, sdkAppID, skillGroupID string, agent *Agent) bool {
	for {
		sid, err := s.store.PopQueueHead(ctx, sdkAppID, skillGroupID)
		if err != nil || sid == "" {
			return false
		}
		sess, err := s.store.GetSession(ctx, sdkAppID, sid)
		if err != nil || sess == nil || sess.State != StateQueuing {
			continue
		}
		if err := s.assignToAgent(ctx, sess, agent, time.Now().UTC()); err != nil {
			_ = s.store.Enqueue(ctx, sdkAppID, skillGroupID, sid, time.Now().UTC())
			return false
		}
		s.metrics.DeskAssignOK.Add(1)
		return true
	}
}

func (s *Service) pickReadyAgent(ctx context.Context, sdkAppID, skillGroupID string) *Agent {
	agents, err := s.store.ListAgentsBySkillGroup(ctx, sdkAppID, skillGroupID)
	if err != nil || len(agents) == 0 {
		return nil
	}
	var best *Agent
	var bestLoad int64 = 1<<62 - 1
	for _, a := range agents {
		if a.Status != AgentReady {
			continue
		}
		n, err := s.store.GetAgentConcurrent(ctx, sdkAppID, a.AgentID)
		if err != nil {
			continue
		}
		if int(n) >= a.MaxConcurrent {
			continue
		}
		if n < bestLoad {
			best = a
			bestLoad = n
		}
	}
	return best
}

func (s *Service) closeSession(ctx context.Context, sess *Session, now time.Time) error {
	_ = s.store.Dequeue(ctx, sess.SDKAppID, sess.SkillGroupID, sess.SessionID)
	if sess.State == StateAgentServing && sess.AgentID != "" {
		_, _ = s.store.IncrAgentConcurrent(ctx, sess.SDKAppID, sess.AgentID, -1, s.cfg.Desk.SessionTTL)
	}
	sess.State = StateClosed
	closed := now
	sess.ClosedAt = &closed
	sess.UpdatedAt = now
	if err := s.persistSession(ctx, sess); err != nil {
		return err
	}
	_ = s.store.DeleteSessionCache(ctx, sess.SDKAppID, sess.SessionID)
	_ = s.sendDeskTip(ctx, sess, "本次客服会话已结束，欢迎评价")
	return nil
}

func (s *Service) sendDeskTip(ctx context.Context, sess *Session, text string) error {
	if s.c2c == nil || sess.ImPeerID == "" || sess.UserID == "" {
		return nil
	}
	_, code := s.c2c.SendSystem(ctx, sess.SDKAppID, sess.ImPeerID, c2c.SendReq{
		To:   sess.UserID,
		Type: c2c.MsgDeskTips,
		Content: map[string]any{
			"text":       text,
			"session_id": sess.SessionID,
			"agent_id":   sess.AgentID,
		},
		ClientMsgID: "desk_tip_" + uuid.NewString(),
	}, c2c.SystemSendOptions{SkipBlacklist: true, SkipBeforeCallback: true, SkipModeration: true})
	if code != errcode.OK {
		return fmt.Errorf("send desk tip code=%d", code)
	}
	return nil
}

func (s *Service) pushSessionEvent(sess *Session, event string, queuePos int, displayName string) {
	if s.pusher == nil {
		return
	}
	body := map[string]any{
		"event":          event,
		"session_id":     sess.SessionID,
		"state":          sess.State,
		"im_peer_id":     sess.ImPeerID,
		"skill_group_id": sess.SkillGroupID,
		"agent_id":       sess.AgentID,
	}
	if queuePos > 0 {
		body["queue_pos"] = queuePos
	}
	if displayName != "" {
		body["display_name"] = displayName
	}
	s.pusher.PushToUser(sess.SDKAppID, sess.UserID, PushCmdSession, "desk_"+uuid.NewString(), body)
}

func (s *Service) resolveSkillGroup(ctx context.Context, sdkAppID, skillGroupID string) (*SkillGroup, int) {
	sg, err := s.store.GetSkillGroup(ctx, sdkAppID, skillGroupID)
	if err != nil {
		s.log.Error("desk.get skill group", "err", err)
		return nil, errcode.Internal
	}
	if sg != nil {
		if err := s.ensurePeerAccount(ctx, sdkAppID, sg.ImPeerID); err != nil {
			s.log.Error("desk.ensure peer account", "sdk_app_id", sdkAppID, "im_peer_id", sg.ImPeerID, "err", err)
			return nil, errcode.Internal
		}
		return sg, errcode.OK
	}
	if skillGroupID != s.cfg.Desk.DefaultSkillGroup {
		return nil, errcode.DeskNotFound
	}
	// 默认技能组懒创建，便于本地/e2e 开箱。
	now := time.Now().UTC()
	sg = &SkillGroup{
		SDKAppID:        sdkAppID,
		SkillGroupID:    s.cfg.Desk.DefaultSkillGroup,
		Name:            "默认客服",
		ImPeerID:        s.cfg.Desk.DefaultImPeerID,
		QueueTimeoutSec: s.cfg.Desk.QueueTimeoutSec,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.store.UpsertSkillGroup(ctx, sg); err != nil {
		s.log.Error("desk.lazy create skill group", "err", err)
		return nil, errcode.Internal
	}
	if err := s.ensurePeerAccount(ctx, sdkAppID, sg.ImPeerID); err != nil {
		s.log.Error("desk.ensure default peer account", "sdk_app_id", sdkAppID, "im_peer_id", sg.ImPeerID, "err", err)
		return nil, errcode.Internal
	}
	return sg, errcode.OK
}

// ensurePeerAccount 将虚拟客服号幂等写入 im_accounts，供用户侧 c2c.send 通过接收方账号校验。
func (s *Service) ensurePeerAccount(ctx context.Context, sdkAppID, peerID string) error {
	if s.accounts == nil || strings.TrimSpace(peerID) == "" {
		return nil
	}
	_, err := s.accounts.UpsertAccounts(ctx, sdkAppID, []string{peerID}, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("ensure desk peer account: %w", err)
	}
	return nil
}

func (s *Service) loadUserSession(ctx context.Context, sdkAppID, userID, sessionID string) (*Session, int) {
	sess, err := s.store.GetSession(ctx, sdkAppID, sessionID)
	if err != nil {
		return nil, errcode.Internal
	}
	if sess == nil {
		return nil, errcode.DeskNotFound
	}
	if sess.UserID != userID {
		return nil, errcode.DeskPermissionDenied
	}
	return sess, errcode.OK
}

func (s *Service) persistSession(ctx context.Context, sess *Session) error {
	if err := s.store.UpdateSession(ctx, sess); err != nil {
		s.log.Error("desk.update session", "session_id", sess.SessionID, "err", err)
		return err
	}
	_ = s.store.SaveSessionCache(ctx, sess, s.cfg.Desk.SessionTTL)
	return nil
}

var errAgentBusy = fmt.Errorf("agent busy")

func agentInSkillGroup(a *Agent, skillGroupID string) bool {
	for _, id := range a.SkillGroupIDs {
		if id == skillGroupID {
			return true
		}
	}
	return false
}

func displayOrID(a *Agent) string {
	if a.DisplayName != "" {
		return a.DisplayName
	}
	return a.AgentID
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+2)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:]) + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
}
