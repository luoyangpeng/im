package tencentim

import (
	"encoding/json"
	"fmt"

	"im/internal/c2c"
)

// MsgElem 表示腾讯云 IM 单条 MsgBody 元素结构。
type MsgElem struct {
	MsgType    string         `json:"MsgType"`
	MsgContent map[string]any `json:"MsgContent"`
}

// ConvertTxMsgBodyToSelf 将腾讯云 IM 的 MsgBody 列表转换为自建 IM 的 (msg_type, content)。
// 多元素消息默认取首个核心元素，并保留完整原始数组于 raw_elems 便于业务兜底解析。
func ConvertTxMsgBodyToSelf(elems []MsgElem) (int, map[string]any, error) {
	if len(elems) == 0 {
		return 0, nil, fmt.Errorf("empty tencent MsgBody")
	}
	first := elems[0]
	mc := first.MsgContent
	if mc == nil {
		mc = map[string]any{}
	}

	switch first.MsgType {
	case "TIMTextElem":
		text, _ := mc["Text"].(string)
		if text == "" {
			text = " "
		}
		return c2c.MsgText, map[string]any{"text": text}, nil

	case "TIMImageElem":
		content := map[string]any{}
		if infos, ok := mc["ImageInfoArray"].([]any); ok && len(infos) > 0 {
			if m, ok := infos[0].(map[string]any); ok {
				content["url"], _ = m["URL"].(string)
				content["width"] = m["Width"]
				content["height"] = m["Height"]
				content["size"] = m["Size"]
			}
			content["variants"] = infos
		}
		if uuid, ok := mc["UUID"].(string); ok && uuid != "" {
			content["tx_uuid"] = uuid
		}
		if content["url"] == nil || content["url"] == "" {
			content["url"] = "tx://image/unknown"
		}
		return c2c.MsgImage, content, nil

	case "TIMSoundElem":
		urlStr, _ := mc["Url"].(string)
		if urlStr == "" {
			urlStr = "tx://sound/unknown"
		}
		return c2c.MsgSound, map[string]any{
			"url":      urlStr,
			"size":     mc["Size"],
			"duration": mc["Second"],
			"tx_uuid":  mc["UUID"],
		}, nil

	case "TIMVideoFileElem":
		urlStr, _ := mc["VideoUrl"].(string)
		if urlStr == "" {
			urlStr = "tx://video/unknown"
		}
		return c2c.MsgVideo, map[string]any{
			"url":           urlStr,
			"size":          mc["VideoSize"],
			"duration":      mc["VideoSecond"],
			"format":        mc["VideoFormat"],
			"thumb_url":     mc["ThumbUrl"],
			"thumb_width":   mc["ThumbWidth"],
			"thumb_height":  mc["ThumbHeight"],
			"tx_video_uuid": mc["VideoUUID"],
		}, nil

	case "TIMFileElem":
		urlStr, _ := mc["Url"].(string)
		if urlStr == "" {
			urlStr = "tx://file/unknown"
		}
		return c2c.MsgFile, map[string]any{
			"url":     urlStr,
			"name":    mc["FileName"],
			"size":    mc["FileSize"],
			"tx_uuid": mc["UUID"],
		}, nil

	case "TIMLocationElem":
		return c2c.MsgLocation, map[string]any{
			"desc": mc["Desc"],
			"lat":  toFloat64(mc["Latitude"]),
			"lng":  toFloat64(mc["Longitude"]),
		}, nil

	case "TIMFaceElem":
		return c2c.MsgFace, map[string]any{
			"index": toFloat64(mc["Index"]),
			"data":  fmt.Sprintf("%v", mc["Data"]),
		}, nil

	case "TIMCustomElem":
		content := map[string]any{
			"data": mc["Data"],
			"desc": mc["Desc"],
			"ext":  mc["Ext"],
		}
		// 若 Data 本身为 JSON 对象字符串，额外展开 parsed 字段方便业务读取
		if ds, ok := mc["Data"].(string); ok && ds != "" {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(ds), &parsed); err == nil {
				content["parsed"] = parsed
			}
		}
		return c2c.MsgCustom, content, nil

	default:
		// 未知元素降级为自定义消息保留原始结构，确保迁移/桥接不丢数据
		return c2c.MsgCustom, map[string]any{
			"tx_msg_type": first.MsgType,
			"raw":         mc,
		}, nil
	}
}

