package app

import (
	"context"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const xhsWebHome = "https://www.rednote.com/zh"
const xhsWebSessionName = "plugin-xiaohongshu"

type xhsWebState struct {
	account                 xhsWebAccount
	view                    *mygo.WebView
	session                 *mygo.Session
	action                  string
	loading                 bool
	failed                  bool
	suspended               bool
	target                  string // an official destination selected before the view was mounted
	document                uint64
	readyNote, readyAccount string
	followNoteSeen          bool
	nativeCloseID           string
	closeBinding            string

	request     uint64
	cancel      context.CancelFunc
	popupAction string
	popupUntil  time.Time
	seenSite    bool

	observeCancel context.CancelFunc
	observed      string // a public card ID or known channel, never a sign-in URL

	dark, appliedDark           bool
	styleReady, styled, styling bool
	styleVersion                uint64
	styleAttempts               int
	styleWaiting                bool
}

func xhsWebURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"rednote.com", "xiaohongshu.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return host == "xhslink.com" || host == "xhslink.cn"
}

var xhsWebNotePath = regexp.MustCompile(`(?i)^/(?:[a-z]{2}(?:-[a-z]{2,4})?/)?(?:explore|search_result|discovery/item|user/profile/[a-f0-9]{24})/[a-f0-9]{24}/?$`)
var xhsWebShortPath = regexp.MustCompile(`^/(?:[a-zA-Z0-9_-]+/)?[a-zA-Z0-9_-]+/?$`)

// A pasted share message is a navigation only when it links to a known note,
// author or short-link path. Plain text is submitted through the site's search.
func xhsWebSharedLink(text string) string {
	for _, raw := range xhsSharedProfileURL.FindAllString(text, -1) {
		u, err := url.Parse(strings.TrimRight(raw, ".,!);]"))
		if err != nil || u.User != nil || u.Port() != "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		short := host == "xhslink.com" || host == "xhslink.cn"
		if short && u.Scheme == "http" {
			u.Scheme = "https"
		}
		if !xhsSiteURL(u.String()) {
			continue
		}
		if short && xhsWebShortPath.MatchString(u.EscapedPath()) || !short && (xhsWebNotePath.MatchString(u.EscapedPath()) || xhsProfileID(u.String()) != "") {
			return u.String()
		}
	}
	return ""
}

func (s *xhsWebState) cancelRequest() {
	s.request++
	s.popupAction = ""
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (a *app) xhsWebDestroy(p *pluginApp) {
	if p == nil {
		return
	}
	a.xhsCloseLive(p)
	a.xhsDestroyDiscovery(p)
	p.xhsAccountFeed.clear()
	s := &p.xhsWeb
	s.account = xhsWebAccount{}
	s.cancelRequest()
	s.stopObserving()
	if view := s.view; view != nil {
		s.view = nil
		view.Destroy()
	}
}

func (a *app) xhsWebSuspend(p *pluginApp) {
	if p == nil || p.xhsWeb.view == nil || p.xhsWeb.suspended {
		return
	}
	s := &p.xhsWeb
	s.cancelRequest()
	s.suspended = true
	s.stopObserving()
	page := s.view.Page()
	page.SetAudioMuted(true)
	// Detaching the surface preserves the site's scroll, history and form in
	// WebKit. Stop active media so switching modes also pauses video.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = page.EvalContext(ctx, `document.querySelectorAll("video,audio").forEach(media => media.pause())`)
	}()
}

func (a *app) xhsWebWake(p *pluginApp) {
	s := &p.xhsWeb
	if s.suspended && s.view != nil {
		s.suspended = false
		s.view.Page().SetAudioMuted(false)
		a.xhsWebObserve(p)
	}
}

