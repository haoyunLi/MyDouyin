package app

import (
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestXHSAccountFollowedNotesExcludeRecommendedAuthors(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	bundle, ok := plugin.BuiltinBundle(xhsPluginID)
	if !ok {
		t.Fatal("missing built-in RedNote market package")
	}
	if _, err := a.applyInstalledBundle(bundle); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.pluginsClose)
	a.openExternalURL = func(string) error {
		t.Error("followed note opened outside the app")
		return nil
	}
	a.switchMode(pluginMode(xhsPluginID))
	p := a.activePlugin()
	tt.Frame()
	const self = "https://www.rednote.com/zh/user/profile/507f191e810c19729de86100"
	const authorA = "https://www.rednote.com/zh/user/profile/507f191e810c19729de86101"
	const authorB = "https://www.xiaohongshu.com/user/profile/507f191e810c19729de86102"
	const authorC = "https://www.rednote.com/zh/user/profile/507f191e810c19729de86103"
	note := func(id, author, byline, title string) plugin.CatalogCard {
		return plugin.CatalogCard{ID: "https://www.rednote.com/zh/discovery/item/" + id, AuthorURL: author, Remarks: byline, Title: title, ContentKind: "note"}
	}
	authorCards := []plugin.CatalogCard{
		{AuthorURL: authorA, Remarks: "海边的记录"},
		{AuthorURL: authorB, Remarks: "山间手记"},
	}
	first := note("507f1f77bcf86cd799439001", "https://www.xiaohongshu.com/user/profile/507f191e810c19729de86101?xsec_source=share", "海边的记录（新昵称）", "日落时的灯塔")
	second := note("507f1f77bcf86cd799439002", authorB, "山间手记", "清晨的步道")
	other := note("507f1f77bcf86cd799439003", authorC, "海边的记录", "同名推荐作者的无关笔记")
	noAuthor := note("507f1f77bcf86cd799439004", "", "海边的记录", "只有显示名称的推荐")
	assertHidden := func(cards ...plugin.CatalogCard) {
		t.Helper()
		for _, card := range cards {
			if tt.HasText(card.Title) {
				t.Fatalf("unexpected note on the account timeline: %q", card.Title)
			}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	// Discovery and files saved by older versions can contain accounts outside the online follow list.
	p.homeSections = []plugin.FeedSection{{Cards: []plugin.CatalogCard{other, noAuthor}}}
	if err := a.xhsPersonal(p).ToggleFollow(other); err != nil {
		t.Fatal(err)
	}
	click("关注")
	f := &p.xhsAccountFeed
	if !f.open || p.root != pluginRootXHSFollowing {
		t.Fatal("the follow dock did not open the account's notes")
	}
	ready := xhsFollowSource{Status: "ready", SelfURL: self, Authors: authorCards}
	f.applySource(ready)
	a.xhsWebAccountChanged(p, xhsWebAccount{Status: "signedin", SelfURL: self})
	f.applyPosts(authorCards[0], xhsFollowPostPage{Status: "ok", Cards: []plugin.CatalogCard{first, other, noAuthor}})
	f.applyPosts(authorCards[1], xhsFollowPostPage{Status: "ok", Cards: []plugin.CatalogCard{second, first}})
	tt.Frame()
	assertHidden(other, noAuthor)
	if !tt.HasText(first.Title) || !tt.HasText(second.Title) || len(f.cards) != 2 {
		t.Fatalf("followed creators' notes or account isolation incorrect: %q", tt.Texts())
	}
	for _, label := range []string{"下载列表", "设置", "历史", "视频", "我的", "切换模式", "下载列表", "设置"} {
		bounds, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing hover target %s", label)
		}
		tt.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
		tt.Advance(1200 * time.Millisecond)
		tt.Frame()
		if !f.open || !tt.HasText(first.Title) || !tt.HasText(second.Title) || a.dl.open || a.settingsOpen || a.hubUI.open || a.brandMenuOpen {
			t.Fatalf("hovering %q hid the current notes or opened a panel", label)
		}
	}
	click(first.Title)
	if pg := p.xhsLive.top(); pg == nil || pg.link != first.ID || p.player != nil {
		t.Fatal("followed note did not open its native detail")
	}
	click("返回")
	if !f.open || f.noteURL != "" || !tt.HasText(first.Title) || !tt.HasText(second.Title) || p.root != pluginRootXHSFollowing {
		t.Fatalf("return did not restore followed notes: %q", tt.Texts())
	}
	f.applyPosts(authorCards[0], xhsFollowPostPage{Status: "ok", SelfID: "507f191e810c19729de861ff", Cards: []plugin.CatalogCard{other}})
	tt.Frame()
	if f.status != "changed" || len(f.cards) != 0 || tt.HasText(first.Title) {
		t.Fatalf("new account in an author response left the old timeline: %q", tt.Texts())
	}
	f.applySource(ready)
	f.applyPosts(authorCards[0], xhsFollowPostPage{Status: "ok", Cards: []plugin.CatalogCard{first}})
	a.xhsWebAccountChanged(p, xhsWebAccount{Status: "guest"})
	tt.Frame()
	assertHidden(first, second, other, noAuthor)
	if !tt.HasText("登录小红书后查看关注动态") || len(f.cards) != 0 {
		t.Fatalf("expired session exposed previously followed or local notes: %q", tt.Texts())
	}
	for status, label := range map[string]string{"unavailable": "小红书网页暂未提供这个账号的关注列表", "empty": "这个账号还没有关注任何人"} {
		f.applySource(xhsFollowSource{Status: status, SelfURL: "https://www.rednote.com/zh/user/profile/507f191e810c19729de861ff"})
		tt.Frame()
		assertHidden(first, second, other, noAuthor)
		if !tt.HasText(label) || len(f.cards) != 0 || f.status != status {
			t.Fatalf("source %q leaked other accounts' posts: %q", status, tt.Texts())
		}
	}
}
