package app

import (
	"context"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Discovery has its own document. Opening an official note never navigates
// the document whose channel, cursor and published cards supply the gallery.
type xhsDiscovery struct {
	batchGoal                  int
	pull                       xhsFeedPull
	channelCache               map[string]xhsCachedChannel
	pendingChannel             string
	replacing                  bool
	initialized, open, webOnly bool
	noteURL                    string
	note                       xhsOpeningNote
	noteSeen                   bool
	cards                      []plugin.CatalogCard
	channels                   []xhsDiscoveryChannel
	likes                      map[string]string
	scroll                     ui.ScrollState
	status                     string
	hasMore, loading           bool

	view        *mygo.WebView
	turn        chan struct{}
	cancel      context.CancelFunc
	whoCancel   context.CancelFunc
	account     string
	returnFresh bool
	probeOnBack bool
	duplicates  int
}

// Keep the site's virtualized feed at a real desktop layout size. Only the
// native gallery is visible and interactive. Both views share the same window.
func (a *app) xhsDiscoveryViewport(c *ui.Context, p *pluginApp) {
	if v := p.xhsDiscovery.view; v != nil && p.xhsDiscovery.open {
		ui.Box(c.Key("xhs-discovery-viewport")).Absolute().Top(0).Left(0).Size(2, 2).ZIndex(-3).Clip().IgnoreInput(true).AccessHidden(true).Children(func() {
			ui.WebView(c.Key("xhs-discovery-source"), v).Absolute().Top(0).Left(0).Size(1024, 768).Opacity(0).IgnoreInput(true).PassThrough().AccessHidden(true)
		})
	}
}

func xhsDiscoveryAccountKey(who xhsWebAccount) string {
	switch who.Status {
	case "guest":
		return "guest"
	case "signedin":
		return xhsProfileID(who.SelfURL)
	}
	return ""
}

func (s *xhsDiscovery) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.loading, s.replacing = false, false
}

func (d *xhsDiscovery) stopAccountProbe() {
	if d.whoCancel != nil {
		d.whoCancel()
		d.whoCancel = nil
	}
}

func (d *xhsDiscovery) clearCards() {
	d.cards, d.channels, d.likes, d.scroll = nil, nil, nil, ui.ScrollState{}
	d.hasMore, d.duplicates = false, 0
	d.channelCache = nil
	d.pendingChannel = ""
}

func (a *app) xhsDestroyDiscovery(p *pluginApp) {
	if p == nil {
		return
	}
	s := &p.xhsDiscovery
	s.stop()
	s.stopAccountProbe()
	s.note.clear()
	view := s.view
	*s = xhsDiscovery{}
	if view != nil {
		view.Destroy()
	}
}

func (a *app) xhsLeaveDiscovery(p *pluginApp) {
	if p == nil {
		return
	}
	// An explicitly selected native tab or website action now owns the pane.
	// Do not auto-open discovery on the next frame.
	a.xhsDestroyDiscovery(p)
	p.xhsDiscovery.initialized = true
}

func (a *app) xhsDiscoveryAccountChanged(p *pluginApp, before, after xhsWebAccount) {
	if p == nil {
		return
	}
	d := &p.xhsDiscovery
	next := xhsDiscoveryAccountKey(after)
	if !d.initialized || next == "" || d.account == next {
		return
	}
	prev := xhsDiscoveryAccountKey(before)
	// The gallery can paint before its first-party login link hydrates. A
	// first guest confirmation from the same browsing session establishes
	// its identity; it does not log out an earlier, identified account.
	if d.account == "" && prev == "" && next == "guest" && (d.open || d.noteURL != "") {
		d.account = next
		return
	}
	if d.account == "" && (prev == "" || prev == next) && len(d.cards) == 0 {
		d.account = next
		return
	}
	if d.account == "" && prev == next {
		return
	}
	wasOpen, fromNote, webOnly, seen := d.open, d.noteURL != "" || d.returnFresh, d.webOnly, d.noteSeen
	p.xhsWeb.readyNote = ""
	a.xhsDestroyDiscovery(p)
	d.initialized, d.account, d.webOnly, d.returnFresh = true, next, webOnly, fromNote
	d.noteSeen = fromNote && seen
	if wasOpen {
		a.xhsStartDiscovery(p, false)
	}
}

