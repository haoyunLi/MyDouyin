package app

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// xhsFixturePlugin represents an older installed package using the native catalog.
type xhsFixturePlugin struct {
	fakeDPPlugin
	lastQuery  string
	cards      []plugin.CatalogCard
	authorPage func(string) (plugin.BrowsePage, error)
}

func (f *xhsFixturePlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	if q.Kind == "author" {
		if f.authorPage != nil {
			return f.authorPage(q.Query)
		}
		for _, card := range f.cards {
			if card.AuthorURL == q.Query {
				return plugin.BrowsePage{Profile: &plugin.AuthorProfile{ID: "507f191e810c19729de860ea", URL: card.AuthorURL, Name: card.Remarks, Bio: "港口摄影日记"}, Cards: []plugin.CatalogCard{card}, Page: 1}, nil
			}
		}
		return plugin.BrowsePage{}, fmt.Errorf("unexpected author: %s", q.Query)
	}
	f.lastQuery = q.Query
	if q.Query == "" && len(f.cards) != 0 {
		return plugin.BrowsePage{Page: 1, Cards: f.cards}, nil
	}
	return plugin.BrowsePage{Page: 1, Cards: []plugin.CatalogCard{{
		ID: "https://xhslink.com/o/example", Title: "小樽游记", ContentKind: "note",
		Description: "在运河边散步。",
	}}}, nil
}

func TestXHSFollowingRefreshesPublicAuthorPosts(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	bundle, ok := plugin.BuiltinBundle(xhsPluginID)
	if !ok {
		t.Fatal("missing RedNote bundle")
	}
	m, err := a.applyInstalledBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	const authorURL = "https://www.rednote.com/zh/user/profile/507f191e810c19729de860ea"
	post := func(id, title string) plugin.CatalogCard {
		return plugin.CatalogCard{ID: "https://www.rednote.com/zh/discovery/item/" + id, AuthorURL: authorURL, Remarks: "岛上摄影师", Title: title, ContentKind: "note"}
	}
	home := post("507f1f77bcf86cd799439011", "发现里的照片")
	first := post("507f1f77bcf86cd799439012", "仅主页公开的日落")
	second := post("507f1f77bcf86cd799439013", "新发表的海边照片")
	cover := plugin.CatalogCard{Title: "主页仅有封面的笔记", ContentKind: "preview", AuthorURL: authorURL, Remarks: home.Remarks, PosterURL: "https://sns-web.rednotecdn.com/public/cover.jpg"}
	replies := make(chan plugin.CatalogCard, 2)
	replies <- first
	replies <- second
	close(replies)
	f := &xhsFixturePlugin{cards: []plugin.CatalogCard{home}, authorPage: func(url string) (plugin.BrowsePage, error) {
		card, ok := <-replies
		if !ok || url != authorURL {
			return plugin.BrowsePage{}, fmt.Errorf("profile unavailable")
		}
		return plugin.BrowsePage{Profile: &plugin.AuthorProfile{URL: url, Name: home.Remarks}, Cards: []plugin.CatalogCard{card, cover}}, nil
	}}
	m.DesktopView = ""
	a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		f.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return f, nil
	})
	t.Cleanup(a.pluginsClose)
	a.switchMode(pluginMode(xhsPluginID))
	p := a.activePlugin()
	env.wait(t, "native discovery", func() bool { return p.homeLoaded && tt.HasText(home.Title) })
	if tt.HasText(first.Title) || tt.HasText(second.Title) {
		t.Fatal("profile-only notes appeared in discovery")
	}
	if err := a.xhsPersonal(p).ToggleFollow(home); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关注"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "followed author's public note outside discovery", func() bool { return tt.HasText(first.Title) })
	if err := tt.Click("查看封面 " + cover.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pg := p.top()
	if pg == nil || pg.kind != pluginPageXHSCover || len(pg.photos) != 1 || pg.photos[0] != cover.PosterURL || !tt.HasText("此主页仅提供封面预览。") ||
		p.player != nil || tt.HasText("收藏笔记") || tt.HasText("关注作者") {
		t.Fatalf("cover-only post did not open its native preview: %q", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.root != pluginRootXHSFollowing || p.top() != nil || !tt.HasText(first.Title) {
		t.Fatal("back from a cover did not restore followed authors' notes")
	}
	if err := tt.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "new author post after refreshing", func() bool { return tt.HasText(second.Title) && !tt.HasText(first.Title) })
	if err := tt.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "retain previous posts when a profile is unavailable", func() bool {
		return tt.HasText("部分作者的公开笔记暂未更新") && tt.HasText(second.Title)
	})
}

