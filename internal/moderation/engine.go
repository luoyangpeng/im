package moderation

import (
	"strings"
	"unicode"
)

// matchWords 对文本执行本地敏感词匹配，返回首个命中词。
func matchWords(text string, words []Word) *Word {
	if text == "" || len(words) == 0 {
		return nil
	}
	normalized := normalizeText(text)
	for i := range words {
		w := &words[i]
		if !w.Enabled || w.Word == "" {
			continue
		}
		needle := normalizeText(w.Word)
		if needle == "" {
			continue
		}
		switch w.MatchMode {
		case matchExact:
			if normalized == needle {
				return w
			}
		default: // fuzzy：子串包含（已做全角/大小写归一）
			if strings.Contains(normalized, needle) {
				return w
			}
		}
	}
	return nil
}

// normalizeText 做轻量归一：小写、去空白、全角转半角，便于 fuzzy 命中。
func normalizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r = r - 0xFEE0
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func extractText(content map[string]any) string {
	if content == nil {
		return ""
	}
	if t, ok := content["text"].(string); ok {
		return t
	}
	if t, ok := content["data"].(string); ok {
		return t
	}
	return ""
}

func extractURL(content map[string]any) string {
	if content == nil {
		return ""
	}
	if u, ok := content["url"].(string); ok && strings.TrimSpace(u) != "" {
		return strings.TrimSpace(u)
	}
	if k, ok := content["object_key"].(string); ok {
		return strings.TrimSpace(k)
	}
	return ""
}

func sceneOfMsgType(msgType int) string {
	switch msgType {
	case 1:
		return sceneText
	case 2:
		return sceneImage
	case 3:
		return sceneAudio
	case 4:
		return sceneVideo
	case 5:
		return sceneFile
	case 8:
		return sceneCustom
	default:
		return sceneCustom
	}
}

func replaceMask(text, word string) string {
	if word == "" {
		return text
	}
	mask := strings.Repeat("*", len([]rune(word)))
	// 简单大小写不敏感替换原文中的词
	lowerText := strings.ToLower(text)
	lowerWord := strings.ToLower(word)
	idx := strings.Index(lowerText, lowerWord)
	if idx < 0 {
		return strings.Repeat("*", len([]rune(text)))
	}
	return text[:idx] + mask + text[idx+len(word):]
}
