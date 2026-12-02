package group

import (
	"context"
	"time"

	"github.com/google/uuid"

	"im/internal/pkg/errcode"
)

// sendAVChatRoom 发送直播群消息：仅分配 seq 并向当前订阅成员实时广播，不落 MySQL、不联动会话。
func (s *Service) sendAVChatRoom(ctx context.Context, sdkAppID, fromID string, req *SendReq) (any, int) {
	seq, err := s.store.NextSeq(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Error("group.send av next seq failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.Internal
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	msg := &Message{
		SDKAppID:    sdkAppID,
		GroupID:     req.GroupID,
		MsgID:       "m_" + uuid.NewString(),
		ClientMsgID: req.ClientMsgID,
		FromID:      fromID,
		MsgSeq:      seq,
		MsgType:     req.Type,
		Content:     req.Content,
		Status:      statusNormal,
		CreatedAt:   now,
	}
	_ = s.store.SetIdem(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID, IdemResult{
		MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt,
	}, s.cfg.Group.IdemTTL)
	memberIDs, err := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Warn("group.send av list members failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		memberIDs = []string{fromID}
	}
	s.fanoutMsg(ctx, sdkAppID, fromID, memberIDs, msg)
	s.metrics.GroupSendOK.Add(1)
	return &SendResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt}, errcode.OK
}
