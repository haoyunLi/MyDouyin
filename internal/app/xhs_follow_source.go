package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
)

// This short-lived result belongs to the current website session. It is never
// written to disk or combined with the app's local follows.
//
//go:embed xhs_follow_response.js
var xhsFollowResponse string

type xhsFollowSource struct {
	Status  string
	SelfURL string
	FeedURL string
	Authors []plugin.CatalogCard
	Partial bool
}

type xhsFollowSnapshot struct {
	Status  string               `json:"status"`
	SelfURL string               `json:"self"`
	FeedURL string               `json:"feed"`
	Authors []plugin.CatalogCard `json:"authors"`
	Count   string               `json:"count"`
	Inline  bool                 `json:"inline"`
	Moved   bool                 `json:"moved"`
}

func xhsFollowOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch u.Hostname() {
	case "rednote.com", "www.rednote.com", "xiaohongshu.com", "www.xiaohongshu.com":
		return true
	}
	return false
}

// The homepage's own "Me" link identifies the account. Merely visiting an
// arbitrary author's public profile is insufficient, even if it has a Following
// counter. A separate view uses the existing first-party distribution of login
// state provided by WebKit; no credentials or cookies are copied.
func (a *app) xhsReadFollowSource(parent context.Context, session *mygo.Session, home ...string) (xhsFollowSource, error) {
	result := xhsFollowSource{Status: "unavailable"}
	if a.win == nil || session == nil {
		return result, errors.New("小红书登录窗口不可用")
	}
	ctx, cancel := context.WithTimeout(parent, 18*time.Second)
	defer cancel()
	view, err := a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{Untrusted: true, Session: session, PreloadScript: xhsFollowResponse}})
	if err != nil {
		return result, err
	}
	defer view.Destroy()
	if attach, ok := parent.Value(xhsViewportContextKey{}).(func(*mygo.WebView) func()); ok {
		defer attach(view)()
	}
	browser := view.Page()
	browser.SetAudioMuted(true)
	browser.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL != "about:blank" && !xhsFollowOrigin(e.URL) {
			e.PreventDefault()
		}
	})
	start := xhsFollowHome(home...)
	if len(home) > 1 && xhsFollowOrigin(home[1]) && xhsProfileID(home[1]) != "" {
		result.SelfURL = home[1]
		start = home[1]
	}
	if err := xhsLoadDiscoveryDocument(ctx, view, start); err != nil {
		return result, err
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	opened, moves := false, 0
	guestSince := time.Time{}
	var probe string
	var probeDeadline time.Time
	for {
		select {
		case <-ctx.Done():
			return xhsFollowSource{Status: "unavailable"}, ctx.Err()
		case <-tick.C:
		}
		if !xhsFollowOrigin(browser.URL()) {
			continue
		}
		if probe != "" && time.Now().After(probeDeadline) {
			probe = ""
			if err := browser.LoadURL(result.SelfURL); err != nil {
				return result, err
			}
			continue
		}
		args, _ := json.Marshal([]any{xhsProfileID(result.SelfURL), opened, moves < 4, probe})
		val, err := browser.EvalContext(ctx, xhsFollowReadPage+"("+string(args)+")")
		if err != nil {
			continue
		}
		body, _ := val.(string)
		var snap xhsFollowSnapshot
		if len(body) > 512*1024 || json.Unmarshal([]byte(body), &snap) != nil {
			continue
		}
		if snap.Status != "signin" {
			guestSince = time.Time{}
		}
		switch snap.Status {
		case "signin", "unavailable":
			if snap.Status == "signin" && (guestSince.IsZero() || time.Since(guestSince) < 1300*time.Millisecond) {
				if guestSince.IsZero() {
					guestSince = time.Now()
				}
				continue
			}
			return xhsFollowSource{Status: snap.Status}, nil
		case "self":
			if result.SelfURL != "" || xhsProfileID(snap.SelfURL) == "" || !xhsFollowOrigin(snap.SelfURL) {
				return xhsFollowSource{Status: "unavailable"}, nil
			}
			result.SelfURL = snap.SelfURL
			target := result.SelfURL
			if snap.Inline && xhsFollowOrigin(snap.FeedURL) {
				probe = snap.FeedURL
				probeDeadline = time.Now().Add(5 * time.Second)
				continue
			}
			if xhsFollowOrigin(snap.FeedURL) {
				probe, target = snap.FeedURL, snap.FeedURL
				probeDeadline = time.Now().Add(5 * time.Second)
			}
			if err := browser.LoadURL(target); err != nil {
				return result, err
			}
		case "feed":
			if probe != "" && snap.FeedURL == probe && xhsProfileID(snap.SelfURL) == xhsProfileID(result.SelfURL) {
				return xhsFollowSource{Status: "feed", SelfURL: result.SelfURL, FeedURL: probe}, nil
			}
		case "opened":
			opened = true
		case "empty":
			if xhsProfileID(snap.SelfURL) != "" && xhsProfileID(snap.SelfURL) == xhsProfileID(result.SelfURL) {
				return xhsFollowSource{Status: "empty", SelfURL: result.SelfURL}, nil
			}
		case "ready":
			if !result.addFollowBatch(snap) {
				return xhsFollowSource{Status: "unavailable"}, nil
			}
			if !result.Partial || !snap.Moved || moves >= 4 || len(result.Authors) >= 128 {
				return result, nil
			}
			moves++
		}
	}
}

