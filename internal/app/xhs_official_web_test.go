package app

import "testing"

func TestXHSOfficialInPaneLinks(t *testing.T) {
	note := "https://www.rednote.com/zh/explore/507f1f77bcf86cd799439011?xsec_token=a-b_c"
	profile := "https://www.xiaohongshu.com/user/profile/507f1f77bcf86cd799439022"
	for input, want := range map[string]string{
		"笔记分享 " + note + "。":                                                    note,
		"作者 " + profile:                                                         profile,
		"复制此链接 http://xhslink.com/o/Ab_d123":                                    "https://xhslink.com/o/Ab_d123",
		"小红书上的风景":                                                               "",
		"https://www.rednote.com/website-login":                                 "",
		"https://www.rednote.com@else.invalid/explore/507f1f77bcf86cd799439011": "",
		"https://rednote.com.evil.invalid/explore/507f1f77bcf86cd799439011":     "",
		"https://www.rednote.com:9999/explore/507f1f77bcf86cd799439011":         "",
	} {
		if got := xhsWebSharedLink(input); got != want {
			t.Errorf("share %q: got %q, want %q", input, got, want)
		}
	}
	for raw, want := range map[string]bool{
		"https://www.rednote.com/zh":                           true,
		"https://www.xiaohongshu.com/website-login/user/login": true,
		"https://creator.xiaohongshu.com/publish/publish":      true,
		"https://xhslink.com/o/123":                            true,
		"https://www.rednote.com@unrelated.invalid/":           false,
		"https://foo.rednote.com.unrelated.invalid/":           false,
		"rednote://home":                                       false,
		"http://www.rednote.com/":                              false,
		"file:///etc/hosts":                                    false,
	} {
		if got := xhsWebURL(raw); got != want {
			t.Errorf("navigation %q: got %v", raw, got)
		}
	}
}

func TestXHSOfficialDockTracksWebsiteChannel(t *testing.T) {
	for raw, want := range map[string]string{
		"https://www.rednote.com/zh":                                       "discover",
		"https://www.rednote.com/zh/":                                      "discover",
		"https://www.xiaohongshu.com/explore":                              "discover",
		"https://www.rednote.com/zh?channel_id=homefeed.video_v3":          "video",
		"https://www.rednote.com/zh?channel_id=homefeed_recommend":         "discover",
		"https://www.rednote.com/zh/explore?channel_id=homefeed.video_v3":  "video",
		"https://www.rednote.com/zh/user/profile/507f1f77bcf86cd799439022": "",
		"https://www.rednote.com/website-login/error":                      "",
		"https://www.rednote.com/zh/explore/507f1f77bcf86cd799439011":      "",
	} {
		if _, got := xhsWebRoute(raw); got != want {
			t.Errorf("dock at %s = %q, want %q", raw, got, want)
		}
	}
	if !xhsWebNeedsLoginHome("https://www.rednote.com/website-login/error") ||
		xhsWebNeedsLoginHome("https://www.rednote.com/website-login/captcha") ||
		xhsWebNeedsLoginHome("https://www.rednote.com/zh") {
		t.Error("explicit login must preserve active official verification")
	}
}
