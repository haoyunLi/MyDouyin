package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
)

var errXHSPublicProfile = errors.New("公开主页暂时无法读取")

// The renderer has its own ephemeral session. Only published elements from the
// requested profile reach the plugin, never a signed-in session or page scripts.
const xhsPublicProfileHTML = `(() => {
 const info = document.querySelector('.user-info');
 const type = document.querySelector('meta[property="og:type"],meta[name="og:type"]');
 if (!info || !(info.querySelector('.user-name')?.textContent || '').trim() || type?.content !== 'profile') return '';
 const clone = e => {
   const copy = e.cloneNode(true);
   copy.querySelectorAll('script,style,iframe,form,input,button,svg').forEach(n => n.remove());
   return copy.outerHTML;
 };
 const meta = [...document.head.querySelectorAll('meta[property^="og:"],meta[name^="og:"]')].map(clone).join('');
 const cards = [...document.querySelectorAll('section.note-item')].slice(0,100).map(clone).join('');
 const html = meta + clone(info) + cards;
 return html.length < 3*1024*1024 ? JSON.stringify({url:location.href,html}) : '';
})()`

func (a *app) xhsLoadProfile(ctx context.Context, p *pluginApp, input string) (plugin.BrowsePage, error) {
	var empty plugin.BrowsePage
	link := xhsProfileLinkFromText(input)
	if link == "" || p.inst == nil {
		return empty, errXHSPublicProfile
	}
	// First use the ordinary public HTML response, including on hosts without a renderer.
	httpCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	page, err := p.inst.BrowseCatalog(httpCtx, plugin.BrowseQuery{Kind: "author", Query: link})
	cancel()
	if err == nil && page.Profile != nil && page.Profile.Name != "" && xhsProfileMatches(link, page.Profile.URL) {
		return page, nil
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	if a.win == nil {
		return empty, errXHSPublicProfile
	}
	ctx, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	view, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession()}})
	if err != nil {
		return empty, err
	}
	defer view.Destroy()
	browser := view.Page()
	browser.SetAudioMuted(true)
	notify := make(chan struct{}, 1)
	signal := func() {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
	browser.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL != "about:blank" && !xhsSiteURL(e.URL) {
			e.PreventDefault()
		}
	})
	browser.OnDidNavigate(func(string) { signal() })
	browser.OnDOMReady(signal)
	browser.OnDidFinishLoad(signal)
	if err := browser.LoadURL(link); err != nil {
		return empty, err
	}
	// Some public profiles hydrate their card list after the navigation events.
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case <-notify:
		case <-tick.C:
		}
		active := browser.URL()
		if u, err := url.Parse(active); err == nil && strings.Contains(u.Path, "/website-login/") {
			return empty, errXHSPublicProfile
		}
		if !xhsProfileMatches(link, active) {
			continue
		}
		value, err := browser.EvalContext(ctx, xhsPublicProfileHTML)
		if err != nil {
			continue
		}
		body, _ := value.(string)
		var result struct{ URL, HTML string }
		if body == "" || json.Unmarshal([]byte(body), &result) != nil || result.URL != active || len(result.HTML) > 3<<20 {
			continue
		}
		page, err = p.inst.BrowseCatalog(ctx, plugin.BrowseQuery{Kind: "author-page", Query: active, Filters: map[string]string{"html": result.HTML}})
		if err == nil && page.Profile != nil && page.Profile.Name != "" && xhsProfileMatches(active, page.Profile.URL) {
			return page, nil
		}
		return empty, errXHSPublicProfile
	}
}

func xhsProfileMatches(requested, final string) bool {
	id := xhsProfileID(final)
	expected := xhsProfileID(requested)
	return id != "" && (expected == "" || expected == id)
}

// Some public profile grids show a cover but omit the note URL. Reuse a verified
// link only if its author's ID, title and actual cover asset all match.
func (a *app) xhsMatchPublicCovers(p *pluginApp, page plugin.BrowsePage) plugin.BrowsePage {
	type coverKey struct{ author, title, asset string }
	key := func(c plugin.CatalogCard) coverKey {
		u, err := url.Parse(c.PosterURL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			return coverKey{}
		}
		host := strings.ToLower(u.Hostname())
		if !strings.HasSuffix(host, ".xhscdn.com") && !strings.HasSuffix(host, ".rednotecdn.com") {
			return coverKey{}
		}
		asset, _, _ := strings.Cut(path.Base(u.Path), "!")
		author := xhsFollowID(c)
		if len(asset) < 16 || author == "" || c.Title == "" {
			return coverKey{}
		}
		return coverKey{author, c.Title, asset}
	}
	needed := map[coverKey]bool{}
	for _, c := range page.Cards {
		if c.ContentKind == "preview" {
			if k := key(c); k != (coverKey{}) {
				needed[k] = true
			}
		}
	}
	if len(needed) == 0 {
		return page
	}
	matches := map[coverKey]plugin.CatalogCard{}
	forCards := func(cards []plugin.CatalogCard) {
		for _, c := range cards {
			k := key(c)
			if !needed[k] || xhsSavedID(c) == "" || (c.ContentKind != "note" && c.ContentKind != "video") {
				continue
			}
			if old, ok := matches[k]; ok && xhsSavedID(old) != xhsSavedID(c) {
				delete(needed, k) // Multiple notes published with identical covers and titles.
				delete(matches, k)
				continue
			}
			matches[k] = c
		}
	}
	for _, s := range p.homeSections {
		forCards(s.Cards)
	}
	if p.catalog != nil {
		forCards(p.catalog.items)
	}
	store := a.xhsPersonal(p)
	forCards(store.Saved())
	forCards(store.Following())
	for i, c := range page.Cards {
		if resolved, ok := matches[key(c)]; c.ContentKind == "preview" && ok {
			page.Cards[i] = resolved
		}
	}
	return page
}