func xhsFollowHome(inputs ...string) string {
	for _, raw := range inputs {
		if !xhsFollowOrigin(raw) {
			continue
		}
		u, _ := url.Parse(raw)
		if u.Hostname() == "xiaohongshu.com" || u.Hostname() == "www.xiaohongshu.com" {
			return u.Scheme + "://" + u.Host + "/explore"
		}
		return u.Scheme + "://" + u.Host + "/zh"
	}
	return xhsWebHome
}

func (s *xhsFollowSource) addFollowBatch(snap xhsFollowSnapshot) bool {
	self := xhsProfileID(s.SelfURL)
	if self == "" || self != xhsProfileID(snap.SelfURL) {
		return false
	}
	seen := map[string]bool{self: true}
	for _, a := range s.Authors {
		seen[xhsProfileID(a.AuthorURL)] = true
	}
	for _, a := range snap.Authors {
		id := xhsProfileID(a.AuthorURL)
		name := strings.TrimSpace(a.Remarks)
		if id == "" || seen[id] || name == "" || len(name) > 480 || len(s.Authors) >= 128 {
			continue
		}
		seen[id] = true
		s.Authors = append(s.Authors, plugin.CatalogCard{AuthorURL: a.AuthorURL, Remarks: name, PosterURL: xhsPublicImageURL(a.PosterURL)})
	}
	if len(s.Authors) == 0 {
		return false
	}
	s.Status = "ready"
	s.Partial = snap.Count != strconv.Itoa(len(s.Authors))
	return true
}

