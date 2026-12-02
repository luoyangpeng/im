package main

import (
	"strings"
	"testing"
	"time"

	"im/internal/tencentim"
)

func TestParseHistoryLinesAndClientMsgID(t *testing.T) {
	lines := strings.Join([]string{
		`{"From_Account":"u_a","To_Account":"u_b","MsgSeq":10,"MsgRandom":1,"MsgTime":1700000000,"MsgKey":"10_1_1700000000","MsgBody":[{"MsgType":"TIMTextElem","MsgContent":{"Text":"hi"}}]}`,
		`bad-json-line`,
		`{"From_Account":"u_a","To_Account":"u_a","MsgSeq":11,"MsgTime":1700000001,"MsgBody":[{"MsgType":"TIMTextElem","MsgContent":{"Text":"self"}}]}`,
	}, "\n")

	recs, err := parseHistoryLines(strings.NewReader(lines))
	if err != nil {
		t.Fatalf("parseHistoryLines err: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("parsed=%d, want 1", len(recs))
	}
	id := buildMigratedClientMsgID(recs[0])
	if id != "tx_10_1_1700000000" {
		t.Fatalf("unexpected client_msg_id=%q", id)
	}
}

func TestPortraitToProfile(t *testing.T) {
	item := tencentim.PortraitItem{
		ToAccount: "u_1",
		ProfileItem: []struct {
			Tag   string `json:"Tag"`
			Value any    `json:"Value"`
		}{
			{Tag: "Tag_Profile_IM_Nick", Value: "Alice"},
			{Tag: "Tag_Profile_IM_Image", Value: "https://cdn/a.png"},
			{Tag: "Tag_Profile_IM_Gender", Value: "Gender_Type_Female"},
			{Tag: "Tag_Profile_Custom_Level", Value: 5},
		},
	}
	p := portraitToProfile("10001", item, time.Now().UTC())
	if p.Nick != "Alice" || p.Gender != 2 || p.Custom["Level"] != 5 {
		t.Fatalf("unexpected profile: %+v", p)
	}
}
