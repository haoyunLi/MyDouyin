package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
)

type xhsDiscoveryDocument interface {
	Page() *mygo.Page
}

type xhsDiscoveryChannel struct {
	Label    string
	Selected bool
}

type xhsDiscoveryPage struct {
	Cards    []plugin.CatalogCard
	Likes    map[string]string
	Channels []xhsDiscoveryChannel
	Status   string
	HasMore  bool
	Account  xhsWebAccount
}

type xhsDiscoverySnapshot struct {
	Cards       []plugin.CatalogCard
	Likes       map[string]string
	Channels    []xhsDiscoveryChannel
	Status, Key string
	HasMore     bool
	Account     struct{ Status, URL, Name, Avatar string }
}

func (s xhsDiscoverySnapshot) page() xhsDiscoveryPage {
	p := xhsDiscoveryPage{Channels: s.Channels, Status: s.Status, HasMore: s.HasMore}
	if len(p.Channels) > 64 {
		p.Channels = p.Channels[:64]
	}
	if s.Account.Status == "ready" && xhsFollowOrigin(s.Account.URL) && xhsProfileID(s.Account.URL) != "" {
		p.Account = xhsWebAccount{Status: "signedin", SelfURL: s.Account.URL, Name: strings.TrimSpace(s.Account.Name), Avatar: xhsPublicImageURL(s.Account.Avatar)}
	} else if s.Account.Status == "signin" {
		p.Account.Status = "guest"
	}
	seen := make(map[string]bool)
	for _, c := range s.Cards {
		id := xhsSavedID(c)
		if id == "" || seen[id] || len(p.Cards) >= 48 || len(c.ID) > 8192 || (c.ContentKind != "video" && c.ContentKind != "note") {
			continue
		}
		seen[id] = true
		c.PosterURL = xhsPublicImageURL(c.PosterURL)
		c.BackdropURL = xhsPublicImageURL(c.BackdropURL)
		if c.PosterURL == "" {
			c.PosterURL, c.BackdropURL = c.BackdropURL, ""
		}
		if xhsProfileID(c.AuthorURL) == "" {
			c.AuthorURL = ""
		}
		c.Playable = c.ContentKind == "video"
		p.Cards = append(p.Cards, c)
		if value := strings.TrimSpace(s.Likes[c.ID]); value != "" && len(value) <= 32 {
			if p.Likes == nil {
				p.Likes = make(map[string]string)
			}
			p.Likes[c.ID] = value
		}
	}
	return p
}

