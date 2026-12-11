package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
)

const xhsFollowPostsPageSize = 8

type xhsFollowPostPage struct {
	Status          string
	SelfID          string
	Cards, Previews []plugin.CatalogCard
	HasMore         bool
}

type xhsPublishedRow struct {
	Link, Byline, Title, Cover string
	Width, Height              float64
	Video, Ambiguous           bool
}

type xhsPublishedSnapshot struct {
	URL, Canonical, Self, Status string
	Rows                         []xhsPublishedRow
	End                          bool
}

// This is the site's own published-post grid. Collections, liked notes and
// recommendations live outside #userPostedFeeds. Page metadata only selects
// the image variant for a tile that already belongs to this grid.
const xhsPublishedDOM = `
const visible = element => !!element?.getClientRects().length && !element.closest('[hidden],[aria-hidden=true]') && getComputedStyle(element).visibility !== 'hidden';
const base = document.querySelector('#userPageContainer.user-page,.user-page');
const grid = base?.querySelector('#userPostedFeeds');
const active = base?.querySelector('.reds-tabs-list .reds-tab-item.active,[role=tab][aria-selected=true]');
const posted = active && /^(笔记|筆記|作品|帖子|posts?|notes?)$/i.test(active.textContent.trim());
const account = ` + xhsWebAccountIdentityJS + `;
const gated = /\/website-login\/|\/captcha(?:\/|$)/i.test(location.pathname) ||
  Array.from(document.querySelectorAll('.xhs-login-modal,.login-container,.login-modal,.login-dialog')).some(visible);
const guest = account.status === 'signin';
const items = () => Array.from(grid?.querySelectorAll(':scope > section.note-item') || []);
const coverFor = ` + xhsCoverResolver + `();
const info = row => {
  const cover = row.querySelector('a.cover');
  const title = row.querySelector('a.title,.footer .title');
  const photo = cover?.querySelector('img');
  const byline = row.querySelector('a.author');
  const links = [cover,title].map(a => a?.getAttribute('href') ? a.href : '').filter(h =>
    h && /\/(?:explore|discovery\/item|user\/profile\/[a-f0-9]{24})\/[a-f0-9]{24}\/?$/i.test(new URL(h).pathname));
  const notes = new Set(links.map(h=>new URL(h).pathname.replace(/\/$/,'').split('/').pop().toLowerCase()));
  const artwork=coverFor(photo,notes.size===1 ? [...notes][0] : '');
  if(artwork.pending)return null;
  return {link:links[0] || '', ambiguous:notes.size>1, title:(title?.textContent || photo?.alt || '').trim().slice(0,400),
    cover:artwork.url, byline:byline ? (byline.getAttribute('href') ? byline.href : '?') : '',
    video:!!cover?.querySelector('.play-icon'),
    width:Number(row.getAttribute('data-width')) || photo?.naturalWidth || 0,
    height:Number(row.getAttribute('data-height')) || photo?.naturalHeight || 0};
};
`

const xhsFollowPostsScript = `(() => {` + xhsPublishedDOM + `
  const result = {url:location.href,canonical:document.querySelector('meta[property="og:url"],meta[name="og:url"]')?.content || '',
    self:account.url || '',status:'pending',rows:[],end:false};
  if(result.canonical) {try {result.canonical=new URL(result.canonical,location.href).href;}catch {result.status='unavailable';return JSON.stringify(result);}}
  if (guest) result.status='guest';
  else if (gated) result.status='gated';
  else if (base && active && !posted) result.status='unavailable';
  else if (grid && posted) {
    const rows = items();
    result.rows = rows.slice(0,100).map(info).filter(Boolean);
    const end = grid.parentElement?.querySelector('.end-container,.no-more,[data-state=finished]');
    result.end = visible(end);
    const empty = Array.from(grid.parentElement?.querySelectorAll('.empty-container,.empty-state,.empty-content,.empty-box,[role=status]') || [])
      .some(e => visible(e) && /还没有|暂时没有|暂无|没有发布|no (posts|notes)|not posted/i.test(e.textContent||''));
    if (result.rows.length) result.status='rows';
    else if (!rows.length && (empty || result.end)) result.status='empty';
  }
  return JSON.stringify(result);
})()`

const xhsFollowPostsScroll = `(() => {` + xhsPublishedDOM + `
  if (!posted || !grid || gated || guest) return;
  const list=items();
  if (list.length) list[list.length-1].scrollIntoView({block:'end',behavior:'instant'});
})()`

func xhsPublishedHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !xhsSiteURL(raw) || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "xiaohongshu.com", "www.xiaohongshu.com", "rednote.com", "www.rednote.com":
		return true
	}
	return false
}

// Each ordinary note link is independently tied to the followed author by the
// site's byline or its owner-qualified permalink. A conflicting byline always
// rejects the row, even if its title and poster match an expected work.
func xhsOwnedPost(author plugin.CatalogCard, row xhsPublishedRow) (plugin.CatalogCard, bool) {
	owner := xhsFollowID(author)
	if owner == "" || !xhsPublishedHost(author.AuthorURL) || len(row.Title) > 1800 || row.Ambiguous {
		return plugin.CatalogCard{}, false
	}
	byline := xhsProfileID(row.Byline)
	if row.Byline != "" && (byline != owner || !xhsPublishedHost(row.Byline)) {
		return plugin.CatalogCard{}, false
	}
	card := plugin.CatalogCard{AuthorURL: author.AuthorURL, Remarks: author.Remarks, Title: strings.TrimSpace(row.Title), PosterURL: xhsPublicImageURL(row.Cover)}
	if row.Width > 0 && row.Height > 0 {
		card.PosterAspectRatio = row.Width / row.Height
	}
	if row.Link != "" {
		nestedOwner, ok := xhsPublishedNoteOwner(row.Link)
		if !ok || nestedOwner != "" && nestedOwner != owner || nestedOwner == "" && byline != owner {
			return plugin.CatalogCard{}, false
		}
		card.ID, card.ContentKind = row.Link, "note"
		if row.Video {
			card.ContentKind, card.Playable = "video", true
		}
		if card.Title == "" {
			card.Title = author.Remarks
		}
		return card, true
	}
	if card.Title == "" || card.PosterURL == "" {
		return plugin.CatalogCard{}, false
	}
	card.ContentKind = "preview"
	return card, true
}

// Generic /explore URLs have no embedded owner; their byline identifies the publisher.
func xhsPublishedNoteOwner(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !xhsPublishedHost(raw) || !xhsWebNotePath.MatchString(u.EscapedPath()) {
		return "", false
	}
	path := strings.TrimSuffix(u.EscapedPath(), "/")
	if m := xhsProfilePath.FindStringSubmatch(path[:strings.LastIndexByte(path, '/')]); m != nil {
		return strings.ToLower(m[1]), true
	}
	return "", true
}

func xhsFollowPostKey(card plugin.CatalogCard) string {
	if card.ContentKind == "preview" {
		u, err := url.Parse(card.PosterURL)
		if err != nil {
			return ""
		}
		asset, _, _ := strings.Cut(u.EscapedPath(), "!")
		return "cover:" + xhsFollowID(card) + ":" + u.Host + asset + ":" + card.Title
	}
	return xhsSavedID(card)
}

func xhsPageOfPosts(cards []plugin.CatalogCard, number int, self string) xhsFollowPostPage {
	res := xhsFollowPostPage{Status: "unavailable", SelfID: self}
	if number <= 0 {
		return res
	}
	start := min(len(cards), (number-1)*xhsFollowPostsPageSize)
	end := min(len(cards), start+xhsFollowPostsPageSize)
	res.HasMore = end < len(cards)
	for _, card := range cards[start:end] {
		if card.ContentKind == "preview" {
			res.Previews = append(res.Previews, card)
		} else {
			res.Cards = append(res.Cards, card)
		}
	}
	switch {
	case len(res.Cards) > 0:
		res.Status = "ok"
	case len(res.Previews) > 0:
		res.Status = "covers"
	}
	return res
}

