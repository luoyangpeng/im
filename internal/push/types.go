package push

import (
	"encoding/json"
	"time"
)

const (
	// AudienceAll 表示全员推送。
	AudienceAll = "all"
	// AudienceTags 表示按标签条件推送。
	AudienceTags = "tags"

	// CampaignPending 表示任务已创建待消费。
	CampaignPending = "pending"
	// CampaignRunning 表示正在分批扇出。
	CampaignRunning = "running"
	// CampaignDone 表示全部完成。
	CampaignDone = "done"
	// CampaignFailed 表示任务失败。
	CampaignFailed = "failed"
	// CampaignCancelled 表示任务已取消。
	CampaignCancelled = "cancelled"

	// TagOpReplace 替换用户全部标签。
	TagOpReplace = "replace"
	// TagOpAdd 追加标签。
	TagOpAdd = "add"
	// TagOpRemove 删除标签。
	TagOpRemove = "remove"
)

// TagCondition 描述标签受众筛选条件。
type TagCondition struct {
	TagsAnd []string `json:"tags_and,omitempty"`
	TagsOr  []string `json:"tags_or,omitempty"`
	TagsNot []string `json:"tags_not,omitempty"`
}

// Empty 报告条件是否未设置任何标签（视为全员）。
func (c TagCondition) Empty() bool {
	return len(c.TagsAnd) == 0 && len(c.TagsOr) == 0 && len(c.TagsNot) == 0
}

// Campaign 表示一条运营推送任务。
type Campaign struct {
	ID           int64 // 自增主键（仅列表分页游标使用）
	SDKAppID     string
	CampaignID   string
	Title        string
	FromID       string
	BodyJSON     json.RawMessage
	AudienceType string
	Condition    TagCondition
	OnlineOnly   bool
	Status       string
	TotalTargets int
	SentCount    int
	FailCount    int
	CursorUserID string
	CreatedBy    string
	ErrorMessage string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	FinishedAt   *time.Time
}

// CampaignContent 为创建任务时的下行内容。
type CampaignContent struct {
	Title string         `json:"title"`
	Desc  string         `json:"desc"`
	Data  map[string]any `json:"data,omitempty"`
}
