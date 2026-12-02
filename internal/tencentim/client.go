package tencentim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client 封装腾讯云 IM 服务端 REST API 调用（用于历史数据导出与双轨桥接转发）。
type Client struct {
	baseURL    string
	sdkAppID   string
	secretKey  string
	adminUser  string
	httpClient *http.Client
}

// NewClient 创建腾讯云 IM REST API 客户端。
func NewClient(baseURL, sdkAppID, secretKey, adminUser string) *Client {
	if baseURL == "" {
		baseURL = "https://console.tim.qq.com"
	}
	if adminUser == "" {
		adminUser = "administrator"
	}
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		sdkAppID:   sdkAppID,
		secretKey:  secretKey,
		adminUser:  adminUser,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

// SendC2CReq 表示调用腾讯云单聊代发接口（v4/openim/sendmsg）的精简入参。
type SendC2CReq struct {
	FromAccount     string
	ToAccount       string
	MsgBody         []MsgElem
	CloudCustomData string
	SyncOther       int // 1=同步至发送方 2=不同步至发送方（桥接防重复）
	MsgRandom       uint32
}

// SendC2CResp 表示腾讯云单聊代发响应摘要。
type SendC2CResp struct {
	ActionStatus string `json:"ActionStatus"`
	ErrorCode    int    `json:"ErrorCode"`
	ErrorInfo    string `json:"ErrorInfo"`
	MsgTime      int64  `json:"MsgTime"`
	MsgKey       string `json:"MsgKey"`
}

// SendC2C 调用腾讯云单聊发消息接口。
func (c *Client) SendC2C(ctx context.Context, req SendC2CReq) (*SendC2CResp, error) {
	if req.MsgRandom == 0 {
		req.MsgRandom = rand.Uint32()
	}
	if req.SyncOther == 0 {
		req.SyncOther = 2
	}
	payload := map[string]any{
		"SyncOtherMachine": req.SyncOther,
		"From_Account":     req.FromAccount,
		"To_Account":       req.ToAccount,
		"MsgRandom":        req.MsgRandom,
		"MsgBody":          req.MsgBody,
	}
	if req.CloudCustomData != "" {
		payload["CloudCustomData"] = req.CloudCustomData
	}
	var resp SendC2CResp
	if err := c.post(ctx, "/v4/openim/sendmsg", payload, &resp); err != nil {
		return nil, err
	}
	if resp.ErrorCode != 0 {
		return nil, fmt.Errorf("tencent sendmsg error %d: %s", resp.ErrorCode, resp.ErrorInfo)
	}
	return &resp, nil
}

// WithdrawC2C 调用腾讯云撤回单聊消息接口（v4/openim/admin_msgwithdraw）。
func (c *Client) WithdrawC2C(ctx context.Context, fromAccount, toAccount, msgKey string) error {
	payload := map[string]any{
		"From_Account": fromAccount,
		"To_Account":   toAccount,
		"MsgKey":       msgKey,
	}
	var resp struct {
		ErrorCode int    `json:"ErrorCode"`
		ErrorInfo string `json:"ErrorInfo"`
	}
	if err := c.post(ctx, "/v4/openim/admin_msgwithdraw", payload, &resp); err != nil {
		return err
	}
	if resp.ErrorCode != 0 {
		return fmt.Errorf("tencent withdraw error %d: %s", resp.ErrorCode, resp.ErrorInfo)
	}
	return nil
}

// PortraitItem 表示腾讯云 portrait_get 返回的单个用户资料项。
type PortraitItem struct {
	ToAccount   string `json:"To_Account"`
	ProfileItem []struct {
		Tag   string `json:"Tag"`
		Value any    `json:"Value"`
	} `json:"ProfileItem"`
	ResultCode int `json:"ResultCode"`
}

// GetPortraits 批量拉取用户资料（v4/profile/portrait_get，单批最多 100 人）。
func (c *Client) GetPortraits(ctx context.Context, userIDs, tags []string) ([]PortraitItem, error) {
	if len(tags) == 0 {
		tags = []string{
			"Tag_Profile_IM_Nick",
			"Tag_Profile_IM_Image",
			"Tag_Profile_IM_Gender",
			"Tag_Profile_IM_SelfSignature",
		}
	}
	payload := map[string]any{
		"To_Account": userIDs,
		"TagList":    tags,
	}
	var resp struct {
		ErrorCode       int            `json:"ErrorCode"`
		ErrorInfo       string         `json:"ErrorInfo"`
		UserProfileItem []PortraitItem `json:"UserProfileItem"`
	}
	if err := c.post(ctx, "/v4/profile/portrait_get", payload, &resp); err != nil {
		return nil, err
	}
	if resp.ErrorCode != 0 {
		return nil, fmt.Errorf("tencent portrait_get error %d: %s", resp.ErrorCode, resp.ErrorInfo)
	}
	return resp.UserProfileItem, nil
}

// FriendItem 表示腾讯云拉取好友返回的单条好友数据。
type FriendItem struct {
	ToAccount string
	Remark    string
}

// GetFriends 分页拉取指定用户的全部好友列表（v4/sns/friend_get）。
func (c *Client) GetFriends(ctx context.Context, fromAccount string) ([]FriendItem, error) {
	var all []FriendItem
	startIndex := 0
	for {
		payload := map[string]any{
			"From_Account": fromAccount,
			"StartIndex":   startIndex,
		}
		var resp struct {
			ErrorCode int    `json:"ErrorCode"`
			ErrorInfo string `json:"ErrorInfo"`
			Complete  int    `json:"CompleteFlag"`
			NextStart int    `json:"NextStartIndex"`
			Items     []struct {
				ToAccount string `json:"To_Account"`
				SnsItems  []struct {
					Tag   string `json:"Tag"`
					Value any    `json:"Value"`
				} `json:"SnsProfileItem"`
			} `json:"UserDataItem"`
		}
		if err := c.post(ctx, "/v4/sns/friend_get", payload, &resp); err != nil {
			return nil, err
		}
		if resp.ErrorCode != 0 {
			return nil, fmt.Errorf("tencent friend_get error %d: %s", resp.ErrorCode, resp.ErrorInfo)
		}
		for _, item := range resp.Items {
			fi := FriendItem{ToAccount: item.ToAccount}
			for _, sns := range item.SnsItems {
				if sns.Tag == "Tag_SNS_IM_Remark" {
					fi.Remark, _ = sns.Value.(string)
				}
			}
			all = append(all, fi)
		}
		if resp.Complete == 1 || resp.NextStart <= startIndex || len(resp.Items) == 0 {
			break
		}
		startIndex = resp.NextStart
	}
	return all, nil
}

// GetBlacklist 拉取指定用户的全部黑名单（v4/sns/black_list_get）。
func (c *Client) GetBlacklist(ctx context.Context, fromAccount string) ([]string, error) {
	var all []string
	startIndex := 0
	for {
		payload := map[string]any{
			"From_Account": fromAccount,
			"StartIndex":   startIndex,
			"MaxLimited":   100,
			"LastSequence": 0,
		}
		var resp struct {
			ErrorCode int    `json:"ErrorCode"`
			ErrorInfo string `json:"ErrorInfo"`
			NextStart int    `json:"NextStartIndex"`
			Items     []struct {
				ToAccount string `json:"To_Account"`
			} `json:"BlackListItem"`
		}
		if err := c.post(ctx, "/v4/sns/black_list_get", payload, &resp); err != nil {
			return nil, err
		}
		if resp.ErrorCode != 0 {
			return nil, fmt.Errorf("tencent black_list_get error %d: %s", resp.ErrorCode, resp.ErrorInfo)
		}
		for _, item := range resp.Items {
			if item.ToAccount != "" {
				all = append(all, item.ToAccount)
			}
		}
		if resp.NextStart <= startIndex || len(resp.Items) == 0 {
			break
		}
		startIndex = resp.NextStart
	}
	return all, nil
}

// HistoryFile 表示腾讯云按小时返回的历史消息文件下载信息。
type HistoryFile struct {
	URL        string `json:"URL"`
	ExpireTime string `json:"ExpireTime"`
	FileSize   int64  `json:"FileSize"`
	FileMD5    string `json:"FileMD5"`
}

// GetHistoryFiles 查询指定小时（格式 YYYYMMDDHH，例如 2026050112）的单聊历史日志文件下载地址。
func (c *Client) GetHistoryFiles(ctx context.Context, msgTimeHour string) ([]HistoryFile, error) {
	payload := map[string]any{
		"ChatType": "C2C",
		"MsgTime":  msgTimeHour,
	}
	var resp struct {
		ErrorCode int           `json:"ErrorCode"`
		ErrorInfo string        `json:"ErrorInfo"`
		Files     []HistoryFile `json:"File"`
	}
	if err := c.post(ctx, "/v4/open_msg_svc/get_history", payload, &resp); err != nil {
		return nil, err
	}
	if resp.ErrorCode != 0 {
		return nil, fmt.Errorf("tencent get_history error %d: %s", resp.ErrorCode, resp.ErrorInfo)
	}
	return resp.Files, nil
}

func (c *Client) post(ctx context.Context, apiPath string, payload any, out any) error {
	userSig, err := GenUserSig(c.sdkAppID, c.secretKey, c.adminUser, 3600, time.Now().UTC())
	if err != nil {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal tencent request: %w", err)
	}
	q := url.Values{}
	q.Set("sdkappid", c.sdkAppID)
	q.Set("identifier", c.adminUser)
	q.Set("usersig", userSig)
	q.Set("random", fmt.Sprintf("%d", rand.Uint32()))
	q.Set("contenttype", "json")

	endpoint := fmt.Sprintf("%s%s?%s", c.baseURL, apiPath, q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("new tencent request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("do tencent request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return fmt.Errorf("read tencent response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("tencent http status %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("decode tencent response: %w", err)
		}
	}
	return nil
}
