package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed xhs_live_source.js
var xhsLiveSourceJS string

var xhsLiveSource = strings.TrimSpace(xhsLiveSourceJS) + ".bind(null," + xhsCoverResolver + ")"

// Keep the full width of tall 640 px covers when cropping them into a tile.
const xhsGalleryImageEdge = 2560

type xhsViewportContextKey struct{}

func (a *app) xhsFollowingViewportContext(ctx context.Context, p *pluginApp) context.Context {
	return context.WithValue(ctx, xhsViewportContextKey{}, func(v *mygo.WebView) func() {
		a.post(func() {
			if ctx.Err() == nil {
				p.xhsAccountFeed.sources = append(p.xhsAccountFeed.sources, v)
			}
		})
		return func() {
			a.post(func() {
				for i, s := range p.xhsAccountFeed.sources {
					if s == v {
						p.xhsAccountFeed.sources = append(p.xhsAccountFeed.sources[:i], p.xhsAccountFeed.sources[i+1:]...)
						break
					}
				}
			})
		}
	})
}

type xhsLiveComment struct {
	ID, Name, Body, URL, Avatar, Stamp string
	Reply                              bool
}

type xhsLiveSnapshot struct {
	AuthorAvatar                                                     string
	End                                                              bool
	CanMoreComments                                                  bool
	Users                                                            []struct{ Name, Avatar, URL string }
	Status, URL, Title, Description, Author, AuthorURL, Name, Avatar string
	Photos, Videos                                                   []string
	Comments                                                         []xhsLiveComment
	Cards                                                            []plugin.CatalogCard
	Tabs                                                             []xhsDiscoveryChannel
	CanLike, CanSave, CanFollow, CanComment, Liked, Saved, Followed  bool
	LikeCount, SaveCount                                             string
}
type xhsLivePage struct {
	displayScale                         float32
	kind, link, owner, query, draft      string
	card                                 plugin.CatalogCard
	borrowed                             bool
	paging, ended, pageRetry, queuedMore bool
	pull                                 xhsFeedPull
	resume                               time.Duration
	feed                                 *xhsFeed
	doc                                  xhsLiveSnapshot
	photo                                int
	scroll                               ui.ScrollState
	status                               string
	view                                 *mygo.WebView
	busy                                 bool
	cancel                               context.CancelFunc
	seq                                  uint64
}

// Keep only recently opened article text and photo URLs in this session.
type xhsRecentNote struct {
	id, account, title, description string
	photos                          []string
	seen                            time.Time
}
type xhsLiveClient struct {
	warmVideos     *xhsLivePage
	videoStarted   time.Time
	recent         []xhsRecentNote
	pages          []*xhsLivePage
	auth           bool
	identity       *mygo.WebView
	identityCancel context.CancelFunc
	identityID     string
}