func (a *app) xhsWebContent(c *ui.Context, p *pluginApp) {
	if p == nil || a.settingsOpen || a.brandMenuOpen || a.upd.dialogOpen || a.hubUI.open || a.dl.open || a.picViewer.open {
		return
	}
	s := &p.xhsWeb
	if s.dark != pal.dark {
		s.dark = pal.dark
		s.resetStyleAttempts()
	}
	if s.view == nil && a.win != nil && !s.failed {
		a.xhsWebMount(p)
	}
	a.xhsWebWake(p)
	a.xhsWebApplyStyle(p)
	if s.failed || s.view == nil && p.xhsDiscovery.note.card.ID == "" {
		a.pluginErrorBanner(c, "xhs-web-error", tl("小红书网页加载失败"), func() { a.xhsWebNavigate(p, "refresh") })
		return
	}
	ui.Box(c.Key("xhs-official-content")).FillWidth().Grow(1).MinWidth(0).MinHeight(0).Clip().Children(func() {
		preview := p.xhsDiscovery.note.card
		if s.view != nil {
			ui.WebView(c.Key("xhs-web-pane"), s.view).Absolute().Top(0).Left(0).Right(0).Bottom(0).IgnoreInput(preview.ID != "").AccessHidden(preview.ID != "")
		}
		if preview.ID != "" {
			a.xhsNotePreview(c, p, preview)
		}
	})
}

func (a *app) xhsWebMount(p *pluginApp) {
	s := &p.xhsWeb
	if s.session == nil {
		s.session = mygo.NewSession(xhsWebSessionName)
	}
	view, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", BackgroundColor: pal.bgHex, Page: mygo.PageOptions{
		Session: s.session, Untrusted: true, PreloadScript: xhsWebPreload, SwipeNavigation: true, PinchZoom: true,
	}})
	if err != nil {
		s.failed = true
		return
	}
	s.view = view
	s.styleReady, s.styled, s.styling = false, false, false
	s.resetStyleAttempts()
	page := view.Page()
	providerNotice := func(raw string) {
		u, err := url.Parse(raw)
		if err == nil && u.Scheme == "https" && (u.Hostname() == "accounts.google.com" || u.Hostname() == "appleid.apple.com" || u.Hostname() == "account.apple.com") {
			a.post(func() {
				if s.view == view && !s.suspended {
					a.toast = tl("请在小红书登录面板中选择手机号或扫码登录")
				}
			})
		}
	}
	page.OnWillNavigate(func(evt *mygo.NavigateEvent) {
		if evt.URL == "mydouyin://xhs-note-back" || evt.URL == "mydouyin://xhs-note-back/" {
			evt.PreventDefault()
			seq, marked := s.request, s.nativeCloseID
			actual := xhsSavedID(plugin.CatalogCard{ID: page.URL()})
			if marked != "" && marked == actual && s.view == view && !s.suspended {
				a.post(func() {
					if s.view == view && !s.suspended && s.request == seq && marked == s.nativeCloseID && a.xhsNativeNoteReturnID(p, page.URL()) == marked {
						s.nativeCloseID = ""
						if !a.xhsBackDiscovery(p) && p.xhsAccountFeed.noteURL != "" {
							a.xhsReturnToFollowing(p)
						}
					}
				})
			}
			return
		}
		if evt.URL != "about:blank" && !xhsWebURL(evt.URL) {
			evt.PreventDefault()
			providerNotice(evt.URL)
		}
	})
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if req.UserInitiated && !xhsWebURL(req.URL) {
			providerNotice(req.URL)
		}
		// A native dock button can invoke an official target=_blank link.
		// WebKit need not classify a click dispatched by that button as a gesture.
		dockPopup := time.Now().Before(s.popupUntil) && xhsWebDockPopup(s.popupAction, req.URL)
		if xhsWebURL(req.URL) && (req.UserInitiated || dockPopup) {
			a.post(func() {
				if s.view == view && !s.suspended {
					_ = page.LoadURL(req.URL)
				}
			})
		}
		return nil
	})
	onReady := func() {
		href := page.URL()
		a.post(func() {
			if s.view != view || s.suspended || !xhsWebURL(href) || page.URL() != href {
				return
			}
			s.loading, s.failed, s.styleReady = false, false, true
			a.xhsMarkNoteReturn(p, view, href)
			a.xhsWaitForNote(p, view, href)
			a.xhsWebApplyStyle(p)
			a.xhsBindDiscoveryVideo(p, href)
		})
	}
	page.OnDOMReady(onReady)
	page.OnDidFinishLoad(onReady)
	page.OnDidNavigate(func(href string) {
		a.post(func() {
			if s.view == view && !s.suspended && xhsWebURL(href) && page.URL() == href {
				s.document++
				s.readyNote, s.nativeCloseID, s.closeBinding = "", "", ""
				s.failed, s.seenSite, s.styleReady, s.styled = false, true, false, false
				s.resetStyleAttempts()
				a.xhsWebLocation(p, href)
			} else if s.view == view && s.seenSite && href == "about:blank" {
				// The blank page used to configure the WebView is not a back destination.
				_ = page.LoadURL(xhsWebHome)
			}
		})
	})
	page.OnPageTitleUpdated(func(evt *mygo.TitleEvent) {
		title, href := evt.Title, page.URL()
		if u, err := url.Parse(href); err == nil && xhsWebNotePath.MatchString(u.EscapedPath()) && xhsSiteURL(href) {
			a.post(func() {
				if s.view == view && !s.suspended && p.xhsDiscovery.note.card.ID == "" && page.URL() == href {
					a.xhsRecordWebNote(p, href, title)
				}
			})
		}
	})
	page.OnDidFailLoad(func(evt *mygo.LoadError) {
		if evt != nil && evt.Code != -999 && xhsWebURL(evt.URL) {
			req := s.request
			a.post(func() {
				if s.view == view && !s.suspended && s.request == req {
					if card := p.xhsDiscovery.note.card; card.ID != "" && !xhsSameFollowURL(card.ID, evt.URL) && page.URL() != evt.URL {
						return
					}
					s.failed, s.loading = true, false
				}
			})
		}
	})
	target := s.target
	if target == "" {
		target = xhsWebHome
	}
	s.target, s.loading, s.seenSite = "", true, false
	s.failed = page.LoadURL(target) != nil
	if s.action == "" {
		s.action = "discover"
	}
	a.xhsWebObserve(p)
}

