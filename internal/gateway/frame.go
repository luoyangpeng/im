// Package gateway 实现 WebSocket 长连接接入、应用层帧编解码、心跳巡检、
// 本机连接表（Hub）及基于 Redis 的在线路由维护。
package gateway

import (
	"encoding/json"
	"fmt"
)

// Frame 表示客户端与服务端之间交换的应用层 JSON 协议帧。
// 请求帧与下行推送帧不携带 Code（Code 为 nil），响应帧始终携带 Code（含 0）。
type Frame struct {
	Ver      int             `json:"ver"`
	Cmd      string          `json:"cmd"`
	ReqID    string          `json:"req_id,omitempty"`
	PushID   string          `json:"push_id,omitempty"`
	SDKAppID string          `json:"sdk_app_id,omitempty"`
	UserID   string          `json:"user_id,omitempty"`
	Code     *int            `json:"code,omitempty"`
	Msg      string          `json:"msg,omitempty"`
	Body     json.RawMessage `json:"body,omitempty"`
}

// DecodeFrame 将 JSON 字节流反序列化为 Frame，缺省版本号自动补齐为 1。
func DecodeFrame(data []byte) (*Frame, error) {
	var f Frame
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("decode frame: %w", err)
	}
	if f.Ver == 0 {
		f.Ver = 1
	}
	return &f, nil
}

// EncodeFrame 将 Frame 序列化为 JSON 字节流，缺省版本号自动补齐为 1。
func EncodeFrame(f *Frame) ([]byte, error) {
	if f.Ver == 0 {
		f.Ver = 1
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encode frame: %w", err)
	}
	return data, nil
}

// Response 根据请求帧构造对应的业务响应帧，确保即使 code == 0 也会序列化出 "code": 0。
// 若 sdkAppID 或 userID 非空则优先写入会话上下文中的真实标识，否则沿用请求帧头。
func Response(req *Frame, sdkAppID, userID string, code int, msg string, body any) (*Frame, error) {
	var raw json.RawMessage
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal response body: %w", err)
		}
		raw = b
	}
	if sdkAppID == "" && req != nil {
		sdkAppID = req.SDKAppID
	}
	if userID == "" && req != nil {
		userID = req.UserID
	}
	var cmd, reqID string
	if req != nil {
		cmd = req.Cmd
		reqID = req.ReqID
	}
	c := code
	return &Frame{
		Ver:      1,
		Cmd:      cmd,
		ReqID:    reqID,
		SDKAppID: sdkAppID,
		UserID:   userID,
		Code:     &c,
		Msg:      msg,
		Body:     raw,
	}, nil
}

// Push 构造服务端主动下行的推送帧（cmd 应以 "push." 或 "notify." 开头）。
func Push(cmd, sdkAppID, userID, pushID string, body any) (*Frame, error) {
	var raw json.RawMessage
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal push body: %w", err)
		}
		raw = b
	}
	return &Frame{
		Ver:      1,
		Cmd:      cmd,
		PushID:   pushID,
		SDKAppID: sdkAppID,
		UserID:   userID,
		Body:     raw,
	}, nil
}