func (l *xhsLiveClient) remember(card plugin.CatalogCard, s xhsLiveSnapshot, account string) {
	id := xhsSavedID(card)
	if account == "" || id == "" || s.Description == "" {
		return
	}
	item := xhsRecentNote{id: id, account: account, title: card.Title, description: s.Description, photos: append([]string(nil), s.Photos...), seen: time.Now()}
	next := []xhsRecentNote{item}
	for _, old := range l.recent {
		if old.id != id && old.account == account && time.Since(old.seen) < time.Minute && len(next) < 6 {
			next = append(next, old)
		}
	}
	l.recent = next
}
func (l *xhsLiveClient) restore(pg *xhsLivePage, account string) {
	for _, n := range l.recent {
		if n.account == account && n.id == xhsSavedID(pg.card) && time.Since(n.seen) < time.Minute {
			pg.card.Title = n.title
			pg.doc = xhsLiveSnapshot{Title: n.title, Description: n.description, Photos: n.photos}
			return
		}
	}
}
func (l *xhsLiveClient) top() *xhsLivePage {
	if len(l.pages) == 0 {
		return nil
	}
	return l.pages[len(l.pages)-1]
}
func (pg *xhsLivePage) stop() {
	pg.seq++
	pg.busy, pg.paging, pg.queuedMore = false, false, false
	if pg.cancel != nil {
		pg.cancel()
		pg.cancel = nil
	}
	if pg.view != nil {
		if pg.borrowed {
			if key, _ := xhsWebRoute(pg.view.Page().URL()); strings.HasPrefix(key, "/") && pg.view.Page().CanGoBack() {
				pg.view.Page().GoBack()
			}
			pg.borrowed = false
		} else {
			pg.view.Destroy()
		}
		pg.view = nil
	}
}
func (a *app) xhsCloseLive(p *pluginApp) {
	if pg := p.xhsLive.warmVideos; pg != nil {
		pg.stop()
	}
	for _, pg := range p.xhsLive.pages {
		pg.stop()
	}
	if p.xhsLive.identityCancel != nil {
		p.xhsLive.identityCancel()
	}
	if p.xhsLive.identity != nil {
		p.xhsLive.identity.Destroy()
	}
	if p.xhsNativeSocial() && p.top() != nil && p.top().kind == pluginPagePlayer {
		a.pluginPopFor(p)
	}
	p.xhsLive = xhsLiveClient{}
}
func (a *app) xhsLiveNewView(p *pluginApp) *mygo.WebView {
	if a.win == nil {
		return nil
	}
	if p.xhsWeb.session == nil {
		p.xhsWeb.session = mygo.NewSession(xhsWebSessionName)
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{Untrusted: true, Session: p.xhsWeb.session}})
	if err != nil {
		return nil
	}
	page := v.Page()
	page.SetAudioMuted(true)
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL != "about:blank" && !xhsSiteURL(e.URL) {
			e.PreventDefault()
		}
	})
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	return v
}
func (a *app) xhsLiveAccountChanged(p *pluginApp, before, after xhsWebAccount) {
	old, id := xhsDiscoveryAccountKey(before), xhsDiscoveryAccountKey(after)
	if (old != "" && old != id) || (p.xhsLive.auth && after.Status == "signedin") {
		wasAuth := p.xhsLive.auth
		root := p.root
		a.xhsCloseLive(p)
		if wasAuth {
			a.xhsWebSuspend(p)
			if after.Status == "signedin" {
				if root == pluginRootXHSFollowing {
					a.xhsEnterAccountFeed(p)
				} else if root == pluginRootXHSMine {
					a.xhsLiveEnter(p, &xhsLivePage{kind: "mine", link: after.SelfURL, owner: id})
				} else {
					a.xhsStartDiscovery(p, true)
				}
			}
		}
	}
	if after.Status != "signedin" || (after.Name != "" && after.Avatar != "") || p.xhsLive.identityID == id {
		return
	}
	v := a.xhsLiveNewView(p)
	if v == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	p.xhsLive.identity, p.xhsLive.identityID, p.xhsLive.identityCancel = v, id, cancel
	go func() {
		var who xhsWebAccount
		if xhsLoadDiscoveryDocument(ctx, v, after.SelfURL) == nil {
			for ctx.Err() == nil {
				w, ok := xhsReadWebAccount(ctx, v)
				if ok && xhsDiscoveryAccountKey(w) == id {
					who = w
					if w.Name != "" && w.Avatar != "" {
						break
					}
				}
				select {
				case <-ctx.Done():
				case <-time.After(200 * time.Millisecond):
				}
			}
		}
		a.post(func() {
			if p.xhsLive.identity != v {
				return
			}
			cancel()
			v.Destroy()
			p.xhsLive.identity = nil
			p.xhsLive.identityCancel = nil
			if xhsDiscoveryAccountKey(p.xhsWeb.account) == id && who.Status == "signedin" {
				if who.Name != "" {
					p.xhsWeb.account.Name = who.Name
				}
				if who.Avatar != "" {
					p.xhsWeb.account.Avatar = who.Avatar
				}
			}
		})
	}()
}
func (a *app) xhsLiveLeavePages(p *pluginApp) {
	if p.top() != nil && p.top().kind == pluginPagePlayer {
		a.pluginPopFor(p)
	}
	for _, pg := range p.xhsLive.pages {
		pg.stop()
	}
	p.xhsLive.pages = nil
	if p.xhsLive.auth {
		p.xhsLive.auth = false
		a.xhsWebSuspend(p)
	}
}
func (a *app) xhsLiveEnter(p *pluginApp, pg *xhsLivePage) {
	if prev := p.xhsLive.top(); prev != nil {
		if len(p.xhsLive.pages) > 3 {
			prev.stop()
		} else if prev.cancel != nil && !prev.busy {
			prev.cancel()
			prev.cancel = nil
			prev.paging = false
			prev.seq++
		}
		if p.player != nil {
			prev.resume = p.player.currentPos()
			a.pluginPopFor(p)
		}
	}
	if p.xhsLive.auth {
		a.xhsWebSuspend(p)
		p.xhsLive.auth = false
	}
	p.xhsLive.pages = append(p.xhsLive.pages, pg)
	if pg.link != "" {
		a.xhsLiveLoad(p, pg)
	} else {
		pg.status = "signin"
	}
}
func (a *app) xhsLiveBack(p *pluginApp) {
	l := &p.xhsLive
	if l.auth {
		l.auth = false
		a.xhsWebSuspend(p)
		if pg := l.top(); pg != nil && pg.status == "signin" && p.xhsWeb.account.Status == "signedin" {
			a.xhsLiveLoad(p, pg)
		}
		return
	}
	if pg := l.top(); pg != nil {
		if p.player != nil {
			a.pluginPopFor(p)
		}
		pg.stop()
		l.pages = l.pages[:len(l.pages)-1]
		if prev := l.top(); prev != nil {
			if prev.view == nil {
				a.xhsLiveLoad(p, prev)
			} else if prev.kind == "note" {
				a.xhsLiveRead(p, prev, "resume", "")
			}
			return
		}
		if p.root == pluginRootXHSVideos && pg.kind != "videos" {
			return
		}
		if p.xhsAccountFeed.open {
			xhsWebSelect(p, "following")
			return
		}
	}
	if p.root != pluginRootHome || !p.xhsDiscovery.open {
		p.xhsAccountFeed.hide()
		a.xhsStartDiscovery(p, false)
		xhsWebSelect(p, "discover")
	}
}