func (a *app) xhsWebSearch(p *pluginApp, text string) {
	if p.xhsNativeSocial() {
		a.xhsLiveSearch(p, text)
		return
	}
	text = strings.TrimSpace(text)
	if p == nil || text == "" {
		return
	}
	if link := xhsWebSharedLink(text); link != "" {
		a.xhsLeaveDiscovery(p)
		p.xhsAccountFeed.clear()
		a.xhsLoadOfficialLink(p, link)
		return
	}
	if strings.Contains(text, "://") {
		a.toast = tl("请粘贴小红书笔记或作者主页链接")
		return
	}
	fromNative := p.xhsDiscovery.open
	a.xhsLeaveDiscovery(p)
	p.xhsAccountFeed.clear()
	a.xhsWebRunAction(p, "search", text, fromNative)
}

func (a *app) xhsLoadOfficialLink(p *pluginApp, link string) {
	s := &p.xhsWeb
	a.xhsWebWake(p)
	s.cancelRequest()
	s.action, s.failed = "search", false
	s.followNoteSeen = false
	s.nativeCloseID, s.closeBinding = "", ""
	if s.view == nil {
		s.target = link
		return
	}
	s.loading, s.failed = true, s.view.Page().LoadURL(link) != nil
}

func (a *app) xhsWebNavigate(p *pluginApp, action string) {
	if p == nil {
		return
	}
	if p.xhsNativeSocial() && a.xhsLiveNavigate(p, action) {
		return
	}
	s := &p.xhsWeb
	f := &p.xhsAccountFeed
	if p.xhsNativeDiscoveryEnabled() {
		d := &p.xhsDiscovery
		if action == "back" && (d.open || a.xhsBackDiscovery(p)) {
			return
		}
		if action == "discover" || action == "refresh" && d.open || action == "back" && f.open {
			f.clear()
			a.xhsStartDiscovery(p, action == "refresh")
			return
		}
		if action == "refresh" && d.note.card.ID != "" {
			a.xhsShowOfficialNote(p, d.note.card)
			return
		}
		if action != "refresh" && action != "back" {
			a.xhsLeaveDiscovery(p)
		}
	}
	if action == "following" || (action == "refresh" && f.open) {
		a.xhsEnterAccountFeed(p)
		return
	}
	if action == "back" && f.noteURL != "" {
		a.xhsReturnToFollowing(p)
		return
	}
	if action == "back" && f.open {
		action = "discover"
	}
	if action != "refresh" {
		f.clear()
	}
	a.xhsWebWake(p)
	switch action {
	case "refresh":
		s.cancelRequest()
		if s.view == nil {
			s.failed = false
			return
		}
		s.failed, s.loading = false, true
		if !xhsWebURL(s.view.Page().URL()) {
			s.failed = s.view.Page().LoadURL(xhsWebHome) != nil
		} else {
			s.view.Page().Reload()
		}
	case "discover", "following", "video", "me", "login", "menu", "back", "notifications", "publish":
		a.xhsWebRunAction(p, action, "")
	}
}

