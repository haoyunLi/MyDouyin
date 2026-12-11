package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// A fresh downward pull at the top refreshes once. Momentum and sideways
// gestures still belong to MyGo's scroll container.
type xhsFeedPull struct {
	last               time.Time
	distance           float32
	fired              bool
	tracking, consumed bool
	startX, startY     float32
}

func (g *xhsFeedPull) handler(scroll *ui.ScrollState, refresh func()) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.Momentum || ev.Mods != 0 {
			return false
		}
		now := ev.Time
		if now.IsZero() {
			now = time.Now()
		}
		if now.Sub(g.last) > 260*time.Millisecond || ev.DY >= 0 || scroll.Y > 1 {
			g.distance, g.fired = 0, false
		}
		g.last = now
		if scroll.Y > 1 || ev.DY >= 0 || -ev.DY <= max(ev.DX, -ev.DX) {
			return false
		}
		g.distance -= ev.DY
		if !g.fired && g.distance >= xhsPullThreshold {
			g.fired = true
			refresh()
			return true
		}
		return g.fired
	}
}

const xhsPullThreshold = 56

// Observe the whole pane so a press on a card or on the pinned channel strip
// still reaches the refresh gesture. An ordinary click stays with its child.
func (g *xhsFeedPull) bind(pane ui.Element, scroll *ui.ScrollState, refresh func()) {
	pane.HandleInput(g.handler(scroll, refresh)).ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			g.tracking = ev.Button == 0 && ev.Mods == 0 && scroll.Y <= 1
			g.consumed = false
			g.startX, g.startY = ev.X, ev.Y
		case ui.InputPointerUp:
			dx, dy := ev.X-g.startX, ev.Y-g.startY
			pulled := g.tracking && !ev.Canceled && ev.Button == 0 && scroll.Y <= 1 && dy >= xhsPullThreshold && dy > max(dx, -dx)
			g.tracking = false
			if pulled {
				refresh()
				g.consumed = true
			}
		}
	})
	if g.tracking {
		if _, _, over := pane.PointerPosition(); !over {
			g.tracking = false
		}
	}
}

func (g *xhsFeedPull) feedback(c *ui.Context, pane ui.Element, refreshing bool) {
	label := ""
	if refreshing {
		label = "正在刷新…"
	} else if g.tracking {
		x, y, over := pane.PointerPosition()
		dx, dy := x-g.startX, y-g.startY
		if over && dy > 12 && dy > max(dx, -dx) {
			label = "下拉刷新"
			if dy >= xhsPullThreshold {
				label = "松开刷新"
			}
		}
	}
	if label != "" {
		ui.Row(c.Key("xhs-feed-refresh-status")).Absolute().Top(4).Left(0).Right(0).ZIndex(2).Height(24).Center().IgnoreInput(true).Children(func() {
			ui.Row(c).Height(24).PaddingX(10).Center().Radius(12).Background(pal.pillHoverBg).Border(1, pal.pillBorder).Children(func() {
				ui.Text(c, tl(label)).FontSize(12).TextColor(pal.strong)
			})
		})
	}
}

var xhsChineseTabs = map[string]string{
	"for you": "推荐", "following": "关注", "fashion": "穿搭", "food": "美食", "beauty": "彩妆", "tv & movies": "影视", "career": "职场", "love & life": "情感", "travel": "旅行", "gaming": "游戏", "sports": "运动", "fitness": "健身", "photography": "摄影", "art": "艺术", "pets": "宠物", "home": "家居", "music": "音乐", "videos": "视频", "video": "视频", "posts": "笔记", "notes": "笔记", "saved": "收藏", "collections": "收藏", "liked": "赞过", "likes": "赞过", "boards": "专辑",
}

func xhsTabCaption(label string) string {
	if !uiEnglish.Load() {
		if zh := xhsChineseTabs[strings.ToLower(strings.TrimSpace(label))]; zh != "" {
			return zh
		}
	}
	return label
}

