package app

import (
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

const xhsWebMinWidth = 540 // fits the shared toolbar and two narrow note columns

// Older plugin packages keep their own native library and reader.
func (p *pluginApp) xhsWebEnabled() bool {
	return p != nil && p.id == xhsPluginID && (p.manifest.DesktopView == "official_web" || p.xhsNativeDiscoveryEnabled())
}

func (p *pluginApp) xhsNativeDiscoveryEnabled() bool {
	return p != nil && p.id == xhsPluginID && (p.manifest.DesktopView == "native_discovery" || p.xhsNativeSocial())
}

func (p *pluginApp) xhsNativeSocial() bool {
	return p != nil && p.id == xhsPluginID && p.manifest.DesktopView == "native_social"
}

func xhsRootAction(root pluginRootKind) string {
	switch root {
	case pluginRootXHSFollowing:
		return "following"
	case pluginRootXHSVideos:
		return "video"
	case pluginRootXHSMine:
		return "me"
	default:
		return "discover"
	}
}

func (a *app) xhsBrowserBar(c *ui.Context, p *pluginApp) {
	w, _ := a.roomSize(c)
	compact := w < 660
	ui.Row(c.Key("xhs-web-header")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		if compact {
			ui.Row(c.Key("xhs-web-brand")).Width(112).Clip().AlignItems(ui.Center).Children(func() { a.brandSwitcherWithSiblings(c, false) })
		} else {
			a.topLeft(c, "xhs-web-brand", func() { a.brandSwitcherWithSiblings(c, false) })
		}
		if iconButton(c.Key("xhs-web-back"), iconBack, 17, pal.muted, "返回").Clicked() {
			a.xhsWebNavigate(p, "back")
		}
		if refreshIconButton(c.Key("xhs-web-refresh"), 16, pal.muted, "刷新").Clicked() {
			a.xhsWebNavigate(p, "refresh")
		}
		// In narrow windows the site displays its own hamburger menu.
		if !p.xhsNativeSocial() && !compact && iconButton(c.Key("xhs-web-menu"), iconSidebar, 16, pal.muted, "网站菜单").Clicked() {
			a.xhsWebNavigate(p, "menu")
		}
	})
}

func (a *app) xhsRecordWebNote(p *pluginApp, href, title string) {
	if !p.xhsWebEnabled() || !xhsSiteURL(href) {
		return
	}
	u, err := url.Parse(href)
	if err != nil || xhsNotePath.FindStringSubmatch(u.EscapedPath()) == nil {
		return
	}
	u.RawQuery, u.Fragment, u.ForceQuery = "", "", false
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	link := u.String()
	if p.hist != nil {
		p.hist.Put(plugin.HistoryEntry{VariantID: link, Title: title, ContentKind: "note"})
	}
	a.recordItem(hub.Item{Source: p.hubSource(), ID: link, Title: title})
}