// Some controls only appear after hydration or an intermediate site
// navigation. The bridge reports pending in those cases; an accepted
// action and user-generated official requests are never replayed.
func (a *app) xhsWebRunAction(p *pluginApp, action, query string, startAtHome ...bool) {
	a.xhsWebWake(p)
	s := &p.xhsWeb
	s.cancelRequest()
	if s.view == nil && a.win != nil {
		a.xhsWebMount(p)
	}
	if s.view == nil {
		return
	}
	view, seq := s.view, s.request
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	s.cancel = cancel
	s.popupAction, s.popupUntil = action, time.Now().Add(9*time.Second)
	go func() {
		defer cancel()
		page := view.Page()
		script := xhsWebActionScript(action, query)
		result := "pending"
		fallback, waitingHome := false, false
		if action == "login" && xhsWebNeedsLoginHome(page.URL()) || len(startAtHome) > 0 && startAtHome[0] {
			fallback = true
			waitingHome = a.xhsWebReturnToHome(ctx, p, view, seq)
			if !waitingHome {
				result = "unavailable"
			}
		}
		for ctx.Err() == nil && result == "pending" {
			href := page.URL()
			if waitingHome {
				_, route := xhsWebRoute(href)
				waitingHome = route != "discover"
			}
			if !waitingHome && xhsWebURL(href) {
				if v, err := page.EvalContext(ctx, script); err == nil {
					result, _ = v.(string)
				}
			}
			// The official guest video channel can report a server error even
			// while its public home has playable video cards. On an explicit
			// retry the bridge may request that public view once. It never
			// requests this fallback from a login or verification gate.
			if result == "videoFallback" && action == "video" && !fallback && ctx.Err() == nil {
				fallback = true
				if a.xhsWebReturnToHome(ctx, p, view, seq) {
					script, result, waitingHome = xhsWebActionScript("public-video", ""), "pending", true
				}
			} else if result == "homeLogin" && action == "login" && !fallback {
				fallback = true
				if a.xhsWebReturnToHome(ctx, p, view, seq) {
					result, waitingHome = "pending", true
				}
			}
			if result == "pending" {
				select {
				case <-ctx.Done():
				case <-time.After(250 * time.Millisecond):
				}
			}
		}
		a.post(func() {
			if s.view != view || s.request != seq || s.suspended {
				return
			}
			s.cancel = nil
			s.popupUntil = time.Now().Add(350 * time.Millisecond)
			if result == "ok" {
				if action == "back" {
					_, current := xhsWebRoute(page.URL())
					xhsWebSelect(p, current)
				} else {
					xhsWebSelect(p, action)
				}
				return
			}
			switch action {
			case "back":
				if page.CanGoBack() {
					page.GoBack()
				}
			case "discover":
				s.failed = page.LoadURL(xhsWebHome) != nil
			default:
				a.toast = tl("当前页面暂未提供此入口")
			}
		})
	}()
}

// In-app dock commands may follow only the same first-party link that their
// official control opens. Directly clicked website links use WebKit's gesture.
func xhsWebDockPopup(action, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !xhsWebURL(raw) {
		return false
	}
	site := xhsSiteURL(raw)
	switch action {
	case "publish":
		return u.Hostname() == "creator.rednote.com" || u.Hostname() == "creator.xiaohongshu.com"
	case "me", "following":
		return xhsProfileID(raw) != "" || site && strings.Contains(u.Path, "/website-login/")
	case "login":
		return site && strings.Contains(u.Path, "/website-login/")
	case "video", "follow-cover":
		return site && xhsWebNotePath.MatchString(u.EscapedPath())
	case "notifications":
		return site && strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/notification")
	}
	return false
}

// A new document can receive its title before the URL event. Look only at
// an actual note path and its visible note title when this happens.
func (a *app) xhsWebRecordDocument(p *pluginApp, view *mygo.WebView, href string) {
	if view == nil {
		return
	}
	u, err := url.Parse(href)
	if err != nil || !xhsSiteURL(href) || !xhsWebNotePath.MatchString(u.EscapedPath()) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		value, _ := view.Page().EvalContext(ctx, `(() => {
			const title = document.querySelector('.note-container #detail-title,.note-detail-mask #detail-title');
			return title?.getClientRects().length ? title.textContent.trim() : '';
		})()`)
		title, _ := value.(string)
		if title != "" {
			a.post(func() {
				if p.xhsWeb.view == view && !p.xhsWeb.suspended && view.Page().URL() == href {
					a.xhsRecordWebNote(p, href, title)
				}
			})
		}
	}()
}