// ConvertSelfToTxMsgBody 将自建 IM 消息转换为腾讯云 IM REST sendmsg 所需的 MsgBody 数组。
func ConvertSelfToTxMsgBody(msgType int, content map[string]any) []MsgElem {
	if content == nil {
		content = map[string]any{}
	}
	switch msgType {
	case c2c.MsgText:
		text, _ := content["text"].(string)
		return []MsgElem{{
			MsgType:    "TIMTextElem",
			MsgContent: map[string]any{"Text": text},
		}}

	case c2c.MsgImage:
		urlStr, _ := content["url"].(string)
		return []MsgElem{{
			MsgType: "TIMImageElem",
			MsgContent: map[string]any{
				"UUID":        stringOrDefault(content["tx_uuid"], stringOrDefault(content["object_key"], "self_img")),
				"ImageFormat": 255,
				"ImageInfoArray": []map[string]any{{
					"Type":   1,
					"Size":   toInt64(content["size"]),
					"Width":  toInt64(content["width"]),
					"Height": toInt64(content["height"]),
					"URL":    urlStr,
				}},
			},
		}}

	case c2c.MsgSound:
		urlStr, _ := content["url"].(string)
		return []MsgElem{{
			MsgType: "TIMSoundElem",
			MsgContent: map[string]any{
				"Url":    urlStr,
				"UUID":   stringOrDefault(content["tx_uuid"], "self_snd"),
				"Size":   toInt64(content["size"]),
				"Second": toInt64(content["duration"]),
			},
		}}

	case c2c.MsgVideo:
		urlStr, _ := content["url"].(string)
		return []MsgElem{{
			MsgType: "TIMVideoFileElem",
			MsgContent: map[string]any{
				"VideoUrl":    urlStr,
				"VideoUUID":   stringOrDefault(content["tx_video_uuid"], "self_vid"),
				"VideoSize":   toInt64(content["size"]),
				"VideoSecond": toInt64(content["duration"]),
				"VideoFormat": stringOrDefault(content["format"], "mp4"),
				"ThumbUrl":    stringOrDefault(content["thumb_url"], ""),
				"ThumbWidth":  toInt64(content["thumb_width"]),
				"ThumbHeight": toInt64(content["thumb_height"]),
			},
		}}

	case c2c.MsgFile:
		urlStr, _ := content["url"].(string)
		return []MsgElem{{
			MsgType: "TIMFileElem",
			MsgContent: map[string]any{
				"Url":      urlStr,
				"UUID":     stringOrDefault(content["tx_uuid"], "self_file"),
				"FileSize": toInt64(content["size"]),
				"FileName": stringOrDefault(content["name"], "file"),
			},
		}}

	case c2c.MsgLocation:
		return []MsgElem{{
			MsgType: "TIMLocationElem",
			MsgContent: map[string]any{
				"Desc":      stringOrDefault(content["desc"], ""),
				"Latitude":  toFloat64(content["lat"]),
				"Longitude": toFloat64(content["lng"]),
			},
		}}

	case c2c.MsgFace:
		return []MsgElem{{
			MsgType: "TIMFaceElem",
			MsgContent: map[string]any{
				"Index": toInt64(content["index"]),
				"Data":  stringOrDefault(content["data"], ""),
			},
		}}

	default:
		dataStr, ok := content["data"].(string)
		if !ok {
			raw, _ := json.Marshal(content)
			dataStr = string(raw)
		}
		return []MsgElem{{
			MsgType: "TIMCustomElem",
			MsgContent: map[string]any{
				"Data": dataStr,
				"Desc": stringOrDefault(content["desc"], ""),
				"Ext":  stringOrDefault(content["ext"], ""),
			},
		}}
	}
}

func stringOrDefault(v any, def string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return def
}

func toFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

func toInt64(v any) int64 {
	return int64(toFloat64(v))
}