// Called from a worker for one verified online following-list result. The
// session is supplied by the visible official site, never decoded or copied.
func (a *app) xhsReadFollowPosts(ctx context.Context, session *mygo.Session, author plugin.CatalogCard, number int, firstRows func(xhsFollowPostPage)) (xhsFollowPostPage, error) {
	unavailable := xhsFollowPostPage{Status: "unavailable"}
	owner := xhsFollowID(author)
	window := a.win
	if window == nil || session == nil || session == mygo.DefaultSession() || owner == "" || !xhsPublishedHost(author.AuthorURL) || number < 1 || number > 10 {
		return unavailable, errors.New("无法读取关注作者的作品页")
	}
	if err := ctx.Err(); err != nil {
		return unavailable, err
	}
	readCtx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	view, err := window.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{Untrusted: true, Session: session}})
	if err != nil {
		return unavailable, err
	}
	defer view.Destroy()
	if attach, ok := ctx.Value(xhsViewportContextKey{}).(func(*mygo.WebView) func()); ok {
		defer attach(view)()
	}
	browser := view.Page()
	browser.SetAudioMuted(true)
	browser.OnWillNavigate(func(evt *mygo.NavigateEvent) {
		if evt.URL != "about:blank" && (!xhsPublishedHost(evt.URL) || xhsProfileID(evt.URL) != "" && xhsProfileID(evt.URL) != owner) {
			evt.PreventDefault()
		}
	})
	failed := make(chan struct{}, 1)
	browser.OnDidFailLoad(func(evt *mygo.LoadError) {
		if evt != nil && evt.Code != -999 && xhsPublishedHost(evt.URL) {
			select {
			case failed <- struct{}{}:
			default:
			}
		}
	})
	if err = browser.LoadURL(author.AuthorURL); err != nil {
		return unavailable, err
	}
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	seen := make(map[string]bool)
	var cards []plugin.CatalogCard
	var self string
	var lastScroll time.Time
	scrolls, steadyRows, guestReads := 0, 0, 0
	for {
		select {
		case <-ctx.Done():
			return unavailable, ctx.Err()
		case <-readCtx.Done():
			if len(cards) > 0 && guestReads == 0 {
				return xhsPageOfPosts(cards, number, self), nil
			}
			return unavailable, readCtx.Err()
		case <-failed:
			return unavailable, errors.New("作者主页加载失败")
		case <-tick.C:
		}
		href := browser.URL()
		if !xhsPublishedHost(href) {
			continue
		}
		u, _ := url.Parse(href)
		if strings.Contains(u.Path, "/website-login/") || strings.Contains(u.Path, "/captcha") {
			return xhsFollowPostPage{Status: "gated"}, nil
		}
		if xhsProfileID(href) != owner {
			continue
		}
		value, err := browser.EvalContext(readCtx, xhsFollowPostsScript)
		if err != nil {
			continue
		}
		body, _ := value.(string)
		var snap xhsPublishedSnapshot
		if len(body) > 2<<20 || json.Unmarshal([]byte(body), &snap) != nil || xhsProfileID(snap.URL) != owner {
			continue
		}
		id := xhsProfileID(snap.Self)
		if id != "" {
			if self != "" && self != id {
				return xhsFollowPostPage{Status: "changed", SelfID: id}, nil
			}
			self = id
		}
		if snap.Status == "guest" {
			// A server-rendered guest button can disappear when the official
			// signed-in navigation hydrates. Require a stable guest surface.
			guestReads++
			if guestReads < 3 {
				continue
			}
			return xhsFollowPostPage{Status: "signin"}, nil
		}
		guestReads = 0
		if snap.Status == "gated" || snap.Status == "unavailable" {
			return xhsFollowPostPage{Status: snap.Status, SelfID: self}, nil
		}
		if snap.Canonical != "" && xhsProfileID(snap.Canonical) != owner {
			return unavailable, nil
		}
		if snap.Status == "empty" && len(cards) == 0 {
			return xhsFollowPostPage{Status: "empty", SelfID: self}, nil
		}
		if snap.Status != "rows" {
			continue
		}
		previous := len(cards)
		for _, row := range snap.Rows {
			card, ok := xhsOwnedPost(author, row)
			if !ok {
				continue
			}
			key := xhsFollowPostKey(card)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			cards = append(cards, card)
		}
		if firstRows != nil && number == 1 && self != "" && len(cards) > 0 {
			firstRows(xhsPageOfPosts(cards, 1, self))
			firstRows = nil
		}
		if len(cards) > number*xhsFollowPostsPageSize || snap.End {
			page := xhsPageOfPosts(cards, number, self)
			if number == 10 {
				page.HasMore = false
			}
			return page, nil
		}
		if len(cards) > previous {
			steadyRows = 0
		} else {
			steadyRows++
		}
		if scrolls >= 8 || steadyRows >= 6 {
			return xhsPageOfPosts(cards, number, self), nil
		}
		if time.Since(lastScroll) > 750*time.Millisecond {
			_, _ = browser.EvalContext(readCtx, xhsFollowPostsScroll)
			lastScroll = time.Now()
			scrolls++
		}
	}
}