func (a *app) xhsStartDiscovery(p *pluginApp, refresh bool) {
	if p == nil {
		return
	}
	d := &p.xhsDiscovery
	// The shell can call this repeatedly as it draws its first frame.
	if d.open && !refresh {
		return
	}
	if !d.open {
		d.note.clear()
		d.noteSeen = false
		a.xhsWebSuspend(p)
		p.xhsAccountFeed.hide()
	}
	d.open, d.initialized, d.webOnly, d.returnFresh, d.noteURL = true, true, false, false, ""
	xhsWebSelect(p, "discover")
	if d.account == "" {
		d.account = xhsDiscoveryAccountKey(p.xhsWeb.account)
	}
	if !refresh && len(d.cards) > 0 && d.view != nil {
		if d.probeOnBack {
			d.probeOnBack = false
			a.xhsProbeDiscoveryAccount(p)
		}
		return
	}
	d.stop()
	d.stopAccountProbe()
	if a.win == nil {
		d.status = "unavailable"
		return
	}
	if p.xhsWeb.session == nil {
		p.xhsWeb.session = mygo.NewSession(xhsWebSessionName)
	}
	if d.view == nil {
		view, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{Untrusted: true, Session: p.xhsWeb.session}})
		if err != nil {
			d.status = "unavailable"
			return
		}
		d.view, d.turn = view, make(chan struct{}, 1)
		page := view.Page()
		page.SetAudioMuted(true)
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if e.URL != "about:blank" && !xhsFollowOrigin(e.URL) {
				e.PreventDefault()
			}
		})
		page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	}
	var channel string
	if refresh {
		for _, it := range d.channels {
			if it.Selected {
				channel = it.Label
				break
			}
		}
	}
	home := xhsFollowHome(p.xhsWeb.account.SelfURL)
	d.hasMore = false
	d.batchGoal = 0
	a.xhsReadNativeDiscovery(p, false, home, channel)
}

func (a *app) xhsMoreDiscovery(p *pluginApp) {
	if p == nil {
		return
	}
	d := &p.xhsDiscovery
	if !d.open || d.loading || !d.hasMore || d.view == nil {
		return
	}
	d.batchGoal = len(d.cards) + 24
	a.xhsReadNativeDiscovery(p, true, "", "")
}

type xhsCachedChannel struct {
	cards []plugin.CatalogCard
	likes map[string]string
	saved time.Time
}

func (a *app) xhsSelectDiscoveryChannel(p *pluginApp, label string) {
	if p == nil {
		return
	}
	d := &p.xhsDiscovery
	if !d.open || d.view == nil {
		return
	}
	for _, channel := range d.channels {
		if channel.Label != label {
			continue
		}
		if channel.Selected && !d.loading && d.status == "ready" {
			return
		}
		if d.pendingChannel == "" && d.status == "ready" && len(d.cards) > 0 {
			if d.channelCache == nil {
				d.channelCache = make(map[string]xhsCachedChannel)
			}
			for _, ch := range d.channels {
				if ch.Selected {
					if _, exists := d.channelCache[ch.Label]; !exists && len(d.channelCache) >= 8 {
						var oldest string
						for k, v := range d.channelCache {
							if oldest == "" || v.saved.Before(d.channelCache[oldest].saved) {
								oldest = k
							}
						}
						delete(d.channelCache, oldest)
					}
					d.channelCache[ch.Label] = xhsCachedChannel{append([]plugin.CatalogCard(nil), d.cards[:min(len(d.cards), 48)]...), d.likes, time.Now()}
					break
				}
			}
		}
		d.batchGoal = 0
		d.pendingChannel = label
		for i := range d.channels {
			d.channels[i].Selected = d.channels[i].Label == label
		}
		d.cards, d.likes, d.scroll = nil, nil, ui.ScrollState{}
		if cache, ok := d.channelCache[label]; ok && time.Since(cache.saved) < 2*time.Minute {
			d.cards, d.likes = cache.cards, cache.likes
		}
		d.stop()
		// Until the new channel has returned genuine cards, results from a
		// subsequent source scroll may not be appended to the old channel.
		d.hasMore = false
		a.xhsReadNativeDiscovery(p, false, "", label)
		return
	}
}