func (s *xhsWebState) stopObserving() {
	if s.observeCancel != nil {
		s.observeCancel()
		s.observeCancel = nil
	}
}

var xhsWebHomePath = regexp.MustCompile(`(?i)^/(?:[a-z]{2}(?:-[a-z]{2,4})?(?:/|$))?(?:explore/?)?$`)

func xhsWebRoute(raw string) (string, string) {
	u, err := url.Parse(raw)
	if err != nil || !xhsSiteURL(raw) {
		return "", ""
	}
	path := u.EscapedPath()
	if xhsWebNotePath.MatchString(path) {
		return path, ""
	}
	if !xhsWebHomePath.MatchString(path) {
		return "", ""
	}
	channel := u.Query().Get("channel_id")
	if channel == "homefeed.video_v3" {
		return "video", "video"
	}
	return "discover", "discover"
}

func xhsSameFollowURL(a, b string) bool {
	x, err := url.Parse(a)
	if err != nil || !xhsFollowOrigin(a) {
		return false
	}
	y, err := url.Parse(b)
	return err == nil && x.Host == y.Host && x.EscapedPath() == y.EscapedPath() && x.RawQuery == y.RawQuery
}

func xhsWebSelect(p *pluginApp, action string) {
	switch action {
	case "discover":
		p.root = pluginRootHome
	case "following":
		p.root = pluginRootXHSFollowing
	case "video":
		p.root = pluginRootXHSVideos
	case "me":
		p.root = pluginRootXHSMine
	case "search", "notifications", "publish":
	default:
		return
	}
	p.xhsWeb.action = action
}

func (a *app) xhsWebLocation(p *pluginApp, href string) {
	s := &p.xhsWeb
	key, action := xhsWebRoute(href)
	// Only a note actually observed in this pane can close back to the
	// originating list. Ignore the outgoing page's pending navigation.
	if d := &p.xhsDiscovery; d.noteURL != "" || d.returnFresh {
		if strings.HasPrefix(key, "/") && (d.returnFresh || xhsSavedID(plugin.CatalogCard{ID: href}) == xhsSavedID(plugin.CatalogCard{ID: d.noteURL})) {
			d.noteSeen = true
		}
		if d.noteSeen && (action == "discover" || action == "video") && a.xhsBackDiscovery(p) {
			return
		}
		if !d.noteSeen && d.note.card.ID != "" && key != "" {
			return
		}
	}
	if p.xhsDiscovery.open {
		return
	}
	if f := &p.xhsAccountFeed; f.noteURL != "" {
		originProfile := xhsProfileID(f.noteURL)
		if strings.HasPrefix(key, "/") && (originProfile != "" || xhsSavedID(plugin.CatalogCard{ID: href}) == xhsSavedID(plugin.CatalogCard{ID: f.noteURL})) {
			s.followNoteSeen = true
		}
		if s.followNoteSeen && (action == "discover" || action == "video" || originProfile != "" && originProfile == xhsProfileID(href)) {
			s.followNoteSeen = false
			a.xhsReturnToFollowing(p)
			return
		}
	}
	if p.xhsAccountFeed.status == "feed" && xhsSameFollowURL(href, p.xhsAccountFeed.feedURL) {
		key, action = "following", "following"
	}
	if key == s.observed {
		return
	}
	s.observed = key
	if s.cancel == nil && !p.xhsAccountFeed.open && p.xhsAccountFeed.noteURL == "" {
		xhsWebSelect(p, action)
	}
	if strings.HasPrefix(key, "/") {
		a.xhsMarkNoteReturn(p, s.view, href)
		a.xhsBindDiscoveryVideo(p, href)
		if p.xhsDiscovery.note.card.ID == "" {
			a.xhsWebRecordDocument(p, s.view, href)
		}
	}
}