// A synchronous expression for the current first-party page. Both the toolbar
// and the read-only following view identify self from the site's navigation.
const xhsWebAccountIdentityJS = `(() => {
  const empty = status => ({status,url:'',name:''});
  if (!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin)) return empty('unknown');
  const clean = v => (v || '').replace(/\s+/g,' ').trim();
  const own = /^(?:我|我的|个人主页|個人主頁|我的主页|我的主頁|me|profile|my profile)$/i;
  const selectors = '.side-bar a[href],.channel-list a[href],.bottom-menu a[href],nav a[href],[role="navigation"] a[href]';
  const slot = '.bottom-menu > .channel-list > .side-bar-component,.side-bar > .channel-list > .channel-list-content > .side-bar-component';
  const ids = new Set();
  let self, selfID;
  for (const a of document.querySelectorAll(selectors)) {
    if (a.closest('.note-item,.user-page,.note-detail-mask,[role="dialog"]')) continue;
    const labeled=[a.title, a.getAttribute('aria-label'), a.textContent, a.querySelector('.channel,.text')?.textContent].some(t=>own.test(clean(t)));
    // The narrow official bottom bar can show only the avatar. Accept its
    // profile link only from the primary account slot, never from feed bylines.
    const avatarSlot=a.closest(slot);
    if (!labeled && !(avatarSlot && a.querySelector('img') && avatarSlot.querySelectorAll('a[href]').length===1)) continue;
    const u = new URL(a.href);
    const match = u.pathname.match(/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?user\/profile\/([a-f\d]{24})\/?$/i);
    if (u.origin !== location.origin || u.username || u.password || !match) continue;
    ids.add(match[1].toLowerCase()); self = a; selfID=match[1];
  }
  if (ids.size>1) return empty('unknown');
  const viewer=window.__INITIAL_STATE__?.user;
  const info=viewer?.loggedIn===true ? viewer.userInfo : null;
  const viewerID=/^[a-f0-9]{24}$/i.test(info?.userId || '') ? info.userId : '';
  if (viewerID && selfID && viewerID.toLowerCase() !== selfID.toLowerCase()) return empty('unknown');
  if (viewerID && !self) {
    const prefix=location.pathname.match(/^\/([a-z]{2}(?:-[a-z]{2,4})?)(?:\/|$)/i)?.[0]?.replace(/\/$/,'') || '';
    return {status:'ready',url:location.origin+prefix+'/user/profile/'+viewerID,name:clean(info.nickname || info.nickName).slice(0,120),avatar:info.avatar || info.images || ''};
  }
  if (!self) {
    const visible=e=>!!e?.getClientRects().length && getComputedStyle(e).visibility!=='hidden' && getComputedStyle(e).pointerEvents!=='none';
    if (Array.from(document.querySelectorAll('.xhs-login-modal,.login-container,.login-modal')).some(visible)) return empty('unknown');
    const prompt=document.querySelector('header input.search-input');
    const guestSearch=visible(prompt) && /登录探索|登入探索|log in to explore|sign in to explore/i.test(prompt.placeholder);
    const login=Array.from(document.querySelectorAll('.side-bar a.login-btn[href],.bottom-menu a.login-btn[href],.side-bar a.xhs-sidebar-login-link[href]')).some(a=>{
      const u=new URL(a.href);
      return u.origin===location.origin && /\/login\/?$/.test(u.pathname) && (visible(a)||guestSearch);
    });
    return empty(login ? 'signin' : 'unknown');
  }
  const same = location.pathname.replace(/\/$/,'').endsWith('/user/profile/'+selfID);
  const el = self.querySelector('.name,.user-name,.nickname') ||
    (same && document.querySelector('.user-page .user-info .user-name'));
  const img=(same && document.querySelector('.user-page .user-avatar img,.user-page img.user-avatar,.user-page .avatar-wrapper img')) || self.querySelector('img');
  const name=clean(info?.nickname || info?.nickName || el?.textContent || img?.alt || self.querySelector('.channel')?.textContent);
  return {status:'ready',url:self.href,avatar:img?.currentSrc || img?.src || info?.avatar || info?.images || '', name:own.test(name)||/^(头像|avatar)$/i.test(name)?'':name.slice(0,120)};
})()`