// The video tab uses its own live document. Entering the tab adopts this
// request, including any results that arrived while discovery was visible.
func (a *app) xhsWarmVideos(p *pluginApp) {
	l := &p.xhsLive
	if a.win == nil || !l.videoStarted.IsZero() || l.auth {
		return
	}
	l.videoStarted = time.Now()
	l.warmVideos = &xhsLivePage{kind: "videos", link: xhsFollowHome(p.xhsWeb.account.SelfURL)}
	a.xhsLiveLoad(p, l.warmVideos)
}

func (a *app) xhsLiveNavigate(p *pluginApp, action string) bool {
	l := &p.xhsLive
	switch action {
	case "back":
		a.xhsLiveBack(p)
	case "login":
		l.auth = true
		a.xhsWebWake(p)
		a.xhsWebRunAction(p, "login", "", true)
	case "refresh":
		if l.auth {
			return false
		}
		if pg := l.top(); pg != nil {
			a.xhsLiveLoad(p, pg)
		} else if p.xhsAccountFeed.open {
			a.xhsEnterAccountFeed(p)
		} else if !p.xhsDiscovery.loading {
			video := p.root == pluginRootXHSVideos
			a.xhsStartDiscovery(p, true)
			if video {
				xhsWebSelect(p, "video")
			}
		}
	case "video":
		a.xhsLiveLeavePages(p)
		p.xhsAccountFeed.hide()
		xhsWebSelect(p, "video")
		if pg := l.warmVideos; pg != nil {
			l.warmVideos = nil
			if time.Since(l.videoStarted) < 2*time.Minute && (pg.status == "loading" || pg.status == "ready") {
				l.pages = append(l.pages, pg)
				return true
			}
			pg.stop()
		}
		pg := &xhsLivePage{kind: "videos", link: xhsFollowHome(p.xhsWeb.account.SelfURL)}
		for _, c := range p.xhsDiscovery.cards {
			if c.ContentKind == "video" {
				pg.doc.Cards = append(pg.doc.Cards, c)
			}
		}
		a.xhsLiveEnter(p, pg)
	case "discover":
		again := action == "discover" && l.top() == nil && !l.auth && !p.xhsAccountFeed.open && p.root == pluginRootHome && p.xhsDiscovery.open
		a.xhsLiveLeavePages(p)
		p.xhsAccountFeed.hide()
		a.xhsStartDiscovery(p, again && !p.xhsDiscovery.loading)
		xhsWebSelect(p, action)
	case "following":
		a.xhsLiveLeavePages(p)
		a.xhsEnterAccountFeed(p)
	case "me":
		a.xhsLiveLeavePages(p)
		p.xhsAccountFeed.hide()
		xhsWebSelect(p, "me")
		who := p.xhsWeb.account
		a.xhsLiveEnter(p, &xhsLivePage{kind: "mine", link: who.SelfURL, owner: xhsProfileID(who.SelfURL)})
	default:
		return false
	}
	return true
}
func (a *app) xhsLiveSearch(p *pluginApp, input string) {
	input = strings.TrimSpace(input)
	if input == "" {
		return
	}
	if link := xhsWebSharedLink(input); link != "" {
		if id := xhsProfileID(link); id != "" {
			kind := "profile"
			if id == xhsProfileID(p.xhsWeb.account.SelfURL) {
				kind = "mine"
			}
			a.xhsLiveEnter(p, &xhsLivePage{kind: kind, link: link, owner: id})
			return
		}
		if xhsSiteURL(link) {
			a.xhsLiveCard(p, []plugin.CatalogCard{{ID: link, ContentKind: "note"}}, 0)
			return
		}
	}
	u, _ := url.Parse(xhsFollowHome(p.xhsWeb.account.SelfURL))
	u.Path = strings.TrimSuffix(u.Path, "/explore") + "/search_result"
	u.RawQuery = url.Values{"keyword": {input}}.Encode()
	a.xhsLiveEnter(p, &xhsLivePage{kind: "search", link: u.String(), query: input})
}
func (a *app) xhsLiveCard(p *pluginApp, cards []plugin.CatalogCard, i int) {
	if i < 0 || i >= len(cards) {
		return
	}
	card := cards[i]
	if card.ID == "" && xhsProfileID(card.AuthorURL) != "" {
		a.xhsLiveEnter(p, &xhsLivePage{kind: "note", link: card.AuthorURL, owner: xhsProfileID(card.AuthorURL), card: card})
		return
	}
	if !xhsSiteURL(card.ID) {
		return
	}
	pg := &xhsLivePage{kind: "note", link: card.ID, card: card}
	if card.ContentKind != "video" {
		p.xhsLive.restore(pg, xhsDiscoveryAccountKey(p.xhsWeb.account))
	}
	if card.ContentKind == "video" {
		f := &xhsFeed{source: p.xhsLive.top(), fromDiscovery: p.xhsLive.top() == nil && p.xhsDiscovery.open && !p.xhsAccountFeed.open}
		for k, c := range cards {
			if c.ContentKind == "video" {
				if k == i {
					f.index = len(f.cards)
				}
				f.cards = append(f.cards, c)
			}
		}
		pg.feed = f
	}
	a.xhsLiveEnter(p, pg)
}
func (a *app) xhsLiveStep(p *pluginApp, delta int) {
	pg := p.xhsLive.top()
	if pg == nil || pg.feed == nil {
		return
	}
	f := pg.feed
	next := f.index + delta
	if next == len(f.cards) && !f.waiting {
		if f.source != nil && f.source.view != nil && !f.source.ended {
			f.waiting = true
			a.xhsLiveRead(p, f.source, "more", "")
		} else if f.fromDiscovery && p.xhsDiscovery.hasMore {
			f.waiting = true
			a.xhsMoreDiscovery(p)
		}
		return
	}
	if next < 0 || next >= len(f.cards) {
		return
	}
	f.index = next
	card := f.cards[next]
	if p.player != nil {
		a.pluginPopFor(p)
	}
	pg.stop()
	*pg = xhsLivePage{kind: "note", link: card.ID, card: card, feed: f, seq: pg.seq}
	a.xhsLiveLoad(p, pg)
}
func (a *app) xhsExtendLiveFeed(p *pluginApp, source *xhsLivePage, cards []plugin.CatalogCard, done bool) {
	pg := p.xhsLive.top()
	if pg == nil || pg.feed == nil {
		return
	}
	f := pg.feed
	if !f.waiting || f.source != source || source == nil && !f.fromDiscovery {
		return
	}
	seen := map[string]bool{}
	for _, c := range f.cards {
		seen[xhsSavedID(c)] = true
	}
	for _, c := range cards {
		id := xhsSavedID(c)
		if c.ContentKind == "video" && id != "" && !seen[id] {
			f.cards = append(f.cards, c)
			seen[id] = true
		}
	}
	if f.index+1 < len(f.cards) {
		f.waiting = false
		a.xhsLiveStep(p, 1)
	} else if done {
		f.waiting = false
	}
}
func (p *pluginApp) xhsAcceptLivePage(pg *xhsLivePage, op string) bool {
	top := p.xhsLive.top()
	return top == pg || op == "load" && p.xhsLive.warmVideos == pg || op == "more" && top != nil && top.feed != nil && top.feed.source == pg
}
func xhsLiveEval(ctx context.Context, v *mygo.WebView, kind, id, query, owner, op, arg, actor string) (xhsLiveSnapshot, bool) {
	var snap xhsLiveSnapshot
	if !xhsFollowOrigin(v.Page().URL()) {
		return snap, false
	}
	values, _ := json.Marshal([]string{kind, id, query, owner, op, arg, actor})
	script := xhsLiveSource + "(" + strings.TrimSuffix(string(values), "]") + "," + xhsWebAccountIdentityJS + "])"
	val, err := v.Page().EvalContext(ctx, script)
	s, ok := val.(string)
	valid := err == nil && ok && len(s) <= 2<<20 && json.Unmarshal([]byte(s), &snap) == nil
	return snap, valid
}

