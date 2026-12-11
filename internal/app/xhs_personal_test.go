package app

import (
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/plugin"
)

func TestXHSStablePersonalIdentitiesAndWriteFailure(t *testing.T) {
	a := app{settingsFile: filepath.Join(t.TempDir(), "settings.json")}
	s := a.xhsPersonal(&pluginApp{})
	first := plugin.CatalogCard{ID: "https://www.rednote.com/explore/507f1f77bcf86cd799439011", Remarks: "同名作者", AuthorURL: "https://www.rednote.com/zh/user/profile/507f1f77bcf86cd799439022?xsec_source=first"}
	second := first
	second.AuthorURL = "https://www.rednote.com/user/profile/507f1f77bcf86cd799439033"
	if err := s.ToggleFollow(first); err != nil {
		t.Fatal(err)
	}
	if err := s.ToggleFollow(second); err != nil {
		t.Fatal(err)
	}
	alias := first
	alias.ID = "https://www.xiaohongshu.com/discovery/item/507f1f77bcf86cd799439011?source=second"
	alias.AuthorURL = "https://xiaohongshu.com/user/profile/507f1f77bcf86cd799439022?source=other"
	alias.Remarks = "新名字"
	if !s.IsFollowing(alias) || !s.IsFollowing(second) || len(s.Following()) != 2 {
		t.Fatal("expected two stable author identities")
	}
	if err := s.ToggleSaved(first); err != nil || !s.IsSaved(alias) {
		t.Fatal(err, "note alias not recognized")
	}
	// A failure to persist must not superficially toggle the in-memory button.
	blocked := filepath.Join(t.TempDir(), "regular-file")
	if err := os.WriteFile(blocked, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(blocked, "data")
	if s.ToggleSaved(alias) == nil || !s.IsSaved(first) {
		t.Fatal("lost saved note after failed write")
	}
	if s.ToggleFollow(alias) == nil || !s.IsFollowing(first) {
		t.Fatal("lost follow after failed write")
	}
	if s.SetProfileURL(first.AuthorURL) == nil || s.ProfileURL() != "" {
		t.Fatal("failed link appeared to persist")
	}
}
func TestXHSPublicProfileLinksOnly(t *testing.T) {
	const id = "507f1f77bcf86cd799439022"
	for in, want := range map[string]string{
		"我的主页 http://xhslink.com/m/ab_cd，点这里":                                      "https://xhslink.com/m/ab_cd",
		"https://www.rednote.com/user/profile/" + id + "#notes":                    "https://www.rednote.com/user/profile/" + id,
		"https://www.rednote.com/user/profile/" + id + "/507f1f77bcf86cd799439033": "",
		"https://xhslink.com/o/note":                                               "",
		"https://xhslink.com.evil.invalid/m/test":                                  "",
		"https://www.rednote.com@evil.invalid/user/profile/" + id:                  "",
		"https://www.rednote.com:123/user/profile/" + id:                           "",
	} {
		if got := xhsProfileLinkFromText(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
func TestXHSAuthorCoverOnlyResolvesUnambiguousPublicPost(t *testing.T) {
	c := plugin.CatalogCard{Title: "雨后的校园", AuthorURL: "https://www.rednote.com/user/profile/507f1f77bcf86cd799439022", PosterURL: "https://sns-web.rednotecdn.com/example/cover_asset_1234567890!small", ContentKind: "preview"}
	full := c
	full.ID, full.ContentKind, full.Playable = "https://www.rednote.com/explore/507f1f77bcf86cd799439011", "video", true
	full.PosterURL = "https://sns-web.xhscdn.com/published/cover_asset_1234567890!large"
	p := &pluginApp{}
	a := &app{}
	page := func() plugin.CatalogCard {
		return a.xhsMatchPublicCovers(p, plugin.BrowsePage{Cards: []plugin.CatalogCard{c}}).Cards[0]
	}
	p.homeSections = []plugin.FeedSection{{Cards: []plugin.CatalogCard{full}}}
	if got := page(); got.ID != full.ID || !got.Playable {
		t.Fatal("missed matching official video")
	}
	other := full
	other.ID = "https://www.rednote.com/explore/507f1f77bcf86cd799439044"
	p.homeSections[0].Cards = append(p.homeSections[0].Cards, other)
	if page().ID != "" {
		t.Fatal("ambiguous cover opened the wrong post")
	}
	p.homeSections[0].Cards = p.homeSections[0].Cards[:1]
	c.AuthorURL = "https://www.rednote.com/user/profile/507f1f77bcf86cd799439077"
	if page().ID != "" {
		t.Fatal("cover from a different author opened")
	}
}