func (f *xhsFixturePlugin) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	if len(f.cards) == 0 {
		return plugin.HomeFeed{}, nil
	}
	return plugin.HomeFeed{Sections: []plugin.FeedSection{{ID: "discover", Title: "发现", Cards: f.cards}}}, nil
}

func (f *xhsFixturePlugin) Detail(ctx context.Context, id string) (plugin.WorkDetail, error) {
	for _, card := range f.cards {
		if card.ID == id {
			return plugin.WorkDetail{Card: card}, nil
		}
	}
	return f.fakeDPPlugin.Detail(ctx, id)
}

func TestXHSMarketNativeNavigationAndUninstall(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	var opened string
	a.openExternalURL = func(raw string) error { opened = raw; return nil }
	a.loadSettings(filepath.Join(t.TempDir(), "settings.json"))
	t.Cleanup(a.pluginsClose)
	reg := a.ensurePluginRegistry()
	if _, ok := reg.Manifest(xhsPluginID); ok {
		t.Fatal("RedNote was preinstalled")
	}
	find := func(it plugin.MarketItem) bool { return it.ID == xhsPluginID }
	items := a.mergedMarketItems(nil)
	i := slices.IndexFunc(items, find)
	if i < 0 {
		t.Fatal("RedNote missing from desktop market")
	}
	a.pullAndInstallMarketItem(items[i])
	tt := newTester(a)
	waitPluginCond(t, a, tt, "RedNote install", func() bool { _, ok := reg.Manifest(xhsPluginID); return ok })
	m, _ := reg.Manifest(xhsPluginID)
	for _, capability := range []string{plugin.CapHome, plugin.CapCatalog, plugin.CapSearch, plugin.CapDetail} {
		if !m.HasCapability(capability) {
			t.Fatalf("missing native capability %q", capability)
		}
	}
	fixture := &xhsFixturePlugin{}
	m.DesktopView = ""
	reg.RegisterCustom(m, func(manifest plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fixture.BaseInstance = plugin.BaseInstance{M: manifest, Hist: hist}
		return fixture, nil
	})

	xhsMode := pluginMode(xhsPluginID)
	group, ok := a.visibleModeGroupOf(xhsMode)
	if !ok || group.id != modeGroupShort || !slices.Contains(group.modes, modeDouyin) || !slices.Contains(group.modes, modeTikTok) {
		t.Fatalf("expected RedNote in the Douyin/TikTok group: %+v", group)
	}
	videoGroup, ok := a.visibleModeGroupOf(modeBili)
	if !ok || !slices.Contains(videoGroup.modes, modeYouTube) || slices.Contains(videoGroup.modes, xhsMode) {
		t.Fatalf("unexpected RedNote registration in video community: %+v", videoGroup)
	}
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	row, ok := tt.Find("切换到 MyDouyin")
	if !ok {
		t.Fatal("short video menu group missing")
	}
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if err := tt.Click("切换到 小红书"); err != nil {
		t.Fatalf("could not enter through the short video menu: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	p := a.activePlugin()
	if p == nil {
		t.Fatal("installed plugin could not open")
	}
	waitPluginCond(t, a, tt, "RedNote home", func() bool { return p.homeLoaded })
	history, found := tt.Find("历史")
	if !found {
		t.Fatal("missing shared history dock row")
	}
	for _, label := range []string{"发现", "关注", "视频", "我的"} {
		row, ok := tt.Find(label)
		if !ok || row.X != history.X || row.Y <= history.Y {
			t.Fatalf("dock row %q is not aligned with history: %+v; history %+v", label, row, history)
		}
	}
	if err := tt.Click("历史"); err != nil {
		t.Fatal(err)
	}
	if !a.hubUI.open || a.hubUI.mode != hubPanelHistory {
		t.Fatal("history row did not open the shared history panel")
	}
	a.hubUI.open = false
	tt.Frame()
	for _, tab := range []struct {
		label string
		root  pluginRootKind
	}{{"关注", pluginRootXHSFollowing}, {"视频", pluginRootXHSVideos}, {"我的", pluginRootXHSMine}, {"发现", pluginRootHome}} {
		label := tab.label
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.root != tab.root || p.top() != nil || opened != "" || tt.WebViewAt(630, 340) != nil {
			t.Fatalf("navigation %s left native plugin root", label)
		}
	}
	for _, label := range []string{"小红书官网", "创作中心", "打开小红书 App"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("unexpected website or app navigation %s", label)
		}
	}

	const share = "小樽 https://xhslink.com/o/example 复制后打开小红书"
	p.searchQuery = share
	if err := tt.Click("搜索按钮"); err != nil {
		t.Fatal(err)
	}
	waitPluginCond(t, a, tt, "RedNote search", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageSearch && top.search.loaded
	})
	if fixture.lastQuery != share || !tt.HasText("小樽游记") {
		t.Fatalf("share was not routed to the plugin search: %q, %q", fixture.lastQuery, tt.Texts())
	}
	if err := tt.Click("小樽游记"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("在运河边散步。") || p.player != nil || opened != "" {
		t.Fatalf("note did not open as a native detail card: %q", tt.Texts())
	}
	if _, ok := tt.Find("在小红书打开原文"); ok {
		t.Fatal("article offers website navigation")
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if top := p.top(); top == nil || top.kind != pluginPageSearch {
		t.Fatal("back did not return to search results")
	}
	if err := tt.Click("发现"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.top() != nil || p.root != pluginRootHome {
		t.Fatal("discovery did not restore the plugin home")
	}
	a.uninstallPlugin(xhsPluginID)
	if _, ok := reg.Manifest(xhsPluginID); ok || a.plugins[xhsPluginID] != nil || a.mode == pluginMode(xhsPluginID) {
		t.Fatal("uninstall did not remove the plugin")
	}
}

func TestXHSGalleryOpensNotesAndSwipesOnlyVideos(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	bundle, ok := plugin.BuiltinBundle(xhsPluginID)
	if !ok {
		t.Fatal("missing RedNote bundle")
	}
	m, err := a.applyInstalledBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &xhsFixturePlugin{cards: []plugin.CatalogCard{
		{ID: "walk", Title: "港口漫步", ContentKind: "video", Playable: true},
		{ID: "photo", Title: "运河边", ContentKind: "note", Description: "散步的路线和街景。"},
		{ID: "harbor", Title: "港口夜景", ContentKind: "video", Playable: true},
	}}
	// Extend the gallery past the first viewport to test returning to its actual scroll position.
	for i := 0; i < 14; i++ {
		id := fmt.Sprintf("street-%d", i)
		fixture.cards = append(fixture.cards, plugin.CatalogCard{ID: id, Title: id, ContentKind: "note"})
	}
	m.DesktopView = ""
	a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fixture.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fixture, nil
	})
	t.Cleanup(a.pluginsClose)
	a.switchMode(pluginMode(xhsPluginID))
	p := a.activePlugin()
	inline := func(id string) {
		t.Helper()
		env.wait(t, "inline video "+id, func() bool {
			return p.player != nil && p.player.card.ID == id && p.player.pl.vp != nil
		})
		if a.pip != nil || a.splitWin != nil || a.split.on {
			t.Fatalf("video %s opened a separate pane", id)
		}
	}
	env.wait(t, "mixed discovery gallery", func() bool {
		return p.homeLoaded && tt.HasText("港口漫步") && tt.HasText("运河边") && tt.HasText("港口夜景")
	})
	if p.player != nil || p.top() != nil || env.lastStreamURL() != "" {
		t.Fatal("discovery started playback before a card was selected")
	}
	tt.Scroll(670, 325, 0, 82)
	tt.Frame()
	offset := p.homeScroll.Y
	if offset < 1 {
		t.Fatal("fixture gallery did not scroll")
	}
	if err := tt.Click("运河边"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("散步的路线和街景。") || p.player != nil || p.top() == nil || p.top().kind != pluginPageNote {
		t.Fatalf("photo did not open inline article: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if p.player != nil || !tt.HasText("散步的路线和街景。") {
		t.Fatal("reading photo advanced to another item")
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if math.Abs(float64(p.homeScroll.Y-offset)) > 1 {
		t.Fatalf("back from photo lost gallery position: %v -> %v", offset, p.homeScroll.Y)
	}
	if err := tt.Click("港口漫步"); err != nil {
		t.Fatal(err)
	}
	inline("walk")
	tt.Wheel(620, 320, 0, 100)
	inline("harbor")
	tt.Key(0, ui.KeyUp)
	inline("walk")
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.top() != nil || p.player != nil || !tt.HasText("港口夜景") || math.Abs(float64(p.homeScroll.Y-offset)) > 1 {
		t.Fatal("back from video did not restore the mixed gallery and original scroll")
	}
	if err := tt.Click("视频"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("港口漫步") || !tt.HasText("港口夜景") || tt.HasText("运河边") {
		t.Fatalf("视频 tab must show only videos: %q", tt.Texts())
	}
	if err := tt.Click("港口夜景"); err != nil {
		t.Fatal(err)
	}
	inline("harbor")
	tt.Key(0, ui.KeyUp)
	inline("walk")
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.player != nil || p.top() != nil || !tt.HasText("港口夜景") || tt.HasText("运河边") {
		t.Fatal("back did not restore videos-only page")
	}

}

func TestXHSPersonalActionsPersistAcrossRestarts(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "settings.json")
	const authorURL = "https://www.rednote.com/zh/user/profile/507f191e810c19729de860ea"
	note := plugin.CatalogCard{ID: "https://www.rednote.com/zh/discovery/item/507f1f77bcf86cd799439011", AuthorURL: authorURL, Title: "雨后码头", Description: "散步回家的路上。", Remarks: "港口摄影师", ContentKind: "note"}
	missing := plugin.CatalogCard{ID: "https://www.rednote.com/zh/discovery/item/507f1f77bcf86cd799439022", Title: "无作者资料的笔记", Description: "没有公开的作者链接。", Remarks: note.Remarks, ContentKind: "note"}
	launch := func() (*app, *ui.Tester, *pluginApp) {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64), settingsFile: settings})
		a.loadSettings(settings)
		a.openExternalURL = func(url string) error { t.Fatalf("unexpected external navigation: %q", url); return nil }
		reg := a.ensurePluginRegistry()
		m, ok := reg.Manifest(xhsPluginID)
		if !ok {
			b, ok := plugin.BuiltinBundle(xhsPluginID)
			if !ok {
				t.Fatal("RedNote missing from market")
			}
			var err error
			m, err = a.applyInstalledBundle(b)
			if err != nil {
				t.Fatal(err)
			}
		}
		m.DesktopView = ""
		reg.RegisterCustom(m, func(manifest plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
			f := &xhsFixturePlugin{cards: []plugin.CatalogCard{note, missing}}
			f.BaseInstance = plugin.BaseInstance{M: manifest, Hist: hist}
			return f, nil
		})
		a.switchMode(pluginMode(xhsPluginID))
		p := a.ensureActivePlugin()
		tt := newTester(a)
		waitPluginCond(t, a, tt, "discovery before personal actions", func() bool { return p.homeLoaded })
		return a, tt, p
	}
	a, tt, p := launch()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v; %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	click(missing.Title)
	if _, ok := tt.Find("关注作者"); ok {
		_ = tt.Click("关注作者")
		tt.Frame()
	}
	if len(a.xhsPersonal(p).Following()) != 0 {
		t.Fatal("a display name alone must not identify an account to follow")
	}
	click("返回")
	click(note.Title)
	click("关注作者")
	click("收藏笔记")
	if !tt.HasText("已关注") || !tt.HasText("已收藏") {
		t.Fatalf("actions did not update native controls: %q", tt.Texts())
	}
	click("查看作者")
	waitPluginCond(t, a, tt, "public author profile", func() bool { return tt.HasText("港口摄影日记") && tt.HasText(note.Title) })
	click("返回")
	if p.top() == nil || !tt.HasText(note.Description) {
		t.Fatal("back from author did not return to native note")
	}
	a.pluginsClose()

	a, tt, p = launch()
	click("关注")
	if !tt.HasText(note.Remarks) {
		t.Fatalf("followed author missing after restart: %q", tt.Texts())
	}
	click(note.Remarks)
	waitPluginCond(t, a, tt, "author from following", func() bool { return tt.HasText("港口摄影日记") })
	click("我的")
	if !tt.HasText(note.Title) || tt.HasText(missing.Title) {
		t.Fatalf("saved native note missing after restart: %q", tt.Texts())
	}
	click("关联公开主页")
	click("公开主页链接")
	tt.Type("https://www.rednote.com/zh/user/profile/507f191e810c19729de860ef")
	click("确认关联")
	waitPluginCond(t, a, tt, "unavailable profile", func() bool { return p.top() != nil && p.top().profile != nil && p.top().profile.err != "" })
	if a.xhsPersonal(p).ProfileURL() != "" {
		t.Fatal("a profile lookup failure changed the saved link")
	}
	click("返回")
	click("公开主页链接")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(authorURL)
	click("确认关联")
	waitPluginCond(t, a, tt, "linked public profile", func() bool { return tt.HasText("港口摄影日记") })
	click("返回")
	click(note.Title)
	click("已关注")
	click("已收藏")
	a.pluginsClose()

	a, tt, p = launch()
	t.Cleanup(a.pluginsClose)
	click("关注")
	if tt.HasText(note.Remarks) {
		t.Fatal("unfollowed author reappeared on restart")
	}
	click("我的")
	if tt.HasText(note.Title) {
		t.Fatal("unsaved note reappeared on restart")
	}
	if _, ok := tt.Find("查看关联主页"); !ok {
		t.Fatal("linked public profile missing after restart")
	}
	click("解除关联")
	if _, ok := tt.Find("关联公开主页"); !ok {
		t.Fatal("unlink did not restore the profile-link action")
	}
	click("已导入")
	waitPluginCond(t, a, tt, "imported collection", func() bool { return tt.HasText(missing.Title) })
}
