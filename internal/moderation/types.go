package moderation

import "time"

const (
	chatTypeC2C   = "c2c"
	chatTypeGroup = "group"

	actionPass    = "pass"
	actionBlock   = "block"
	actionReplace = "replace"
	actionRevoke  = "revoke"
	actionReview  = "review"

	matchExact = "exact"
	matchFuzzy = "fuzzy"

	failModeOpen   = "open"
	failModeClosed = "closed"

	sceneText   = "text"
	sceneImage  = "image"
	sceneAudio  = "audio"
	sceneVideo  = "video"
	sceneFile   = "file"
	sceneCustom = "custom"

	// Redis 词库版本键：mod:words_ver:{sdk_app_id}
	redisWordsVerKeyFmt = "mod:words_ver:%s"
)

// SyncConfig 描述同步审核开关。
type SyncConfig struct {
	TextKeyword bool `json:"text_keyword"`
	RegexRules  bool `json:"regex_rules"`
	MaxTextLen  int  `json:"max_text_len"`
}

// AsyncConfig 描述异步审核开关。
type AsyncConfig struct {
	Image     bool `json:"image"`
	Audio     bool `json:"audio"`
	Video     bool `json:"video"`
	TextModel bool `json:"text_model"`
}

// ActionsConfig 描述违规处置动作列表。
type ActionsConfig struct {
	OnBlock  []string `json:"on_block"`
	OnSevere []string `json:"on_severe"`
}

// Strategy 为租户审核策略。
type Strategy struct {
	SDKAppID  string
	Sync      SyncConfig
	Async     AsyncConfig
	Actions   ActionsConfig
	FailMode  string
	Enabled   bool
	UpdatedAt time.Time
}

// Word 为敏感词条目。
type Word struct {
	ID        int64
	SDKAppID  string
	Word      string
	MatchMode string
	Label     string
	Action    string
	Version   int
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Hit 为审核命中记录。
type Hit struct {
	ID        int64
	SDKAppID  string
	MsgID     string
	ChatType  string
	FromID    string
	TargetID  string
	Scene     string
	Labels    []string
	Action    string
	Operator  string
	Detail    string
	CreatedAt time.Time
}

// CheckInput 为发送路径同步/异步审核输入。
type CheckInput struct {
	SDKAppID string
	ChatType string // c2c | group
	FromID   string
	TargetID string // 对端或群 ID
	MsgType  int
	Content  map[string]any
	MsgID    string // 异步路径填写；同步拦截可为空
}

// Decision 为审核裁决结果。
type Decision struct {
	Action  string // pass | block | replace | review
	Labels  []string
	Detail  string
	Content map[string]any // replace 时的替换内容
}

// DefaultStrategy 返回未落库时的安全默认策略：文本同步词库 + 富媒体先发后审。
func DefaultStrategy(sdkAppID string) *Strategy {
	return &Strategy{
		SDKAppID: sdkAppID,
		Sync: SyncConfig{
			TextKeyword: true,
			RegexRules:  false,
			MaxTextLen:  0,
		},
		Async: AsyncConfig{
			Image:     true,
			Audio:     true,
			Video:     true,
			TextModel: false,
		},
		Actions: ActionsConfig{
			OnBlock:  []string{actionRevoke, "notify_sender"},
			OnSevere: []string{actionRevoke, "notify_sender", "callback"},
		},
		FailMode:  failModeOpen,
		Enabled:   true,
		UpdatedAt: time.Now().UTC(),
	}
}
