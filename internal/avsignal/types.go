package avsignal

import "time"

const (
	// MediaTypeAudio 表示纯音频通话。
	MediaTypeAudio = "audio"
	// MediaTypeVideo 表示音视频通话。
	MediaTypeVideo = "video"

	// CallStateCalling 表示振铃中。
	CallStateCalling = "calling"
	// CallStateActive 表示至少一名被叫已接听。
	CallStateActive = "active"
	// CallStateEnded 表示接通后正常结束。
	CallStateEnded = "ended"
	// CallStateCanceled 表示主叫取消。
	CallStateCanceled = "canceled"
	// CallStateFailed 表示无人接听（拒绝/忙线/超时）。
	CallStateFailed = "failed"

	// RoleCaller 表示主叫角色。
	RoleCaller = "caller"
	// RoleCallee 表示被叫角色。
	RoleCallee = "callee"

	// PartStateRinging 表示被叫振铃中。
	PartStateRinging = "ringing"
	// PartStateAccepted 表示已接听。
	PartStateAccepted = "accepted"
	// PartStateJoined 表示已加入媒体房（客户端上报预留）。
	PartStateJoined = "joined"
	// PartStateLeft 表示已离开。
	PartStateLeft = "left"
	// PartStateRejected 表示已拒绝。
	PartStateRejected = "rejected"
	// PartStateBusy 表示忙线。
	PartStateBusy = "busy"
	// PartStateTimeout 表示振铃超时。
	PartStateTimeout = "timeout"
	// PartStateCanceled 表示被主叫取消。
	PartStateCanceled = "canceled"

	// EndReasonHangup 表示挂断结束。
	EndReasonHangup = "hangup"
	// EndReasonCancel 表示主叫取消。
	EndReasonCancel = "cancel"
	// EndReasonReject 表示被叫拒绝导致失败。
	EndReasonReject = "reject"
	// EndReasonBusy 表示忙线导致失败。
	EndReasonBusy = "busy"
	// EndReasonTimeout 表示超时导致失败。
	EndReasonTimeout = "timeout"
	// EndReasonFailed 表示其他失败。
	EndReasonFailed = "failed"
)

// Participant 表示通话参与者及其状态。
type Participant struct {
	UserID    string `json:"user_id"`
	Role      string `json:"role"` // caller|callee
	State     string `json:"state"`
	UpdatedAt string `json:"updated_at"` // UTC RFC3339Nano
}

// Call 表示一场通话的热路径快照（Redis / 内存）。
type Call struct {
	SDKAppID     string         `json:"sdk_app_id"`
	CallID       string         `json:"call_id"`
	MediaType    string         `json:"media_type"`
	CallerID     string         `json:"caller_id"`
	Callees      []string       `json:"callees"`
	Participants []Participant  `json:"participants"`
	State        string         `json:"state"`
	MediaRoomID  string         `json:"media_room_id"`
	TimeoutSec   int            `json:"timeout_sec"`
	TimeoutAt    string         `json:"timeout_at"`
	EndReason    string         `json:"end_reason"`
	Extra        map[string]any `json:"extra,omitempty"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
	EndedAt      string         `json:"ended_at,omitempty"`
}

// CallRecord 表示落库的通话详单行。
type CallRecord struct {
	SDKAppID     string
	CallID       string
	MediaType    string
	CallerID     string
	Callees      []string
	Participants []Participant
	State        string
	MediaRoomID  string
	TimeoutSec   int
	TimeoutAt    *time.Time
	EndReason    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	EndedAt      *time.Time
}

func (c *Call) participant(userID string) *Participant {
	for i := range c.Participants {
		if c.Participants[i].UserID == userID {
			return &c.Participants[i]
		}
	}
	return nil
}

func (c *Call) allCalleesTerminal() bool {
	for _, p := range c.Participants {
		if p.Role != RoleCallee {
			continue
		}
		switch p.State {
		case PartStateRejected, PartStateBusy, PartStateTimeout, PartStateCanceled, PartStateLeft:
			continue
		default:
			return false
		}
	}
	return true
}

func (c *Call) anyCalleeAccepted() bool {
	for _, p := range c.Participants {
		if p.Role == RoleCallee && (p.State == PartStateAccepted || p.State == PartStateJoined) {
			return true
		}
	}
	return false
}

func isTerminalCallState(state string) bool {
	switch state {
	case CallStateEnded, CallStateCanceled, CallStateFailed:
		return true
	default:
		return false
	}
}