// A reactive composer may mount the editor and enable Send on different
// frames. Retry only when the page confirms that the action has not run.
func xhsSendLiveComment(ctx context.Context, view *mygo.WebView, id, text, actor string) string {
	for _, step := range []string{"commentOpen", "commentFill", "comment"} {
		for {
			result, ok := xhsLiveEval(ctx, view, "note", id, "", "", step, text, actor)
			if !ok {
				return "unavailable"
			}
			if result.Status == "acted" {
				break
			}
			if result.Status != "pending" {
				return result.Status
			}
			select {
			case <-ctx.Done():
				return "unavailable"
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return "acted"
}

func (a *app) xhsLiveLoad(p *pluginApp, pg *xhsLivePage) {
	pg.stop()
	if pg.kind == "note" && a.win != nil {
		pg.displayScale = max(1, float32(mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor)*a.zoomScale())
	}
	if pg.kind == "mine" {
		pg.link = p.xhsWeb.account.SelfURL
		pg.owner = xhsProfileID(pg.link)
	}
	if pg.link == "" {
		pg.status = "signin"
		return
	}
	d := &p.xhsDiscovery
	if pg.kind == "note" && pg.card.ContentKind != "video" && d.view != nil && d.open && !d.replacing && xhsCardIndex(d.cards, xhsSavedID(pg.card), xhsSavedID) >= 0 {
		if route, _ := xhsWebRoute(d.view.Page().URL()); route == "discover" || route == "video" {
			d.stop()
			d.stopAccountProbe()
			pg.view = d.view
			pg.borrowed = true
		}
	}
	if pg.view == nil {
		pg.view = a.xhsLiveNewView(p)
	}
	if pg.view == nil {
		pg.status = "unavailable"
		return
	}
	if pg.kind == "search" || pg.card.ContentKind == "preview" && pg.card.ID == "" {
		view := pg.view
		view.Page().SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
			u, err := url.Parse(req.URL)
			search := pg.kind == "search" && err == nil && xhsFollowOrigin(req.URL) && strings.Contains(u.Path, "search")
			if _, ok := xhsPublishedNoteOwner(req.URL); search || pg.kind != "search" && ok {
				a.post(func() {
					if p.xhsLive.top() == pg && pg.view == view {
						_ = view.Page().LoadURL(req.URL)
					}
				})
			}
			return nil
		})
	}
	pg.status = "loading"
	pg.ended, pg.pageRetry = false, false
	a.xhsLiveRead(p, pg, "load", "")
}
func (a *app) xhsLiveRead(p *pluginApp, pg *xhsLivePage, op, arg string) {
	if pg.view == nil {
		return
	}
	mutation := op == "like" || op == "follow" || op == "save" || op == "comment"
	if pg.busy || op == "more" && (pg.paging || pg.ended) {
		return
	}
	if op == "more" && pg.cancel != nil {
		pg.queuedMore = true
		return
	}
	if op == "more" {
		pg.paging, pg.pageRetry = true, false
	} else {
		pg.paging = false
	}
	known := make(map[string]bool)
	if op == "more" {
		for _, c := range pg.doc.Cards {
			known[xhsFollowPostKey(c)] = true
		}
	}
	if mutation {
		pg.busy = true
	}
	if pg.cancel != nil {
		pg.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	pg.cancel = cancel
	pg.seq++
	actor := xhsProfileID(p.xhsWeb.account.SelfURL)
	cover := pg.card
	borrowed := pg.borrowed
	wantVideo := pg.card.ContentKind == "video"
	seq, view, kind, link, owner, query := pg.seq, pg.view, pg.kind, pg.link, pg.owner, pg.query
	id := owner
	if kind == "note" {
		id = xhsSavedID(pg.card)
		if len(id) != 24 {
			id = ""
		}
	}
	previousComments := make(map[string]bool)
	if op == "comment" {
		for _, c := range pg.doc.Comments {
			previousComments[c.ID] = true
		}
	}
	go func() {
		read, done := context.WithTimeout(ctx, 12*time.Second)
		defer done()
		final := "unavailable"
		advanced, ended := false, false
		defer func() {
			a.post(func() {
				if pg.seq == seq {
					pg.cancel = nil
					pg.busy = false
				}
				if pg.seq == seq && p.xhsAcceptLivePage(pg, op) {
					if op == "more" {
						pg.paging, pg.ended = false, ended
						pg.pageRetry = !advanced && !ended && final != "signin" && final != "blocked" && final != "changed"
						if pg.pageRetry && len(pg.doc.Cards) > 0 {
							final = "ready"
						}
						a.xhsExtendLiveFeed(p, pg, nil, true)
					}
					pg.status = final
					if pg.queuedMore {
						pg.queuedMore = false
						if final == "ready" {
							a.xhsLiveRead(p, pg, "more", "")
						}
					}
					if final == "signin" || final == "changed" || final == "blocked" {
						pg.doc = xhsLiveSnapshot{}
						if p.xhsLive.top() == pg {
							p.xhsLive.recent = nil
							if p.player != nil {
								a.pluginPopFor(p)
							}
						}
					}
				}
				cancel()
			})
		}()
		if op == "load" {
			clicked := false
			if borrowed {
				href, _ := json.Marshal(link)
				val, _ := view.Page().EvalContext(read, "(href=>{const a=Array.from(document.querySelectorAll('.feeds-page section.note-item a.cover[href]')).find(e=>e.href===href);if(!a)return false;a.click();return true})("+string(href)+")")
				clicked, _ = val.(bool)
			}
			if !clicked && xhsLoadDiscoveryDocument(read, view, link) != nil {
				return
			}
			if kind == "note" && cover.ContentKind == "preview" && cover.ID == "" {
				for read.Err() == nil {
					val, _ := view.Page().EvalContext(read, xhsFollowCoverScript(cover))
					if val == "clicked" {
						break
					}
					if val == "gated" {
						final = "signin"
						return
					}
					if val == "unavailable" {
						return
					}
					select {
					case <-read.Done():
						return
					case <-time.After(150 * time.Millisecond):
					}
				}
			}

		} else if op == "comment" {
			if status := xhsSendLiveComment(read, view, id, arg, actor); status != "acted" {
				final = status
				return
			}

		} else if op != "resume" {
			act, ok := xhsLiveEval(read, view, kind, id, query, owner, op, arg, actor)
			if !ok {
				return
			}
			if act.Status != "acted" {
				final = act.Status
				return
			}
		}
		var last string
		lastStep := time.Now()
		lastTabClick := time.Now()
		before := len(known)
		var changed time.Time
		for read.Err() == nil {
			snap, ok := xhsLiveEval(read, view, kind, id, query, owner, "", "", actor)
			if ok {
				switch snap.Status {
				case "signin", "blocked", "changed", "unavailable":
					final = snap.Status
					return
				case "ready":
					if op == "tab" {
						selected := false
						for _, t := range snap.Tabs {
							if t.Label == arg && t.Selected {
								selected = true
								break
							}
						}
						if !selected {
							if time.Since(lastTabClick) > 1100*time.Millisecond {
								xhsLiveEval(read, view, kind, id, query, owner, op, arg, actor)
								lastTabClick = time.Now()
							}
							break
						}
					}
					if op == "more" {
						for _, c := range snap.Cards {
							if k := xhsFollowPostKey(c); k != "" {
								known[k] = true
							}
						}
						advanced = len(known) > before
						ended = snap.End
					}
					body, _ := json.Marshal(snap)
					if last != string(body) {
						last = string(body)
						changed = time.Now()
						final = "ready"
						a.post(func() {
							if pg.seq == seq && p.xhsAcceptLivePage(pg, op) {
								if op == "comment" && pg.draft == arg && actor != "" {
									for _, c := range snap.Comments {
										if c.ID != "" && !previousComments[c.ID] && xhsProfileID(c.URL) == actor && c.Body == strings.TrimSpace(arg) {
											pg.draft = ""
											break
										}
									}
								}
								a.xhsLiveApply(p, pg, snap, op)
							}
						})
					} else if op != "more" && time.Since(changed) > 1500*time.Millisecond && (!wantVideo || pgVideoAvailable(snap)) && (kind == "note" || len(snap.Cards) > 0 || time.Since(changed) > 3*time.Second) {
						return
					}
				}
			}
			select {
			case <-read.Done():
				return
			case <-time.After(120 * time.Millisecond):
				if op == "more" {
					if ended || len(known)-before >= 24 {
						return
					}
					if time.Since(lastStep) > 340*time.Millisecond {
						xhsLiveEval(read, view, kind, id, query, owner, "more", "", actor)
						lastStep = time.Now()
					}
				}
			}
		}
	}()
}
func pgVideoAvailable(s xhsLiveSnapshot) bool {
	for _, v := range s.Videos {
		if xhsMediaKind(xhsPublicImageURL(v)) != "" {
			return true
		}
	}
	return false
}
func (a *app) xhsLiveApply(p *pluginApp, pg *xhsLivePage, s xhsLiveSnapshot, op string) {
	if !xhsFollowOrigin(s.URL) {
		return
	}
	if pg.kind == "note" {
		id := xhsSavedID(plugin.CatalogCard{ID: s.URL})
		if len(id) != 24 || (len(xhsSavedID(pg.card)) == 24 && xhsSavedID(pg.card) != id) {
			return
		}
		pg.card.ID = s.URL
		pg.card.Title = pluginFirstNonEmpty(s.Title, pg.card.Title)
		pg.card.Remarks = pluginFirstNonEmpty(s.Author, pg.card.Remarks)
		if xhsProfileID(s.AuthorURL) != "" {
			pg.card.AuthorURL = s.AuthorURL
		}
		photos := s.Photos[:0]
		for _, v := range s.Photos {
			if img := xhsPublicImageURL(v); img != "" {
				photos = append(photos, img)
			}
		}
		s.Photos = photos
		if !pgVideoAvailable(s) && pg.card.ContentKind != "video" {
			p.xhsLive.remember(pg.card, s, xhsDiscoveryAccountKey(p.xhsWeb.account))
		}
		if pg.doc.Title == "" && pg.card.Title != "" {
			a.xhsRecordWebNote(p, s.URL, pg.card.Title)
		}
	} else {
		var cards []plugin.CatalogCard
		if op == "more" || pg.kind == "videos" && len(s.Cards) == 0 {
			cards = append(cards, pg.doc.Cards...)
		}
		seen := make(map[string]bool)
		for _, c := range cards {
			seen[xhsFollowPostKey(c)] = true
		}
		for _, c := range s.Cards {
			c.BackdropURL = xhsPublicImageURL(c.BackdropURL)
			if c.ContentKind == "preview" && (pg.kind == "profile" || pg.kind == "mine") {
				if xhsFollowID(c) != pg.owner || c.Title == "" {
					continue
				}
				c.PosterURL = xhsPublicImageURL(c.PosterURL)
				if c.PosterURL == "" {
					continue
				}
			} else {
				if _, valid := xhsPublishedNoteOwner(c.ID); !valid || (c.ContentKind != "video" && c.ContentKind != "note") {
					continue
				}
				c.Playable = c.ContentKind == "video"
				c.PosterURL = xhsPublicImageURL(c.PosterURL)
				if xhsProfileID(c.AuthorURL) == "" {
					c.AuthorURL = ""
				}
			}
			key := xhsFollowPostKey(c)
			if key != "" && !seen[key] {
				cards = append(cards, c)
				seen[key] = true
			}
		}
		s.Cards = cards
	}
	pg.doc = s
	if op == "more" {
		a.xhsExtendLiveFeed(p, pg, s.Cards, false)
	}
	pg.status = "ready"
	if pg.kind == "note" && pgVideoAvailable(s) && p.player == nil {
		pg.card.ContentKind = "video"
		pg.card.Playable = true
		a.pluginOpenWorkAt(p, pg.card, "", 0, "", pg.resume)
		pg.resume = 0
		if top := p.top(); top != nil {
			top.feed = pg.feed
		}
	}
}
func xhsLiveStream(p *pluginApp, card plugin.CatalogCard) (plugin.ResolvedStream, bool) {
	pg := p.xhsLive.top()
	if pg == nil || pg.kind != "note" || xhsSavedID(pg.card) != xhsSavedID(card) {
		return plugin.ResolvedStream{}, false
	}
	for _, raw := range pg.doc.Videos {
		raw = xhsPublicImageURL(raw)
		if kind := xhsMediaKind(raw); kind != "" {
			u, _ := url.Parse(pg.doc.URL)
			return plugin.ResolvedStream{StreamURL: raw, URLKind: kind, ProviderID: xhsPluginID, EpisodeID: card.ID, EpisodeToken: card.ID, Headers: map[string]string{"Referer": u.Scheme + "://" + u.Host + "/"}}, true
		}
	}
	return plugin.ResolvedStream{}, false
}
