// Package desk 提供智能客服：会话状态机、技能组排队、坐席工作台（S14）与 Bot FAQ（S15）。
package desk

import "time"

const (
	// StateCreated 表示会话已创建，尚未进入 Bot 或排队。
	StateCreated = "created"
	// StateBotServing 表示机器人接待中。
	StateBotServing = "bot_serving"
	// StateQueuing 表示技能组排队中。
	StateQueuing = "queuing"
	// StateAgentServing 表示坐席接待中。
	StateAgentServing = "agent_serving"
	// StateClosed 表示会话已结束。
	StateClosed = "closed"

	// AgentReady 表示坐席空闲可接单。
	AgentReady = "ready"
	// AgentBusy 表示坐席置忙（不接新单）。
	AgentBusy = "busy"
	// AgentOffline 表示坐席离线。
	AgentOffline = "offline"

	// EventBotServing 表示已进入机器人接待。
	EventBotServing = "bot_serving"
	// EventQueued 表示已进入排队。
	EventQueued = "queued"
	// EventAssigned 表示已分配坐席。
	EventAssigned = "assigned"
	// EventClosed 表示会话已关闭。
	EventClosed = "closed"

	// PushCmdSession 为 Desk 会话状态下行命令。
	PushCmdSession = "push.desk.session"

	// KnowledgeIndexed 表示知识文档已可用于关键词匹配。
	KnowledgeIndexed = "indexed"
	// KnowledgeFailed 表示知识文档索引失败。
	KnowledgeFailed = "failed"
	// KnowledgePending 表示知识文档待索引。
	KnowledgePending = "pending"
)

// FAQItem 表示一条 FAQ 关键词规则。
type FAQItem struct {
	Keywords []string `json:"keywords"`
	Answer   string   `json:"answer"`
}

// TransferRules 表示转人工规则。
type TransferRules struct {
	Keywords         []string `json:"keywords"`
	FAQMissThreshold int      `json:"faq_miss_threshold"`
	FallbackReply    string   `json:"fallback_reply"`
}

// Bot 表示机器人配置。
type Bot struct {
	SDKAppID      string
	BotID         string
	Name          string
	Welcome       string
	FAQ           []FAQItem
	TransferRules TransferRules
	PromptVersion string
	LLMQuotaDaily int
	Enabled       bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// KnowledgeDoc 表示知识库文档（MVP 关键词匹配）。
type KnowledgeDoc struct {
	SDKAppID  string
	DocID     string
	BotID     string
	Title     string
	Keywords  []string
	Content   string
	Source    string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SkillGroup 表示技能组配置。
type SkillGroup struct {
	SDKAppID        string
	SkillGroupID    string
	Name            string
	ImPeerID        string
	QueueTimeoutSec int
	Extra           map[string]any
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Agent 表示坐席账号。
type Agent struct {
	SDKAppID      string
	AgentID       string
	UserID        string
	DisplayName   string
	SkillGroupIDs []string
	MaxConcurrent int
	Status        string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Session 表示客服会话。
type Session struct {
	SDKAppID      string
	SessionID     string
	UserID        string
	Channel       string
	SkillGroupID  string
	State         string
	BotID         string
	AgentID       string
	ImPeerID      string
	QueueJoinedAt *time.Time
	AssignedAt    *time.Time
	ClosedAt      *time.Time
	RateScore     *int
	RateComment   string
	Extra         map[string]any
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// SessionView 为对外返回的会话视图。
type SessionView struct {
	SessionID     string         `json:"session_id"`
	UserID        string         `json:"user_id"`
	Channel       string         `json:"channel"`
	SkillGroupID  string         `json:"skill_group_id"`
	State         string         `json:"state"`
	BotID         string         `json:"bot_id,omitempty"`
	AgentID       string         `json:"agent_id,omitempty"`
	ImPeerID      string         `json:"im_peer_id"`
	QueuePos      int            `json:"queue_pos,omitempty"`
	QueueJoinedAt string         `json:"queue_joined_at,omitempty"`
	AssignedAt    string         `json:"assigned_at,omitempty"`
	ClosedAt      string         `json:"closed_at,omitempty"`
	RateScore     *int           `json:"rate_score,omitempty"`
	RateComment   string         `json:"rate_comment,omitempty"`
	Extra         map[string]any `json:"extra,omitempty"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

func (s *Session) toView(queuePos int) SessionView {
	v := SessionView{
		SessionID:    s.SessionID,
		UserID:       s.UserID,
		Channel:      s.Channel,
		SkillGroupID: s.SkillGroupID,
		State:        s.State,
		BotID:        s.BotID,
		AgentID:      s.AgentID,
		ImPeerID:     s.ImPeerID,
		QueuePos:     queuePos,
		RateScore:    s.RateScore,
		RateComment:  s.RateComment,
		Extra:        s.Extra,
		CreatedAt:    s.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:    s.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
	if s.QueueJoinedAt != nil {
		v.QueueJoinedAt = s.QueueJoinedAt.UTC().Format(time.RFC3339Nano)
	}
	if s.AssignedAt != nil {
		v.AssignedAt = s.AssignedAt.UTC().Format(time.RFC3339Nano)
	}
	if s.ClosedAt != nil {
		v.ClosedAt = s.ClosedAt.UTC().Format(time.RFC3339Nano)
	}
	return v
}

func isOpenState(state string) bool {
	switch state {
	case StateCreated, StateBotServing, StateQueuing, StateAgentServing:
		return true
	default:
		return false
	}
}