// Keep the search and channel strip outside the masonry scroll so returning
// from a note restores a position in the same channel.
func (a *app) xhsDiscoveryView(c *ui.Context, p *pluginApp) {
	d := &p.xhsDiscovery
	w, h := a.roomSize(c)
	inset := pluginPageInset(w)
	pane := ui.Column(c.Key("xhs-native-discovery")).Grow(1).MinHeight(0)
	d.pull.bind(pane, &d.scroll, func() {
		if !d.replacing {
			a.xhsStartDiscovery(p, true)
		}
	})
	pane.Children(func() {
		a.xhsDiscoveryViewport(c, p)
		ui.Row(c.Key("xhs-native-discovery-tools")).Padding(4, inset+barGutter, 6, inset).Gap(10).AlignItems(ui.Center).Children(func() {
			if w >= 820 {
				ui.Text(c, tl("发现")).FontSize(20).FontWeight(700).TextColor(pal.strong)
			}
			field := ui.Row(c.Key("xhs-discovery-search-field")).Grow(1).MinWidth(0).Height(34).Radius(16).PaddingX(10).Gap(6).AlignItems(ui.Center)
			field.Background(pal.searchTint).Border(1, onOff(c.Focused(p.searchBox), pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.Icon(c, iconSearch).Size(14, 14).TextColor(pal.muted)
				in := ui.TextInputBase(c.Key("xhs-discovery-search"), &p.searchQuery).Bind(&p.searchBox).Grow(1).MinWidth(0).FontSize(13).Placeholder(tl("搜索小红书或粘贴分享链接")).Label(tl("搜索小红书"))
				submit := in.Submitted()
				if strings.TrimSpace(p.searchQuery) != "" {
					submit = ui.ButtonBase(c.Key("xhs-discovery-submit")).Height(26).PaddingX(8).Center().Radius(12).Label(tl("搜索")).Children(func() { ui.Text(c, tl("搜索")).FontSize(12.5).TextColor(pal.accent) }).Clicked() || submit
				}
				if submit {
					a.xhsWebSearch(p, p.searchQuery)
				}
			})
			if !p.xhsNativeSocial() {
				web := ui.ButtonBase(c.Key("xhs-discovery-web")).Height(30).PaddingX(10).Center().Radius(15).FocusRing(false).Label(tl("打开发现网页版"))
				web.Background(onOff(web.Hovered(), pal.pillHoverBg, pal.pillBg)).Children(func() { ui.Text(c, tl("网页版")).FontSize(12.5).TextColor(pal.text) })
				if web.Clicked() {
					a.xhsShowWebDiscovery(p)
				}
			}
		})
		if len(d.channels) > 0 {
			ui.ScrollHorizontal(c.Key("xhs-discovery-channels")).Height(35+barGutter).Padding(0, inset, barGutter, inset).Gap(5).AlignItems(ui.Center).Children(func() {
				for _, ch := range d.channels {
					label := xhsTabCaption(ch.Label)
					if a.pluginPill(c, "xhs-channel:"+ch.Label, label, ch.Selected) && !ch.Selected && !d.pull.consumed {
						a.xhsSelectDiscoveryChannel(p, ch.Label)
					}
				}
			})
		}
		ui.Scroll(c.Key("xhs-native-discovery-feed")).Grow(1).MinHeight(0).Padding(7, inset+barGutter, 24, inset).Gap(12).TrackScroll(&d.scroll).Children(func() {
			d.pull.feedback(c, pane, d.replacing && len(d.cards) > 0)
			if len(d.cards) > 0 {
				a.xhsGallery(c, p, "xhs-discover", d.cards)
			}
			var msg string
			switch d.status {
			case "signin":
				msg = tl("登录小红书后查看发现页")
			case "blocked":
				msg = tl("请在网页版完成小红书验证")
			case "empty":
				msg = tl("这个频道暂时没有笔记")
			case "unavailable":
				msg = tl("发现页暂时无法加载")
			}
			if d.loading && len(d.cards) == 0 {
				msg = tl("正在加载笔记…")
			}
			if msg != "" {
				ui.Text(c, rawStr(msg)).FontSize(13).TextColor(pal.muted)
			}
			if d.status == "signin" && ui.Button(c.Key("xhs-discovery-signin"), tl("登录小红书")).Clicked() {
				a.xhsWebNavigate(p, "login")
			}
			if d.status == "unavailable" && !d.loading && ui.Button(c.Key("xhs-discovery-retry"), tl("重试")).Clicked() {
				if len(d.cards) == 0 || !d.hasMore {
					a.xhsStartDiscovery(p, true)
				} else {
					a.xhsMoreDiscovery(p)
				}
			}
			if d.status != "unavailable" && len(d.cards) > 0 {
				a.pluginLoadMoreBtn(c, "xhs-discover-more", d.loading, d.hasMore, func() { a.xhsMoreDiscovery(p) })
			}
		})
	})
	if d.open && !d.loading && d.hasMore && d.status == "ready" && d.scroll.Y > 0 && d.scroll.MaxY > 0 && d.scroll.MaxY-d.scroll.Y < h*1.8 {
		a.xhsMoreDiscovery(p)
	}
}

func (a *app) xhsShowWebDiscovery(p *pluginApp) {
	a.xhsLeaveDiscovery(p)
	p.xhsDiscovery.webOnly = true
	p.xhsAccountFeed.clear()
	// A first-party page is the comparison view for this experiment.
	home := xhsFollowHome(p.xhsWeb.account.SelfURL)
	a.xhsLoadOfficialLink(p, home)
	xhsWebSelect(p, "discover")
}