// Reads the already loaded, session-isolated feed. Commit note IDs only after
// Go has received and validated the batch; failed evaluations can be retried.
func xhsReadDiscoveryPage(parent context.Context, view xhsDiscoveryDocument, more bool) (xhsDiscoveryPage, error) {
	result := xhsDiscoveryPage{Status: "unavailable", HasMore: more}
	if view == nil {
		return result, errors.New("小红书发现页尚未打开")
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	reset := !more
	var lastScroll time.Time
	for {
		if xhsFollowOrigin(view.Page().URL()) {
			scroll := more && time.Since(lastScroll) > 230*time.Millisecond
			args, _ := json.Marshal([]any{"read", "", nil, reset, scroll})
			snap, err := xhsDiscoveryEval(ctx, view, string(args))
			if err == nil {
				reset = false
				result = snap.page()
				switch result.Status {
				case "ready":
					if len(result.Cards) == 0 || snap.Key == "" {
						result.Status = "unavailable"
						return result, nil
					}
					ids := make([]string, 0, len(result.Cards))
					for _, c := range result.Cards {
						ids = append(ids, xhsSavedID(c))
					}
					args, _ = json.Marshal([]any{"ack", snap.Key, ids})
					ack, err := xhsDiscoveryEval(ctx, view, string(args))
					if err != nil || ack.Status != "ok" {
						if err == nil && (ack.Status == "signin" || ack.Status == "blocked") {
							return ack.page(), nil
						}
						result.Cards = nil
						result.Likes = nil
						result.Status = "unavailable"
						result.HasMore = true
						return result, err
					}
					return result, nil
				case "end", "empty", "blocked", "signin", "unavailable":
					return result, nil
				case "scrolled":
					lastScroll = time.Now()
				}
			}
		}
		select {
		case <-ctx.Done():
			result.Cards = nil
			result.Status = "unavailable"
			result.HasMore = more
			return result, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func xhsDiscoveryEval(ctx context.Context, view xhsDiscoveryDocument, args string) (xhsDiscoverySnapshot, error) {
	var snap xhsDiscoverySnapshot
	val, err := view.Page().EvalContext(ctx, xhsDiscoveryDOM+"("+args+")")
	if err != nil {
		return snap, err
	}
	body, ok := val.(string)
	if !ok || len(body) > 512*1024 {
		return snap, errors.New("小红书发现页尚未准备好")
	}
	err = json.Unmarshal([]byte(body), &snap)
	return snap, err
}

func xhsChangeDiscoveryChannel(parent context.Context, view xhsDiscoveryDocument, label string) error {
	label = strings.TrimSpace(label)
	if view == nil || label == "" || len(label) > 160 {
		return errors.New("没有这个小红书频道")
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	var clickedAt time.Time
	for {
		if xhsFollowOrigin(view.Page().URL()) {
			op := "select"
			if !clickedAt.IsZero() && time.Since(clickedAt) < 1100*time.Millisecond {
				op = "selected"
			}
			args, _ := json.Marshal([]string{op, label})
			snap, err := xhsDiscoveryEval(ctx, view, string(args))
			if err == nil {
				switch snap.Status {
				case "ok":
					return nil
				case "clicked":
					clickedAt = time.Now()
				case "blocked", "signin", "unavailable":
					return errors.New("小红书暂时无法切换到这个频道")
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(80 * time.Millisecond):
		}
	}
}

// The public card metadata may be an array or a hydrated Vue ref. Match
// a tile by note ID or by its advertised image, never by its grid position.
const xhsCoverResolver = `(() => {
  const state=window.__INITIAL_STATE__ || {};
  const byID=new Map(), byImage=new Map();
  // The placeholder and normal JPEG can both be 640 px wide. The
  // published scene, not naturalWidth, distinguishes the blocky preview.
  const web=s=>typeof s==='string' && /^https?:\/\//i.test(s);
  const preview=s=>/![^/?#]*_prv(?:_|\.|$)/i.test(s.split(/[?#]/,1)[0]);
  const usable=s=>web(s) && !preview(s);
  const array=v=>[v,v?.value,v?._value,v?._rawValue].find(Array.isArray) || [];
  const asset=raw=>{
    if(!raw)return '';
    try {
      const u=new URL(raw);
      return u.hostname+u.pathname.split('!')[0];
    } catch {return ''}
  };
  for(const group of [state.feed?.feeds,state.search?.feeds,state.user?.notes]){
    for(const row of array(group).flat(1)){
      const card=row?.noteCard || row?.note_card || row;
      const cover=card?.cover;
      if(!cover)continue;
      const normal=cover.infoList?.find(v=>v.imageScene==='WB_DFT')?.url;
      const url=[normal,cover.urlDefault].find(usable);
      if(!url)continue;
      if(row.id)byID.set(row.id,url);
      for(const source of [cover.urlPre,cover.urlDefault,url]){
        const key=asset(source);
        if(key)byImage.set(key,url);
      }
    }
  }
  return (img,id)=>{
    const dom=[img?.currentSrc,img?.src,img?.getAttribute('data-src')].filter(web);
    const srcset=img?.getAttribute('data-srcset') || img?.srcset || '';
    const candidates=srcset.split(',').map(s=>s.trim().split(/\s+/))
      .filter(([u,d])=>web(u)&&/^\d+(?:\.\d+)?[wx]$/.test(d))
      .sort((a,b)=>parseFloat(b[1])-parseFloat(a[1]));
    const published=byID.get(id) || dom.map(src=>byImage.get(asset(src))).find(Boolean);
    const offered=[published,...candidates.map(([url])=>url),...dom].filter(web);
    const sources=offered.filter(src=>!preview(src));
    const url=sources[0] || '';
    // Acknowledge the note only after the site replaces its placeholder.
    return {url,fallback:sources.find(src=>src!==url) || '',pending:!url && offered.length>0};
  };
})`

const xhsDiscoveryDOM = `(([op,arg,ids,reset,scroll])=>{
  const emit=(status,fields={})=>JSON.stringify({status,...fields});
  if(!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin))return emit('unavailable');
  const account=` + xhsWebAccountIdentityJS + `;
  const all=(root,q)=>Array.from(root?.querySelectorAll(q)||[]);
  const text=e=>(e?.textContent||'').trim();
  const visible=e=>!!e?.getClientRects().length && !e.closest('[hidden],[aria-hidden="true"]') &&
    getComputedStyle(e).visibility!=='hidden' && getComputedStyle(e).pointerEvents!=='none';
  if (/\/website-login\/error|\/(?:captcha|verify)(?:\/|$)/i.test(location.pathname)) return emit('blocked',{account});
  if (/\/(?:website-login|login)(?:\/|$)/i.test(location.pathname) || all(document,'.xhs-login-modal,.login-container,.login-modal').some(visible))return emit('signin',{account});
  if(!/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?(?:\/|$))?(?:explore\/?)?$/i.test(location.pathname))return emit('unavailable',{account});
  const feed=document.querySelector('.feeds-page,#exploreFeeds');
  const grid=feed?.matches('.feeds-container')?feed:feed?.querySelector('.feeds-container');
  const bar=document.querySelector('.channel-container,#channel-container');
  const tabs=all(bar,'a.channel,button.channel,[role="tab"],.channel').filter(e=>!e.parentElement?.closest('.channel') && visible(e));
  const selected=e=>e.matches('.active,.selected,[aria-selected="true"],[aria-current="page"]');
  const channelID=e=>e?.id || (e?.href && new URL(e.href).searchParams.get('channel_id')) || text(e);
  const channels=tabs.map(e=>({label:text(e).slice(0,40),selected:selected(e)})).filter(t=>t.label).slice(0,64);
  const fields={channels,account};
  const key=location.pathname+'|'+(new URLSearchParams(location.search).get('channel_id')||channelID(tabs.find(selected))||'');
  const stateKey=Symbol.for('mydouyin.discovery.page');
  const state=document[stateKey]||={seen:new Set(),key:'',change:null,account:'',labels:new Map()};
  // The site's hydration can replace a Chinese caption with its English label.
  // Remember only channel IDs observed on this menu in this document.
  for(const tab of tabs)state.labels.set(text(tab),channelID(tab));
  const notePattern=/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?(?:explore|discovery\/item|user\/profile\/[a-f\d]{24})\/([a-f\d]{24})\/?$/i;
  const profilePattern=/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?user\/profile\/[a-f\d]{24}\/?$/i;
  const siteLink=(a,pattern)=>{
    try{if(!a?.getAttribute('href'))return '';const u=new URL(a.href);return u.origin===location.origin && !u.username && !u.password && pattern.test(u.pathname)?u.href:'';}catch{return '';}
  };
  const keyFor=href=>new URL(href).pathname.match(notePattern)[1].toLowerCase();
  const tiles=()=>all(grid,'section.note-item').filter(n=>!n.closest('[hidden],[aria-hidden="true"],template'));
  const tileURL=n=>siteLink(n.querySelector('a.cover[href]'),notePattern);
  if(op==='select'||op==='selected'){
    if(!bar)return emit('pending',fields);
    const tab=tabs.find(e=>text(e)===arg)||tabs.find(e=>channelID(e)===state.labels.get(arg));
    if(!tab)return emit('unavailable',fields);
    if(selected(tab))return emit('ok',fields);
    if(op==='selected')return emit('pending',fields);
    state.change={id:channelID(tab),old:new Set(tiles().map(tileURL).filter(Boolean).map(keyFor)),drained:false};
    tab.click();
    return emit('clicked',fields);
  }
  if(op==='ack'){
    if(state.key!==arg || key!==arg || !Array.isArray(ids))return emit('unavailable');
    for(const id of ids)if(/^[a-f\d]{24}$/i.test(id))state.seen.add(id.toLowerCase());
    return emit('ok');
  }
  const who=account.status==='ready' ? new URL(account.url).pathname.split('/').filter(Boolean).pop() : account.status==='signin'?'guest':'';
  if(!reset && state.account && who && state.account!==who)return emit('unavailable',fields);
  if(who)state.account=who;
  if(reset||state.key!==key){state.seen.clear();state.key=key;}
  if(!feed)return emit('pending',fields);
  const notice=(selector,pattern)=>all(feed,selector).some(e=>visible(e)&&pattern.test(text(e)));
  if(notice('.error .message,[role="alert"]',/访问受限|安全验证|verify|verification/i))return emit('blocked',fields);
  if(notice('.error .message,[role="alert"]',/\S/))return emit('unavailable',{...fields,hasMore:true});
  const nodes=tiles();
  const links=nodes.map(tileURL);
  const change=state.change;
  if(change){
    if(!tabs.some(t=>selected(t) && channelID(t)===change.id))return emit('pending',fields);
    if(!links.some(Boolean))change.drained=true;
    if(!change.drained && !links.some(h=>h&&!change.old.has(keyFor(h))))return emit('pending',fields);
    if(links.some(Boolean))state.change=null;
  }
  const end=notice('.end,.end-container,.no-more,.no-more-data,.bottom-text,[role="status"]',/^(?:没有更多(?:内容|笔记|了)?|已经到底了|没有更多了|no more(?: notes| results| content)?|you.re all caught up)[。.!！]?$/i);
  const empty=notice('.empty,.empty-container,.empty-state,.empty-text,[role="status"]',/^(?:暂无(?:内容|笔记|数据)|还没有笔记|no (?:notes|posts|results)(?: yet)?)[。.!！]?$/i);
  if(!links.some(Boolean) && empty)return emit('empty',fields);
  if(!grid)return emit('pending',fields);
  const coverFor=` + xhsCoverResolver + `();
  const cards=[],likes={},batch=new Set();
  let extra=false;
  for(let i=0;i<nodes.length;i++){
    const n=nodes[i],id=links[i];
    if(!id)continue;
    const stable=keyFor(id);
    if(state.seen.has(stable)||batch.has(stable))continue;
    if(cards.length>=48){extra=true;break;}
    const cover=n.querySelector('a.cover'), image=cover?.querySelector('img'), by=n.querySelector('a.author');
    const remarks=text(by?.querySelector('.name'))||text(by);
    const title=text(n.querySelector('.title'))||cover?.getAttribute('aria-label')||image?.alt||'';
    const artwork=coverFor(image,stable);
    if(artwork.pending){extra=true;continue;}
    if(!title && !artwork.url)continue;
    const rect=cover.getBoundingClientRect(), laidOut=rect.width>=8 && rect.height>=8 && getComputedStyle(cover).visibility!=='hidden';
    const w=laidOut?rect.width:(Number(n.getAttribute('data-width'))||image?.naturalWidth||0);
    const h=laidOut?rect.height:(Number(n.getAttribute('data-height'))||image?.naturalHeight||0);
    const count=text(n.querySelector('.footer .like-wrapper .count'));
    if(/^[\d.,]+\s*[万萬亿億kKmMbB]?\+?$/.test(count))likes[id]=count;
    const video=!!cover?.querySelector('.play-icon,video');
    batch.add(stable);
    cards.push({id,title:title.slice(0,220),remarks:remarks.slice(0,120),author_url:siteLink(by,profilePattern),
      poster_url:artwork.url,backdrop_url:artwork.fallback,poster_aspect_ratio:w>0&&h>0?w/h:0,playable:video,content_kind:video?'video':'note'});
  }
  if(cards.length)return emit('ready',{...fields,key,cards,likes,hasMore:!end||extra});
  if(end && !extra)return emit('end',fields);
  if(scroll){
    let n=grid.parentElement;
    while(n && n!==document.body && !(n.scrollHeight>n.clientHeight+1 && /auto|scroll/.test(getComputedStyle(n).overflowY)))n=n.parentElement;
    const scroller=n && n!==document.body?n:document.scrollingElement;
    if(scroller && scroller.scrollTop+scroller.clientHeight<scroller.scrollHeight-1){
      scroller.scrollTop+=Math.max(240,Math.floor(scroller.clientHeight*0.9));
      return emit('scrolled',fields);
    }
  }
  return emit('pending',fields);
})`