// Logical cancellation discards stale results. Serializing reads on a given
// document also prevents a slow, cancelled channel click scrolling the next
// channel after the new click.
func (a *app) xhsReadNativeDiscovery(p *pluginApp, more bool, home, channel string) {
	d := &p.xhsDiscovery
	view, turn := d.view, d.turn
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel, d.loading, d.replacing = cancel, true, !more
	if len(d.cards) == 0 {
		d.status = "loading"
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case turn <- struct{}{}:
		}
		defer func() { <-turn }()
		read, stop := context.WithTimeout(ctx, 18*time.Second)
		defer stop()
		result := xhsDiscoveryPage{Status: "unavailable"}
		var err error
		if read.Err() == nil && home != "" {
			err = xhsLoadDiscoveryDocument(read, view, home)
		}
		if read.Err() == nil && err == nil && channel != "" {
			err = xhsChangeDiscoveryChannel(read, view, channel)
		}
		if read.Err() == nil && err == nil {
			result, err = xhsReadDiscoveryPage(read, view, more)
			// A first render can precede publication of the gallery. Give
			// that very same document one retry, without reloading it.
			if home != "" && channel == "" && result.Status == "unavailable" && read.Err() == nil {
				select {
				case <-read.Done():
				case <-time.After(550 * time.Millisecond):
					result, err = xhsReadDiscoveryPage(read, view, false)
				}
			}
		}
		a.post(func() {
			if ctx.Err() != nil || d.view != view {
				return
			}
			cancel()
			d.cancel, d.loading, d.replacing = nil, false, false
			checkLater := home != "" && result.Account.Status != "signedin" && result.Status != "signin" && result.Status != "blocked"
			earlyGuest := d.whoCancel != nil && result.Account.Status == "guest" && result.Status == "ready"
			if key := xhsDiscoveryAccountKey(result.Account); key != "" && !checkLater && !earlyGuest {
				d.stopAccountProbe()
				mismatch := d.account != "" && d.account != key
				if mismatch {
					if !d.open {
						a.xhsWebAccountChanged(p, result.Account)
						return
					}
					// Never append a different account's page or keep stale
					// recommendations behind a guest's login prompt.
					d.clearCards()
				}
				d.account = key
				a.xhsWebAccountChanged(p, result.Account)
				if mismatch && more && d.open && result.Status == "ready" {
					a.xhsReadNativeDiscovery(p, false, "", "")
					return
				}
			}
			if err != nil && (result.Status == "" || result.Status == "unavailable") {
				result.Status, result.HasMore = "unavailable", more
			}
			before := len(d.cards)
			d.pendingChannel = ""
			d.apply(result, more)
			if result.Status == "ready" {
				a.xhsWarmFollowing(p)
			}
			if more && p.xhsNativeSocial() {
				a.xhsExtendLiveFeed(p, nil, d.cards, true)
			}
			// A partially hydrated first page can contain too few rows to
			// scroll the native gallery. Keep those rows visible while the
			// same source fills the first viewport and its lookahead.
			if !more && result.Status == "ready" && len(d.cards) < 12 {
				d.batchGoal = 24
			}
			if d.open && d.hasMore && result.Status == "ready" && (!more || before < len(d.cards)) && len(d.cards) < d.batchGoal && p.xhsLive.top() == nil {
				a.xhsReadNativeDiscovery(p, true, "", "")
			}
			if checkLater && d.open {
				a.xhsProbeDiscoveryAccount(p)
			}
		})
	}()
}

// The server-rendered header can briefly show a login button in a signed-in
// session. Recheck only the visible navigation in the same document, without
// reloading, inspecting credentials or polling the native UI.
func (a *app) xhsProbeDiscoveryAccount(p *pluginApp) {
	d := &p.xhsDiscovery
	d.stopAccountProbe()
	view := d.view
	if !d.open || view == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	d.whoCancel = cancel
	go func() {
		lastGuest := false
		for i, delay := range []time.Duration{450, 800, 1300, 1700} {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay * time.Millisecond):
			}
			who, ok := xhsReadWebAccount(ctx, view)
			if !ok {
				lastGuest = false
				continue
			}
			if who.Status == "guest" && (i < 3 || !lastGuest) {
				lastGuest = true
				continue
			}
			a.post(func() {
				if ctx.Err() != nil || d.view != view || !d.open {
					return
				}
				d.stopAccountProbe()
				key := xhsDiscoveryAccountKey(who)
				mismatch := d.account != "" && d.account != key
				d.account = key
				a.xhsWebAccountChanged(p, who)
				if mismatch {
					d.stop()
					d.clearCards()
					a.xhsReadNativeDiscovery(p, false, "", "")
				}
			})
			return
		}
		a.post(func() {
			if ctx.Err() == nil && d.view == view {
				d.stopAccountProbe()
			}
		})
	}()
}