// WebKit's commit callbacks don't report pushState. While an original note
// is on screen, closing its official overlay must promptly restore its host.
// Read the native URL independently of the slower account DOM check.
func (a *app) xhsWebObserve(p *pluginApp) {
	s, view, window := &p.xhsWeb, p.xhsWeb.view, a.win
	s.stopObserving()
	if view == nil || window == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.observeCancel = cancel
	fromNative := p.xhsDiscovery.noteURL != "" || p.xhsDiscovery.returnFresh || p.xhsAccountFeed.noteURL != ""
	routeChanged := make(chan struct{}, 1)
	go func() {
		interval := 900 * time.Millisecond
		if fromNative {
			interval = 120 * time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !fromNative && !window.IsFocused() {
					continue
				}
				raw := view.Page().URL()
				key, _ := xhsWebRoute(raw)
				if key == last {
					continue
				}
				last = key
				a.post(func() {
					if ctx.Err() == nil && s.view == view && !s.suspended {
						a.xhsWebLocation(p, raw)
					}
				})
				select {
				case routeChanged <- struct{}{}:
				default:
				}
			}
		}
	}()
	go func() {
		timer := time.NewTimer(700 * time.Millisecond)
		defer timer.Stop()
		var last xhsWebAccount
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			case <-routeChanged:
			}
			timer.Reset(3 * time.Second)
			if last.Status != "" && !window.IsFocused() {
				continue
			}
			href := view.Page().URL()
			if !xhsFollowOrigin(href) {
				continue
			}
			who, ok := xhsReadWebAccount(ctx, view)
			if !ok || who == last || view.Page().URL() != href {
				continue
			}
			last = who
			a.post(func() {
				if ctx.Err() == nil && s.view == view && !s.suspended {
					a.xhsWebAccountChanged(p, who)
				}
			})
		}
	}()
}

func (s *xhsWebState) resetStyleAttempts() {
	s.styleVersion++
	s.styleAttempts, s.styleWaiting = 0, false
}

func (a *app) xhsWebApplyStyle(p *pluginApp) {
	s := &p.xhsWeb
	if s.view == nil || s.suspended || !s.styleReady || s.styling || s.styleWaiting || s.styleAttempts >= 3 || s.styled && s.appliedDark == s.dark {
		return
	}
	if runtime.GOOS == "darwin" && s.styled {
		// The installed listener handles this change without a bridge call or a
		// second native render. A fresh document always installs its own listener.
		s.appliedDark = s.dark
		return
	}
	view, version, dark := s.view, s.styleVersion, s.dark
	script := xhsWebThemeScript(dark)
	if !s.styled {
		script = "(() => {const chrome = " + xhsWebChromeScript + "; return chrome === 'ok' ? " + script + " : chrome;})()"
	}
	s.styling = true
	s.styleAttempts++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		result, err := view.Page().EvalContext(ctx, script)
		a.post(func() {
			if s.view != view {
				return
			}
			s.styling = false
			if s.styleVersion != version {
				// Navigation or a theme switch won this race. Its own request
				// will apply the current palette against the new document.
				a.xhsWebApplyStyle(p)
				return
			}
			if result == "ok" && err == nil {
				s.styled, s.appliedDark = true, dark
				return
			}
			if result == "unavailable" {
				s.styleAttempts = 3 // other official origins own their own layout
				return
			}
			if s.styleAttempts < 3 {
				s.styleWaiting = true
				time.AfterFunc(time.Duration(s.styleAttempts)*350*time.Millisecond, func() {
					a.post(func() {
						if s.view == view && s.styleVersion == version {
							s.styleWaiting = false
							a.xhsWebApplyStyle(p)
						}
					})
				})
			}
		})
	}()
}

func xhsWebNeedsLoginHome(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !xhsWebURL(raw) {
		return false
	}
	return !xhsSiteURL(raw) || strings.Contains(u.Path, "/website-login/error")
}

// Schedule cross-document dock routing on the UI loop. A newer click or a
// mode switch cancels it before navigation, even if the preceding JS result
// has just reached the worker.
func (a *app) xhsWebReturnToHome(ctx context.Context, p *pluginApp, view *mygo.WebView, seq uint64) bool {
	result := make(chan bool, 1)
	a.post(func() {
		s := &p.xhsWeb
		result <- ctx.Err() == nil && !s.suspended && s.view == view && s.request == seq && view.Page().LoadURL(xhsFollowHome(p.xhsWeb.account.SelfURL, view.Page().URL())) == nil
	})
	select {
	case ok := <-result:
		return ok
	case <-ctx.Done():
		return false
	}
}
