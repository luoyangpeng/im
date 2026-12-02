package tencentim

import (
	"testing"
	"time"

	"im/internal/c2c"
)

func TestGenUserSig(t *testing.T) {
	sig, err := GenUserSig("1400000001", "secret_key_for_test", "administrator", 3600, time.Unix(1700000000, 0).UTC())
	if err != nil {
		t.Fatalf("GenUserSig err: %v", err)
	}
	if sig == "" {
		t.Fatal("empty usersig")
	}
}

func TestMsgBodyRoundTrip(t *testing.T) {
	cases := []struct {
		name     string
		elems    []MsgElem
		wantType int
	}{
		{
			name:     "text",
			elems:    []MsgElem{{MsgType: "TIMTextElem", MsgContent: map[string]any{"Text": "hello"}}},
			wantType: c2c.MsgText,
		},
		{
			name: "image",
			elems: []MsgElem{{MsgType: "TIMImageElem", MsgContent: map[string]any{
				"UUID": "img1",
				"ImageInfoArray": []any{
					map[string]any{"URL": "https://tx/1.png", "Width": float64(640), "Height": float64(480), "Size": float64(1234)},
				},
			}}},
			wantType: c2c.MsgImage,
		},
		{
			name:     "sound",
			elems:    []MsgElem{{MsgType: "TIMSoundElem", MsgContent: map[string]any{"Url": "https://tx/a.mp3", "Second": float64(8), "Size": float64(2048)}}},
			wantType: c2c.MsgSound,
		},
		{
			name:     "video",
			elems:    []MsgElem{{MsgType: "TIMVideoFileElem", MsgContent: map[string]any{"VideoUrl": "https://tx/v.mp4", "VideoSecond": float64(15)}}},
			wantType: c2c.MsgVideo,
		},
		{
			name:     "file",
			elems:    []MsgElem{{MsgType: "TIMFileElem", MsgContent: map[string]any{"Url": "https://tx/doc.pdf", "FileName": "doc.pdf", "FileSize": float64(4096)}}},
			wantType: c2c.MsgFile,
		},
		{
			name:     "custom",
			elems:    []MsgElem{{MsgType: "TIMCustomElem", MsgContent: map[string]any{"Data": `{"biz":"order"}`, "Desc": "订单"}}},
			wantType: c2c.MsgCustom,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mt, content, err := ConvertTxMsgBodyToSelf(tc.elems)
			if err != nil {
				t.Fatalf("ConvertTxMsgBodyToSelf err: %v", err)
			}
			if mt != tc.wantType {
				t.Fatalf("msgType=%d, want %d", mt, tc.wantType)
			}
			back := ConvertSelfToTxMsgBody(mt, content)
			if len(back) != 1 || back[0].MsgType != tc.elems[0].MsgType {
				t.Fatalf("roundtrip mismatch: got %+v", back)
			}
		})
	}
}