// Do not inspect or change the previous document during an explicit reload.
// Its last set of cards can still be visible until the new load commits.
func xhsLoadDiscoveryDocument(ctx context.Context, view *mygo.WebView, raw string) error {
	page := view.Page()
	done := make(chan error, 1)
	notify := func(err error) {
		select {
		case done <- err:
		default:
		}
	}
	off := page.OnDidNavigate(func(href string) {
		if xhsFollowOrigin(href) {
			notify(nil)
		}
	})
	defer off()
	failed := page.OnDidFailLoad(func(e *mygo.LoadError) {
		if e != nil && e.Code != -999 && xhsFollowOrigin(e.URL) {
			notify(e)
		}
	})
	defer failed()
	if err := page.LoadURL(raw); err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Normalize only the identity used to de-duplicate; the actual signed,
// first-party note link stays with the card used to open it.
func xhsDiscoveryNoteKey(card plugin.CatalogCard) string {
	if _, ok := xhsPublishedNoteOwner(card.ID); !ok {
		return ""
	}
	return xhsSavedID(card)
}

func (s *xhsDiscovery) apply(page xhsDiscoveryPage, more bool) {
	switch page.Status {
	case "signin", "blocked":
		if !more {
			s.clearCards()
		}
		s.status, s.hasMore = page.Status, false
		return
	case "unavailable":
		s.status = page.Status
		s.hasMore = more && page.HasMore
		return
	case "empty":
		if !more {
			s.cards, s.likes, s.scroll = nil, nil, ui.ScrollState{}
		}
		s.channels = page.Channels
		s.status, s.hasMore = "empty", false
		if len(s.cards) > 0 {
			s.status = "ready"
		}
		return
	case "ready", "end":
	default:
		s.status, s.hasMore = "unavailable", false
		return
	}
	cards := s.cards
	if !more {
		cards = nil
		s.likes = nil
		s.duplicates = 0
		s.scroll = ui.ScrollState{}
	}
	if s.likes == nil {
		s.likes = make(map[string]string)
	}
	index := make(map[string]int, len(cards))
	for i, card := range cards {
		index[xhsDiscoveryNoteKey(card)] = i
	}
	before := len(cards)
	for _, card := range page.Cards {
		id := xhsDiscoveryNoteKey(card)
		if id == "" {
			continue
		}
		if i, exists := index[id]; exists {
			old := cards[i].ID
			if old != card.ID {
				if label := s.likes[old]; label != "" {
					s.likes[card.ID] = label
				}
				delete(s.likes, old)
			}
			cards[i] = card
		} else {
			index[id] = len(cards)
			cards = append(cards, card)
		}
		if label := strings.TrimSpace(page.Likes[card.ID]); label != "" {
			s.likes[card.ID] = label
		}
	}
	s.cards = cards
	if len(page.Channels) > 0 || !more {
		s.channels = page.Channels
	}
	s.hasMore = page.Status != "end" && page.HasMore
	s.status = "ready"
	if len(cards) == 0 {
		s.status, s.hasMore = "unavailable", false
	}
	if more && before == len(cards) {
		s.duplicates++
		if s.duplicates >= 2 {
			s.hasMore = false
		}
	} else {
		s.duplicates = 0
	}
}

func (a *app) xhsOpenDiscoveryPost(p *pluginApp, card plugin.CatalogCard) {
	if p == nil || !p.xhsDiscovery.open {
		return
	}
	key := xhsDiscoveryNoteKey(card)
	if key == "" {
		return
	}
	d := &p.xhsDiscovery
	for _, listed := range d.cards {
		if xhsDiscoveryNoteKey(listed) != key {
			continue
		}
		// If a replacement channel or refresh is still pending, this click
		// came from the previous gallery. Keep exactly that gallery on Back.
		if d.replacing {
			d.stop()
			d.hasMore = false
		}
		// Use the current source card, including the original link parameters.
		d.open, d.noteURL = false, listed.ID
		d.noteSeen = false
		d.probeOnBack = d.whoCancel != nil
		d.stopAccountProbe()
		a.xhsShowOfficialNote(p, listed)
		xhsWebSelect(p, "discover")
		return
	}
}

func (a *app) xhsBackDiscovery(p *pluginApp) bool {
	if p == nil {
		return false
	}
	d := &p.xhsDiscovery
	if d.noteURL == "" && !d.returnFresh {
		return false
	}
	fresh := d.returnFresh
	if d.note.card.ID != "" && p.xhsWeb.loading && p.xhsWeb.view != nil {
		p.xhsWeb.view.Page().Stop()
	}
	d.note.clear()
	d.noteSeen = false
	a.xhsWebSuspend(p)
	d.open, d.noteURL, d.returnFresh, d.webOnly = true, "", false, false
	xhsWebSelect(p, "discover")
	if fresh || len(d.cards) == 0 && !d.loading {
		a.xhsStartDiscovery(p, true)
	} else if d.probeOnBack || d.account == "" {
		d.probeOnBack = false
		a.xhsProbeDiscoveryAccount(p)
	}
	return true
}
