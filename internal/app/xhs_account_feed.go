package app

import (
	"context"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The source and posts are scoped to one visit in the existing website session.
// Only the app's own UI loop reads or changes this state.
type xhsAccountFeed struct {
	sources                          []*mygo.WebView
	open                             bool
	warmOwner                        string
	started                          time.Time
	pull                             xhsFeedPull
	feedURL, noteURL, selfID, status string
	authors, cards                   []plugin.CatalogCard
	posts, previews                  map[string][]plugin.CatalogCard
	next                             int
	more                             []xhsAuthorPage
	partial, restricted              bool
	cancel                           context.CancelFunc
	scroll                           ui.ScrollState
}

type xhsAuthorPage struct {
	author plugin.CatalogCard
	page   int
}

func (f *xhsAccountFeed) clear() {
	if f.cancel != nil {
		f.cancel()
	}
	*f = xhsAccountFeed{}
}

func (f *xhsAccountFeed) hide() {
	if f.warmOwner == "" && f.cancel == nil {
		f.clear()
		return
	}
	f.open = false
}
func (f *xhsAccountFeed) reusable(who xhsWebAccount) bool {
	if f.cancel != nil && f.warmOwner == "" && who.Status != "guest" {
		return true
	}
	return who.Status == "signedin" && f.warmOwner != "" && f.warmOwner == xhsProfileID(who.SelfURL) && time.Since(f.started) < 2*time.Minute && (f.cancel != nil || f.status == "ready" || f.status == "feed" || f.status == "empty")
}
func (a *app) xhsWarmFollowing(p *pluginApp) {
	f := &p.xhsAccountFeed
	who := p.xhsWeb.account
	if a.win == nil || !p.xhsNativeSocial() || !p.xhsDiscovery.open || who.Status == "guest" || f.open || !f.started.IsZero() {
		return
	}
	a.xhsLoadSessionFollowing(p, false)
}
func (f *xhsAccountFeed) applySource(src xhsFollowSource) {
	f.status, f.selfID, f.partial = src.Status, xhsProfileID(src.SelfURL), src.Partial
	f.authors, f.cards, f.more, f.next = nil, nil, nil, 0
	f.restricted = false
	f.posts, f.previews = make(map[string][]plugin.CatalogCard), make(map[string][]plugin.CatalogCard)
	if f.status != "ready" {
		return
	}
	if f.selfID == "" || len(src.Authors) == 0 {
		f.status = "unavailable"
		return
	}
	seen := map[string]bool{f.selfID: true}
	for _, author := range src.Authors {
		id := xhsFollowID(author)
		if id != "" && !seen[id] {
			seen[id] = true
			f.authors = append(f.authors, author)
		}
	}
	if len(f.authors) == 0 {
		f.status = "unavailable"
	}
}

func (f *xhsAccountFeed) member(id string) bool {
	return id != "" && xhsCardIndex(f.authors, id, xhsFollowID) >= 0
}

func (f *xhsAccountFeed) applyPosts(author plugin.CatalogCard, page xhsFollowPostPage) {
	id := xhsFollowID(author)
	if f.selfID == "" || !f.member(id) {
		return
	}
	if page.Status == "signin" {
		f.clear()
		f.open, f.status = true, "signin"
		return
	}
	if page.SelfID != "" && page.SelfID != f.selfID {
		f.clear()
		f.open, f.status = true, "changed"
		return
	}
	if page.Status != "ok" && page.Status != "covers" && page.Status != "empty" {
		f.restricted = true
		return
	}
	for _, card := range page.Cards {
		if xhsCardIndex(f.posts[id], xhsFollowPostKey(card), xhsFollowPostKey) < 0 {
			f.posts[id] = append(f.posts[id], card)
		}
	}
	f.cards = xhsInterleaveFollowPosts(f.authors, f.posts)
	for _, card := range page.Previews {
		if card.ContentKind == "preview" && xhsFollowID(card) == id && card.PosterURL != "" && card.Title != "" {
			if xhsCardIndex(f.previews[id], xhsFollowPostKey(card), xhsFollowPostKey) < 0 {
				f.previews[id] = append(f.previews[id], card)
			}
		}
	}
}

func (a *app) xhsEnterAccountFeed(p *pluginApp) {
	if p.xhsNativeSocial() {
		p.xhsDiscovery.stop()
		p.xhsDiscovery.stopAccountProbe()
		p.xhsDiscovery.open = false
	}
	a.xhsWebSuspend(p)
	p.xhsWeb.cancelRequest()
	f := &p.xhsAccountFeed
	again := f.open
	xhsWebSelect(p, "following")
	if !again && f.reusable(p.xhsWeb.account) {
		f.open = true
		if f.status == "feed" && xhsFollowOrigin(f.feedURL) {
			f.open = false
			a.xhsLiveEnter(p, &xhsLivePage{kind: "following", link: f.feedURL, owner: f.selfID})
		}
		return
	}
	a.xhsLoadSessionFollowing(p, true)
}
func (a *app) xhsLoadSessionFollowing(p *pluginApp, show bool) {
	f := &p.xhsAccountFeed
	pull := f.pull
	f.clear()
	f.pull = pull
	f.open, f.status = show, "loading"
	f.warmOwner = xhsProfileID(p.xhsWeb.account.SelfURL)
	f.started = time.Now()
	if p.xhsNativeSocial() && p.xhsWeb.account.Status == "guest" {
		f.status = "signin"
		return
	}
	if a.win == nil {
		return
	}
	if p.xhsWeb.session == nil {
		p.xhsWeb.session = mygo.NewSession(xhsWebSessionName)
	}
	session := p.xhsWeb.session
	origin := p.xhsWeb.account.SelfURL
	if origin == "" && p.xhsWeb.view != nil {
		origin = p.xhsWeb.view.Page().URL()
	}
	verifiedProfile := ""
	if who := p.xhsWeb.account; who.Status == "signedin" && xhsProfileID(who.SelfURL) != "" && len(p.xhsDiscovery.channels) > 0 {
		verifiedProfile = who.SelfURL
		for _, ch := range p.xhsDiscovery.channels {
			if ch.Label == "关注" || ch.Label == "關注" || strings.EqualFold(ch.Label, "following") {
				verifiedProfile = ""
				break
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	go func() {
		src, err := a.xhsReadFollowSource(a.xhsFollowingViewportContext(ctx, p), session, origin, verifiedProfile)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			f.cancel = nil
			if err != nil && src.Status != "ready" {
				src.Status = "unavailable"
			}
			current := xhsProfileID(p.xhsWeb.account.SelfURL)
			source := xhsProfileID(src.SelfURL)
			if current != "" && source != "" && current != source || p.xhsWeb.account.Status == "guest" && source != "" {
				f.status = "changed"
				return
			}
			if source != "" {
				f.warmOwner = source
			}
			f.applySource(src)
			if f.selfID != "" {
				a.xhsWebAccountChanged(p, xhsWebAccount{Status: "signedin", SelfURL: src.SelfURL})
			} else if src.Status == "signin" && current == "" {
				a.xhsWebAccountChanged(p, xhsWebAccount{Status: "guest"})
			}
			if f.status == "feed" && f.selfID != "" && xhsFollowOrigin(src.FeedURL) {
				if p.xhsNativeSocial() {
					f.feedURL = src.FeedURL
					if !f.open {
						return
					}
					f.open = false
					a.xhsLiveEnter(p, &xhsLivePage{kind: "following", link: src.FeedURL, owner: f.selfID})
					return
				}
				f.open, f.feedURL = false, src.FeedURL
				a.xhsLoadOfficialLink(p, src.FeedURL)
				xhsWebSelect(p, "following")
			} else if f.status == "ready" {
				a.xhsMoreFollowPosts(p)
			}
		})
	}()
}

func (a *app) xhsMoreFollowPosts(p *pluginApp) {
	f := &p.xhsAccountFeed
	if a.win == nil || !f.open && f.warmOwner == "" || f.cancel != nil || f.next >= len(f.authors) && len(f.more) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	var batch []xhsAuthorPage
	for f.next < len(f.authors) && len(batch) < 4 {
		batch = append(batch, xhsAuthorPage{f.authors[f.next], 1})
		f.next++
	}
	n := min(4-len(batch), len(f.more))
	batch = append(batch, f.more[:n]...)
	f.more = f.more[n:]
	session := p.xhsWeb.session
	go func() {
		// Two profiles at a time, and only when this batch is requested.
		for i := 0; i < len(batch) && ctx.Err() == nil; i += 2 {
			type result struct {
				task xhsAuthorPage
				page xhsFollowPostPage
			}
			group := batch[i:min(i+2, len(batch))]
			done := make(chan result, len(group))
			for _, task := range group {
				go func() {
					page, err := a.xhsReadFollowPosts(a.xhsFollowingViewportContext(ctx, p), session, task.author, task.page, func(early xhsFollowPostPage) {
						a.post(func() {
							if ctx.Err() == nil && early.SelfID == f.selfID && f.member(xhsFollowID(task.author)) {
								f.applyPosts(task.author, early)
							}
						})
					})
					if err != nil {
						page.Status = "unavailable"
					}
					done <- result{task, page}
				}()
			}
			for range group {
				item := <-done
				a.post(func() {
					if ctx.Err() != nil {
						return
					}
					if item.page.Status == "signin" {
						a.xhsWebAccountChanged(p, xhsWebAccount{Status: "guest"})
						return
					}
					f.applyPosts(item.task.author, item.page)
					if f.status == "changed" {
						// The name belongs to the previous account. Resolve the new
						// name only from the new account's own verified navigation.
						p.xhsWeb.account = xhsWebAccount{}
						a.xhsWebSuspend(p)
						xhsWebSelect(p, "following")
					}
					if ctx.Err() == nil && item.page.HasMore {
						f.more = append(f.more, xhsAuthorPage{item.task.author, item.task.page + 1})
					}
				})
			}
		}
		a.post(func() {
			if ctx.Err() == nil {
				f.cancel = nil
				cancel()
			}
		})
	}()
}

func (a *app) xhsAccountFeedView(c *ui.Context, p *pluginApp) {
	f := &p.xhsAccountFeed
	w, h := a.roomSize(c)
	inset := pluginPageInset(w)
	pane := ui.Scroll(c.Key("xhs-account-following")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(14).TrackScroll(&f.scroll)
	f.pull.bind(pane, &f.scroll, func() {
		if f.status != "loading" {
			a.xhsEnterAccountFeed(p)
		}
	})
	pane.Children(func() {
		f.pull.feedback(c, pane, false)
		ui.Text(c, tl("关注动态")).FontSize(20).FontWeight(700).TextColor(pal.strong)
		var msg string
		switch f.status {
		case "loading":
			msg = tl("正在读取账号关注…")
		case "signin":
			msg = tl("登录小红书后查看关注动态")
		case "empty":
			msg = tl("这个账号还没有关注任何人")
		case "changed":
			msg = tl("账号已切换，请刷新关注动态")
		case "ready":
			if len(f.cards) == 0 && len(f.previews) == 0 {
				if f.cancel != nil {
					msg = tl("正在读取关注作者的笔记…")
				} else if !f.restricted {
					msg = tl("这些作者的主页暂未显示笔记")
				}
			}
		default:
			msg = tl("小红书网页暂未提供这个账号的关注列表")
		}
		if msg != "" {
			ui.Text(c, rawStr(msg)).FontSize(14).TextColor(pal.muted)
		}
		if f.status == "signin" {
			if ui.Button(c.Key("xhs-follow-signin"), tl("登录小红书")).Clicked() {
				a.xhsWebNavigate(p, "login")
			}
		} else if f.status == "changed" || f.status == "unavailable" {
			if ui.Button(c.Key("xhs-follow-retry"), tl("重试")).Clicked() {
				a.xhsEnterAccountFeed(p)
			}
		}
		if f.partial || f.restricted {
			ui.Text(c, tl("部分关注或笔记暂时无法读取")).FontSize(12).TextColor(pal.muted)
		}
		if len(f.cards) > 0 {
			a.xhsGallery(c, p, "xhs-account-notes", f.cards)
		}
		var covers []plugin.CatalogCard
		for _, author := range f.authors {
			covers = append(covers, f.previews[xhsFollowID(author)]...)
		}
		if len(covers) > 0 {
			ui.Text(c, tl("这些笔记需从作者主页打开")).FontSize(12.5).TextColor(pal.muted)
			a.xhsGallery(c, p, "xhs-account-covers", covers)
		}
		if f.status == "ready" {
			a.pluginLoadMoreBtn(c, "xhs-account-more", f.cancel != nil && len(f.cards)+len(covers) > 0, f.next < len(f.authors) || len(f.more) > 0, func() { a.xhsMoreFollowPosts(p) })
		}
	})
	if f.open && f.status == "ready" && f.cancel == nil && f.scroll.Y > 0 && f.scroll.MaxY-f.scroll.Y < h*1.5 {
		a.xhsMoreFollowPosts(p)
	}
}

func (a *app) xhsOpenFollowPost(p *pluginApp, card plugin.CatalogCard) {
	f := &p.xhsAccountFeed
	if !f.open || !f.member(xhsFollowID(card)) {
		return
	}
	link := xhsWebSharedLink(card.ID)
	cover := card.ContentKind == "preview" && card.ID == ""
	if cover {
		link = xhsWebSharedLink(card.AuthorURL)
	} else if !xhsWebNoteLink(link) {
		return
	}
	if link == "" {
		return
	}
	f.open, f.noteURL = false, link
	a.xhsLoadOfficialLink(p, link)
	if !cover || p.xhsWeb.view == nil {
		return
	}
	s := &p.xhsWeb
	view := s.view
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	s.cancel = cancel
	seq := s.request
	s.popupAction, s.popupUntil = "follow-cover", time.Now().Add(8*time.Second)
	go func() {
		script := xhsFollowCoverScript(card)
		result := ""
		for ctx.Err() == nil && (result == "" || result == "pending") {
			if xhsProfileID(view.Page().URL()) == xhsFollowID(card) {
				res, _ := view.Page().EvalContext(ctx, script)
				result, _ = res.(string)
			}
			if result == "" || result == "pending" {
				select {
				case <-ctx.Done():
				case <-time.After(250 * time.Millisecond):
				}
			}
		}
		a.post(func() {
			if s.request != seq {
				return
			}
			cancel()
			s.cancel = nil
			s.popupUntil = time.Now().Add(400 * time.Millisecond)
			if result != "clicked" && result != "gated" {
				a.toast = tl("请在作者主页中打开这篇笔记")
			}
		})
	}()
}

// Verify that the note still belongs to the same browsing session before
// showing cached relationships. A sign-out inside a post may precede a poll.
func (a *app) xhsReturnToFollowing(p *pluginApp) {
	s, f := &p.xhsWeb, &p.xhsAccountFeed
	restore := func() {
		a.xhsWebSuspend(p)
		f.open, f.noteURL = true, ""
		xhsWebSelect(p, "following")
	}
	if s.view == nil {
		restore()
		return
	}
	s.cancelRequest()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	s.cancel = cancel
	view, seq := s.view, s.request
	go func() {
		who, ok := xhsReadWebAccount(ctx, view)
		a.post(func() {
			if s.view != view || s.request != seq || s.suspended {
				cancel()
				return
			}
			cancel()
			s.cancel = nil
			if !ok {
				a.xhsEnterAccountFeed(p)
				return
			}
			a.xhsWebAccountChanged(p, who)
			if f.noteURL != "" {
				restore()
			}
		})
	}()
}

func xhsWebNoteLink(raw string) bool {
	key, _ := xhsWebRoute(raw)
	return strings.HasPrefix(key, "/")
}
