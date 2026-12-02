package media

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const (
	// MediaTypeImage 表示图片类型上传。
	MediaTypeImage = "image"
	// MediaTypeSound 表示语音类型上传。
	MediaTypeSound = "sound"
	// MediaTypeVideo 表示视频类型上传。
	MediaTypeVideo = "video"
	// MediaTypeFile 表示通用文件类型上传。
	MediaTypeFile = "file"
)

var (
	extPattern = regexp.MustCompile(`^[a-z0-9]{1,12}$`)

	defaultAllowedMIMEs = map[string]struct{}{
		"image/jpeg":               {},
		"image/png":                {},
		"image/gif":                {},
		"image/webp":               {},
		"audio/mpeg":               {},
		"audio/mp4":                {},
		"audio/aac":                {},
		"audio/ogg":                {},
		"audio/amr":                {},
		"audio/wav":                {},
		"video/mp4":                {},
		"video/quicktime":          {},
		"video/webm":               {},
		"application/pdf":          {},
		"application/zip":          {},
		"application/octet-stream": {},
		"text/plain":               {},
		"application/msword":       {},
		"application/vnd.ms-excel": {},
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document": {},
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":       {},
	}
)

// Service 编排媒体上传预签名签发与上传确认流程。
type Service struct {
	cfg     *config.Config
	store   TicketStore
	log     *slog.Logger
	metrics *metrics.Counters
	mimes   map[string]struct{}
}

// New 创建媒体服务实例。
func New(cfg *config.Config, store TicketStore, log *slog.Logger, m *metrics.Counters) *Service {
	mimes := make(map[string]struct{}, len(defaultAllowedMIMEs))
	if len(cfg.Media.AllowedMIMEs) > 0 {
		for _, item := range cfg.Media.AllowedMIMEs {
			if trimmed := strings.ToLower(strings.TrimSpace(item)); trimmed != "" {
				mimes[trimmed] = struct{}{}
			}
		}
	} else {
		for k := range defaultAllowedMIMEs {
			mimes[k] = struct{}{}
		}
	}
	return &Service{
		cfg:     cfg,
		store:   store,
		log:     log,
		metrics: m,
		mimes:   mimes,
	}
}

// PrepareReq 表示 media.prepare 命令请求体。
type PrepareReq struct {
	MediaType string `json:"media_type"`
	Filename  string `json:"filename"`
	MIME      string `json:"mime"`
	Size      int64  `json:"size"`
}