const xhsFollowReadPage = `(([expected, opened, scroll, probe]) => {
  const out = (status, data = {}) => JSON.stringify({status, ...data});
  const all = (e,s) => Array.from(e?.querySelectorAll(s) || []);
  const text = e => (e?.textContent || '').replace(/\s+/g,' ').trim();
  const visible = e => !!e?.getClientRects().length && !e.closest('[hidden],[aria-hidden="true"]') &&
    getComputedStyle(e).visibility !== 'hidden' && getComputedStyle(e).display !== 'none';
  const profile = raw => {
    try {
      const u = new URL(raw, location.href);
      if (u.protocol !== 'https:' || u.origin !== location.origin || u.username || u.password || u.port) return '';
      return u.pathname.match(/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?user\/profile\/([a-f\d]{24})\/?$/i)?.[1]?.toLowerCase() || '';
    } catch { return ''; }
  };
  if (!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin)) return out('unavailable');
  if (/\/website-login\/error|\/(?:captcha|verify)(?:\/|$)/i.test(location.pathname)) return out('unavailable');
  if (/\/(?:website-login|login)(?:\/|$)/i.test(location.pathname) ||
      all(document,'.xhs-login-modal,.login-container,.login-modal').some(visible)) return out('signin');
  const blocked=all(document,'.reds-toast,.toast,[role="alert"],.user-page .error .message,.reds-modal .error .message').some(e=>visible(e) &&
    /关注列表不可见|关注列表已隐藏|关注列表.*仅自己可见|未连接到服务器|访问受限|following list is private|unable to connect|connection failed/i.test(text(e)));
  if (blocked) return out('unavailable');
  const account = ` + xhsWebAccountIdentityJS + `;
  if (account.status !== 'ready') return out(account.status === 'signin' ? 'signin' : 'pending');
  const self = account.url;
  const channels=all(document,'.channel-container a[href],[role="tablist"] a[href]');
  const followTab=channels.find(e=>{
    if (!visible(e) || !/^(关注|關注|following)$/i.test(text(e))) return false;
    const u=new URL(e.href);
    if (u.origin!==location.origin || /\/user\/profile\//i.test(u.pathname)) return false;
    return /(?:^|\/)follow(?:ing|feed)?\/?$/i.test(u.pathname) ||
      ['channel_id','channel','tab'].some(k=>/follow/i.test(u.searchParams.get(k)||''));
  });
  const inline=all(document,'.channel-container .channel,[role="tablist"] [role="tab"]').find(t=>visible(t)&&/^(关注|關注|following)$/i.test(text(t)));
  if (!expected) return out('self',{self,feed:followTab?.href || (inline?location.href:''),inline:!followTab && !!inline});
  if (profile(self) !== expected) return out('unavailable');
  if (probe) {
    const feed = document.querySelector('.feeds-page,[role="tabpanel"]');
    const tab=followTab || inline;
    if (inline && !followTab && !inline.matches('.active,.selected,[aria-selected="true"],[aria-current="page"]') && !document.__myDouyinFollowingClick){
      document.__myDouyinFollowingClick=new Set(all(feed,'a.cover[href]').map(a=>a.href));inline.click();return out('pending');
    }
    if (!tab || (followTab && (location.href!==probe || followTab.href!==probe)) ||
        !tab.matches('.active,.selected,[aria-selected="true"],[aria-current="page"]') ||
        !feed || feed.querySelector('.recommend-list,.recommended-notes,.suggested-posts,.error')) return out('pending');
    const notes = all(feed,'section.note-item a.cover[href]').filter(a=>visible(a) && /\/(?:discovery\/item|explore|user\/profile\/[a-f\d]{24})\/[a-f\d]{24}\/?$/i.test(new URL(a.href).pathname));
    if(document.__myDouyinFollowingClick && !notes.some(n=>!document.__myDouyinFollowingClick.has(n.href)))return out('pending');
    return notes.length ? out('feed',{self,feed:probe}) : out('pending');
  }
  const owner = profile(location.href);
  if (owner && owner !== expected) return out('unavailable');
  const direction = value => /^(?:关注|關注|我关注的|我關注的|我的关注|我的關注|关注列表|關注列表|following|my following|accounts you follow|people you follow)$/i.test(
    String(value || '').replace(/^\s*[\d,.万萬kK+]+\s*|\s*[（(]?[\d,.万萬kK+]+[）)]?\s*$/g,'').trim());
  const info = document.querySelector('.user-page .user-interactions,#userPageContainer .user-interactions');
  const label = all(info,'.shows,.label').find(e=>direction(text(e)) || /^follow$/i.test(text(e)));
  const counter = label?.parentElement;
  const count = text(counter?.querySelector('.count')).replace(/[,，]/g,'');
  if (!opened) {
    if (!owner || owner !== expected || !counter || !visible(counter)) return out('pending');
    if (count === '0') return out('empty',{self});
    // Regional profile buttons can appear before the client attaches their handlers.
    if (counter.matches('.clickable[role="button"]')) {
      const since=document.__myDouyinFollowReady ||= Date.now();
      if (document.readyState!=='complete' || Date.now()-since<1000) return out('pending');
    }
    document.__myDouyinFollowAttempt=Date.now();counter.click();
    return out('opened');
  }
  // Require the explicit Following direction in the opened panel. Two adjacent
  // tabs labelled Following / Followers must be disambiguated by selected state.
  const roots = all(document,'[role="dialog"],[role="tabpanel"],.reds-dialog,.reds-modal,.reds-drawer,.xhs-relation-panel,.following-list,.following-page,.relation-list,.follow-list,.user-list-container').filter(visible);
  const tabDirection = e=>{
    const tabs=all(e,'[role="tab"],.xhs-panel-tab,.reds-tab-item,.tab-item').filter(visible);
    if (!tabs.length) return null;
    const active=tabs.filter(t=>t.matches('[aria-selected="true"],.active,.selected'));
    return active.length===1 && direction(text(active[0]));
  };
  // WebKit can suspend the opening transition in an offscreen document.
  // The site's open dialog and selected Following tab identify the list once
  // its ordinary self-followings response and matching rows have arrived.
  const mounted=e=>!!e?.getClientRects().length && !e.closest('[hidden],[aria-hidden="true"]');
  const relationPanel=owner===expected && opened && document.__myDouyinFollowingRows?.size>0 &&
    all(document,'.reds-modal-open .xhs-relation-panel').find(e=>{
      const tabs=all(e,'.xhs-panel-tabs .xhs-panel-tab.active').filter(mounted);
      return mounted(e) && tabs.length===1 && direction(text(tabs[0])) && !!e.querySelector('.xhs-following-list');
    });
  const panel = relationPanel || roots.find(e=>{
    if (roots.some(parent=>parent!==e && parent.contains(e) && tabDirection(parent)===false)) return false;
    const selected=tabDirection(e);
    if (selected!==null) return selected;
    const title=e.getAttribute('aria-label') || text(e.querySelector('h1,h2,h3,[role="heading"],.dialog-title,.modal-title,.header-title,.title'));
    return direction(title);
  });
  if (!panel) {
    const attempt=document.__myDouyinFollowAttempt;
    if (owner===expected && attempt && Date.now()-attempt>2600 && !document.__myDouyinFollowRetried && counter?.matches('.clickable[role="button"]') &&
      !all(document,'.reds-modal,[role="dialog"],.xhs-relation-panel').some(visible)) {
      document.__myDouyinFollowRetried=true;counter.click();
    }
    return out('pending');
  }
  const panels=all(panel,'[role="tabpanel"]').filter(visible);
  const scope=panels.length===1?panels[0]:panel;
  if (panels.length>1) return out('unavailable');
  const saved=[];
  const ids=new Set();
  const ignore='.note-item,[class*="recommend" i],[class*="suggested" i]';
  const relation=/^(已关注|已關注|互相关注|互相關注|相互关注|相互關注|following|friends|mutuals?|unfollow)$/i;
  const anchors=all(scope,'a[href]').filter(a=>profile(a.href) && visible(a) && !a.closest(ignore));
  let firstRow;
  const rendered=all(scope,'.xhs-following-list .xhs-following-scroll > .xhs-relation-item').filter(relationPanel?mounted:visible);
  const canonical=raw=>{try{return new URL(raw,location.href).pathname.split('!')[0]}catch{return ''}};
  for(const row of rendered){
    const name=text(row.querySelector('.xhs-relation-name'));
    const img=row.querySelector('img.xhs-relation-avatar-img'),avatar=img?.currentSrc||img?.src||'';
    if(!name || row.closest(ignore))continue;
    const names=Array.from(document.__myDouyinFollowingRows?.values()||[]).filter(u=>u.name===name || u.remark===name);
    const matches=names.length===1?names:names.filter(u=>avatar && u.avatar && canonical(avatar)===canonical(u.avatar));
    if (matches.length!==1 || ids.has(matches[0].id) || matches[0].id===expected)continue;
    const u=new URL(self);u.pathname=u.pathname.replace(/[^/]+\/?$/,matches[0].id);u.search='';u.hash='';
    ids.add(matches[0].id);saved.push({author_url:u.href,remarks:name,poster_url:avatar});firstRow ||= row;
  }
  for (const a of anchors) {
    const id=profile(a.href);
    if (id===expected || ids.has(id) || saved.length>=128) continue;
    let row=a.parentElement, matched=false;
    for (let i=0; row && row!==scope && i<5; i++,row=row.parentElement) {
      if (new Set(all(row,'a[href]').map(x=>profile(x.href)).filter(Boolean)).size!==1) break;
      const buttons=all(row,'button,[role="button"],.follow-btn,.follow-button,.follow-status,.xhs-follow-action-btn');
      if (buttons.some(b=>visible(b) && [text(b), b.getAttribute('aria-label')].some(v=>relation.test(v||'')))) {matched=true;break;}
    }
    if (!matched) {
      // Some official lists omit relationship buttons. A member of the sole,
      // explicitly selected Following list is valid if it has no contrary CTA.
      const member=a.closest('li,[role="listitem"]'), list=member?.parentElement;
      if (!member || !list || !scope.contains(list) || !list.matches('ul,ol,[role="list"],.following-list,.follow-list') ||
          !(list===scope || direction(list.getAttribute('aria-label')) || list.parentElement===scope) ||
          member.querySelector('button,[role="button"],.follow-button,.follow-btn,.follow-status') ||
          list.querySelector('h2,h3,[role="heading"],.recommend,.suggested-users') ||
          new Set(all(member,'a[href]').map(x=>profile(x.href)).filter(Boolean)).size!==1) continue;
      row=member;
    }
    const name=text(row.querySelector('.nickname,.user-name,.name,.user-nickname')) ||
      all(row,'a[href]').filter(x=>profile(x.href)===id).map(x=>text(x)||x.title).find(Boolean);
    if (!name) continue;
    ids.add(id);
    saved.push({author_url:a.href,remarks:name.slice(0,120),poster_url:row.querySelector('img')?.src || ''});
    firstRow ||= row;
  }
  if (!saved.length) {
    const empty=all(scope,'.empty,.empty-state,.empty-container,.empty-text,[role="status"]').some(e=>visible(e) &&
      /^(?:暂(?:时)?无关注(?:的用户)?|暂无关注的人|还没有关注(?:任何人|任何用户)?|还没有关注的人|尚未关注任何人|no following(?: yet)?|you (?:aren't|aren’t|are not) following anyone(?: yet)?|no accounts followed)[。.!！]?$/i.test(text(e)));
    if (empty && count && count!=='0') return out('unavailable');
    return out(empty?'empty':'pending',{self});
  }
  let moved=false;
  if (scroll && String(saved.length)!==count) {
    for (let n=firstRow?.parentElement; n && panel.contains(n); n=n.parentElement) {
      if (n.clientHeight>60 && /auto|scroll/.test(getComputedStyle(n).overflowY) && n.scrollTop+n.clientHeight+8<n.scrollHeight) {
        const top=n.scrollTop; n.scrollTop+=Math.ceil(n.clientHeight*0.85); moved=n.scrollTop>top; break;
      }
    }
  }
  return out('ready',{self,authors:saved,count,moved});
})`