// Give each followed author a turn while preserving their own published order.
// Validate the owner again here so stale cached pages cannot be misattributed.
func xhsInterleaveFollowPosts(authors []plugin.CatalogCard, byAuthor map[string][]plugin.CatalogCard) []plugin.CatalogCard {
	var rows [][]plugin.CatalogCard
	owners := make(map[string]bool)
	for _, author := range authors {
		id := xhsFollowID(author)
		if id == "" || owners[id] {
			continue
		}
		owners[id] = true
		var own []plugin.CatalogCard
		for _, card := range byAuthor[id] {
			nestedOwner, ok := xhsPublishedNoteOwner(card.ID)
			if ok && (nestedOwner == "" || nestedOwner == id) && id == xhsFollowID(card) && (card.ContentKind == "note" || card.ContentKind == "video") {
				own = append(own, card)
			}
		}
		if len(own) > 0 {
			rows = append(rows, own)
		}
	}
	var cards []plugin.CatalogCard
	seen := make(map[string]bool)
	for i := 0; len(rows) > 0; i++ {
		for _, row := range rows {
			card := row[i]
			key := xhsSavedID(card)
			if !seen[key] {
				seen[key] = true
				cards = append(cards, card)
			}
		}
		rows = slices.DeleteFunc(rows, func(row []plugin.CatalogCard) bool { return len(row) <= i+1 })
	}
	return cards
}

func xhsFollowCoverScript(card plugin.CatalogCard) string {
	args, _ := json.Marshal([]string{xhsFollowID(card), card.Title, xhsPublicImageURL(card.PosterURL)})
	return `(([owner,title,image])=>{` + xhsPublishedDOM + `
   if(!owner || !title || !image || !/^(www\.)?(rednote|xiaohongshu)\.com$/.test(location.hostname))return 'unavailable';
   const profile = h => {try {const u=new URL(h,location.href); if(u.origin!==location.origin)return ''; return u.pathname.match(/\/user\/profile\/([0-9a-f]{24})\/?$/i)?.[1].toLowerCase()||'';}catch{return '';}};
   if(gated || guest)return 'gated';
   if(profile(location.href)!==owner || !grid || !active)return 'pending';
   if(!posted)return 'unavailable';
   const asset = h => {try {const u=new URL(h);return u.hostname+u.pathname.split('!')[0]}catch{return ''}};
   const list=items();
   const matches=list.filter(row=>{
     const c=info(row);
     if(!c || c.ambiguous || c.title!==title || asset(c.cover)!==asset(image) || c.byline && profile(c.byline)!==owner)return false;
     const anchor=row.querySelector('a.cover');
     if(!anchor)return false;
     const href=anchor.getAttribute('href');
     if(!href || href==='#')return true;  // a normal JS-handled cover
     try {
       const u=new URL(href,location.href);
       if(u.origin!==location.origin || u.username || u.password)return false;
       if(profile(u.href)===owner)return true;
       const nested=u.pathname.match(/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?user\/profile\/([a-f0-9]{24})\/[a-f0-9]{24}\/?$/i);
       if(nested)return nested[1].toLowerCase()===owner;
       return profile(c.byline)===owner && /^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?(?:explore|discovery\/item)\/[a-f0-9]{24}\/?$/i.test(u.pathname);
     }catch{return false;}
   });
   const key=JSON.stringify([owner,title,image]);
   if(!matches.length){
     // A selected cover may have been on a later page. Scroll this owner's
     // own grid only after the user chose it, and stop at the actual end.
     const now=Date.now();
     let state=window.__myDouyinFollowFind;
     if(!state || state.key!==key || now-state.start>9000){
       state=window.__myDouyinFollowFind={key,start:now,last:0,steps:0};
     }
     if(!list.length) return now-state.start<3000 ? 'pending':'unavailable';
     if(state.steps>=4 && now-state.last>750) return 'unavailable';
     if(state.steps<4 && now-state.last>750){
       list[list.length-1].scrollIntoView({block:'end',behavior:'instant'});state.steps++;state.last=now;
     }
     return 'pending';
   }
   if(matches.length!==1)return 'unavailable';
   delete window.__myDouyinFollowFind;
   const link=matches[0].querySelector('a.cover');if(!link)return 'unavailable';
   if(window.__myDouyinFollowCover===key)return 'clicked';
   window.__myDouyinFollowCover=key;
   setTimeout(()=>{if(window.__myDouyinFollowCover===key)delete window.__myDouyinFollowCover;},4000);
   link.click();return 'clicked';
 })(` + string(args) + `)`
}