// PrepareResp 表示 media.prepare 命令响应体。
type PrepareResp struct {
	ObjectKey string            `json:"object_key"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// Prepare 校验媒体上传参数、签发对象存储预签名 PUT URL 并写入临时票据。
func (s *Service) Prepare(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req PrepareReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.MediaPrepareFail.Add(1)
		return nil, errcode.MediaInvalidParam
	}
	req.MediaType = strings.ToLower(strings.TrimSpace(req.MediaType))
	req.MIME = strings.ToLower(strings.TrimSpace(req.MIME))

	if !validMediaType(req.MediaType) {
		s.metrics.MediaPrepareFail.Add(1)
		return nil, errcode.MediaInvalidParam
	}
	if req.Size <= 0 || req.Size > s.cfg.Media.MaxFileBytes {
		s.metrics.MediaPrepareFail.Add(1)
		return nil, errcode.MediaInvalidParam
	}
	if _, ok := s.mimes[req.MIME]; !ok {
		s.metrics.MediaPrepareFail.Add(1)
		return nil, errcode.MediaInvalidParam
	}

	ext := sanitizeExt(req.Filename, req.MIME)
	now := time.Now().UTC().Truncate(time.Microsecond)
	objectID := strings.ReplaceAll(uuid.NewString(), "-", "")
	objectKey := fmt.Sprintf("media/%s/%s/%s.%s", sdkAppID, now.Format("2006/01/02"), objectID, ext)

	uploadURL, headers, err := PresignPUT(PresignInput{
		Endpoint:     s.cfg.Media.Endpoint,
		Bucket:       s.cfg.Media.Bucket,
		Region:       s.cfg.Media.Region,
		AccessKey:    s.cfg.Media.AccessKey,
		SecretKey:    s.cfg.Media.SecretKey,
		UsePathStyle: s.cfg.Media.UsePathStyle,
		ObjectKey:    objectKey,
		ContentType:  req.MIME,
		Expires:      s.cfg.Media.UploadTTL,
		Now:          now,
	})
	if err != nil {
		s.log.Error("media presign failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.MediaPrepareFail.Add(1)
		return nil, errcode.MediaStorageFailed
	}

	ticket := UploadTicket{
		SDKAppID:  sdkAppID,
		UserID:    userID,
		MediaType: req.MediaType,
		ObjectKey: objectKey,
		MIME:      req.MIME,
		Size:      req.Size,
		CreatedAt: now,
	}
	if err := s.store.SaveTicket(ctx, ticket, s.cfg.Media.TicketTTL); err != nil {
		s.log.Error("media save ticket failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.MediaPrepareFail.Add(1)
		return nil, errcode.Internal
	}

	s.metrics.MediaPrepareOK.Add(1)
	s.log.Info("media.prepare",
		"sdk_app_id", sdkAppID,
		"user", userID,
		"media_type", req.MediaType,
		"size", req.Size,
		"object_key", objectKey,
	)
	return &PrepareResp{
		ObjectKey: objectKey,
		UploadURL: uploadURL,
		Method:    "PUT",
		Headers:   headers,
		ExpiresAt: now.Add(s.cfg.Media.UploadTTL),
	}, errcode.OK
}

// FinishReq 表示 media.finish 命令请求体。
type FinishReq struct {
	ObjectKey string `json:"object_key"`
	Size      int64  `json:"size,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

// FinishResp 表示 media.finish 命令响应体。
type FinishResp struct {
	ObjectKey string `json:"object_key"`
	URL       string `json:"url"`
	MediaType string `json:"media_type"`
	MIME      string `json:"mime"`
	Size      int64  `json:"size"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

// Finish 确认客户端直传完成，校验上传票据归属并返回可访问下载 URL。
func (s *Service) Finish(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req FinishReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.MediaFinishFail.Add(1)
		return nil, errcode.MediaInvalidParam
	}
	req.ObjectKey = strings.TrimSpace(req.ObjectKey)
	if req.ObjectKey == "" || strings.Contains(req.ObjectKey, "..") {
		s.metrics.MediaFinishFail.Add(1)
		return nil, errcode.MediaInvalidParam
	}

	ticket, err := s.store.ConsumeTicket(ctx, sdkAppID, req.ObjectKey)
	if err != nil {
		s.log.Error("media consume ticket failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.MediaFinishFail.Add(1)
		return nil, errcode.Internal
	}
	if ticket == nil || ticket.UserID != userID {
		s.metrics.MediaFinishFail.Add(1)
		return nil, errcode.MediaUploadNotFound
	}

	finalSize := ticket.Size
	if req.Size > 0 {
		if req.Size > s.cfg.Media.MaxFileBytes {
			s.metrics.MediaFinishFail.Add(1)
			return nil, errcode.MediaInvalidParam
		}
		finalSize = req.Size
	}

	downloadURL := s.buildPublicURL(ticket.ObjectKey)
	s.metrics.MediaFinishOK.Add(1)
	s.log.Info("media.finish",
		"sdk_app_id", sdkAppID,
		"user", userID,
		"media_type", ticket.MediaType,
		"object_key", ticket.ObjectKey,
		"size", finalSize,
	)
	return &FinishResp{
		ObjectKey: ticket.ObjectKey,
		URL:       downloadURL,
		MediaType: ticket.MediaType,
		MIME:      ticket.MIME,
		Size:      finalSize,
		Width:     req.Width,
		Height:    req.Height,
		Duration:  req.Duration,
		SHA256:    strings.TrimSpace(req.SHA256),
	}, errcode.OK
}

func (s *Service) buildPublicURL(objectKey string) string {
	base := strings.TrimRight(s.cfg.Media.PublicBaseURL, "/")
	if base == "" {
		endpoint := strings.TrimRight(s.cfg.Media.Endpoint, "/")
		if s.cfg.Media.UsePathStyle {
			base = endpoint + "/" + s.cfg.Media.Bucket
		} else {
			base = endpoint
		}
	}
	return base + "/" + strings.TrimPrefix(objectKey, "/")
}

func validMediaType(t string) bool {
	switch t {
	case MediaTypeImage, MediaTypeSound, MediaTypeVideo, MediaTypeFile:
		return true
	default:
		return false
	}
}

func sanitizeExt(filename, mime string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filepath.Base(filename)), "."))
	if ext != "" && extPattern.MatchString(ext) {
		return ext
	}
	switch mime {
	case "image/jpeg":
		return "jpg"
	case "image/png":
		return "png"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "audio/mpeg":
		return "mp3"
	case "audio/aac", "audio/mp4":
		return "m4a"
	case "audio/amr":
		return "amr"
	case "video/mp4":
		return "mp4"
	case "application/pdf":
		return "pdf"
	default:
		return "bin"
	}
}
