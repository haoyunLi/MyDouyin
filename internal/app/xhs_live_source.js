((coverResolver, [kind, expected, query, owner, op, arg, actor, account]) => {
  const result = (status, value = {}) => JSON.stringify({status, ...value})
  const all = (el, selector) => Array.from(el?.querySelectorAll(selector) || [])
  const text = el => (el?.innerText || el?.textContent || '').trim()
  const visible = el => !!el?.getClientRects().length && !el.closest('[hidden],[aria-hidden="true"]') && getComputedStyle(el).visibility !== 'hidden'
  const first = (el, selector) => all(el, selector).find(visible)
  const profile = /\/user\/profile\/([a-f0-9]{24})\/?$/i
  const note = /\/(?:discovery\/item|explore|search_result|user\/profile\/[a-f0-9]{24})\/([a-f0-9]{24})\/?$/i
  const link = (url, pattern) => {
    try { const u = new URL(url, location.href); return url && u.origin === location.origin && pattern.test(u.pathname) ? u.href : '' } catch { return '' }
  }
  const meta = key => document.querySelector('meta[property="'+key+'"]')?.content || ''
  const gate = first(document,'.xhs-login-modal,.login-container,.login-modal')
  if (/\/(?:captcha|verify|website-login\/error)(?:\/|$)/i.test(location.pathname)) return result('blocked')
  if (gate || /\/(?:website-login|login)(?:\/|$)/i.test(location.pathname)) return result('signin')
  const self = account.status === 'ready' ? new URL(account.url).pathname.match(profile)?.[1] : ''
  if ((kind === 'following' || kind === 'mine') && (!self || self !== owner))
    return result(account.status === 'signin' ? 'signin' : self ? 'changed' : 'pending')
  const image = img => img?.currentSrc || img?.getAttribute('data-src') || img?.src || ''
  const followButton = root => first(root,'.note-detail-follow-btn button,.follow-button,.follow-btn,button.follow')
  const follows = el => !!el && /已关注|已關注|互相关注|互相關注|following|friends/i.test(text(el))
  if (op && ['like','save','follow','commentOpen','commentFill','comment'].includes(op) && actor && self && actor !== self) return result('changed')
  if (kind === 'note') {
    const id = location.pathname.match(note)?.[1]
    if (!id || (expected && expected !== id)) return result('pending')
    const root = document.querySelector('#noteContainer,.note-detail-mask .note-container,article')
    const title = text(root?.querySelector('#detail-title,.note-content .title')) || meta('og:title')
    const description = text(root?.querySelector('#detail-desc,.note-content .desc')) || meta('og:description')
    if (!root && !title && !description) return result('pending')
    const media = root?.querySelector('.media-container,.media-wrapper,.note-slider,.swiper-container') || root
    const vid = root?.querySelector('video')
    const author = root?.querySelector('.author-wrapper .info a.name[href],.author-container a.name[href],a[rel="author"],.author-wrapper .info .avatar-container a[href]')
    const noteBar = selector => all(root,selector).find(e=>visible(e) && !e.closest('.comment-item,.comments-list,.comments-el,.comments-container'))
    const actions = noteBar('.interactions.engage-bar') || noteBar('.engage-bar') || noteBar('.interactions')
    const editor = () => first(actions,'[contenteditable="true"],textarea.comment-input')
    const opener = () => first(actions,'.input-box,.content-input,.comment-input')
    const like = first(actions,'.like-wrapper'), save = first(actions,'.collect-wrapper'), follow = followButton(root)
    const selected = (el,pattern) => el?.getAttribute('aria-pressed')==='true' || pattern.test(el?.querySelector('use')?.getAttribute('xlink:href') || el?.querySelector('use')?.getAttribute('href') || '')
    const commentsRoot = root?.querySelector('.comments-el,.comments-container,.comments-list')
    if (op) {
      if (!self && op!=='moreComments') return result('signin')
      const buttons = {like,save,follow,moreComments: first(commentsRoot,'.show-more,.load-more')}
      if (op === 'commentOpen') {
        const box = editor() || opener()
        if (!box || !arg.trim()) return result('unavailable')
        box.click()
      } else if (op === 'commentFill') {
        const input = editor()
        if (!input) return result('pending')
        input.focus()
        if (input.isContentEditable) input.textContent = arg
        else Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,'value').set.call(input,arg)
        input.dispatchEvent(new Event('input',{bubbles:true}))
      } else if (op === 'comment') {
        const input = editor(), submit = first(actions,'.publishBtn,.submit-btn,.send-btn,button.submit')
        if (!input || (input.isContentEditable ? input.textContent : input.value) !== arg) return result('unavailable')
        if (!submit || submit.disabled || submit.classList.contains('gray') || submit.getAttribute('aria-disabled')==='true') return result('pending')
        submit.click()
      } else if (buttons[op]) buttons[op].click()
      else return result('unavailable')
      return result('acted')
    }
    const slides = all(media,'.swiper-slide').map((s,i)=>({n:Number(s.getAttribute('data-swiper-slide-index') ?? i), url:image(s.querySelector('img.note-slider-img,img'))})).sort((a,b)=>a.n-b.n)
    let photos = slides.length ? slides.map(s=>s.url) : all(media,'img.note-slider-img,.note-image img').map(image)
    if (!photos.some(Boolean)) photos.push(...all(document,'meta[property="og:image"]').map(e=>e.content))
    const published = window.__INITIAL_STATE__?.note?.noteDetailMap?.[id]?.note
    if(published?.noteId===id && Array.isArray(published.imageList) && !vid){
      const album=published.imageList.map((p,i)=>p.infoList?.find(v=>v.imageScene==='WB_DFT')?.url||p.urlDefault||photos[i]||p.url)
      if(album.length && album.every(Boolean))photos=album
    }
    const streams = published?.noteId === id ? published.video?.media?.stream : null
    const videos = [vid?.currentSrc,vid?.src,vid?.querySelector('source')?.src,meta('og:video:secure_url'),meta('og:video'),meta('og:video:url')]
    // The site can group renditions by codec or by an opaque rendition family.
    // Use only the player URLs the current page supplies for this exact note.
    for (const tracks of [streams?.h264,...Object.values(streams || {})]) {
      if (!Array.isArray(tracks) || vid?.mediaKeys) continue
      for (const track of tracks) videos.push(track.masterUrl,...(Array.isArray(track.backupUrls)?track.backupUrls:[]))
    }
    const comments = all(commentsRoot,'.comment-item').slice(0,150).map(c=>{
      const own = sel => all(c,sel).find(e=>e.closest('.comment-item')===c)
      const by = own('.author a.name,.author .name'), face = own('.avatar a[href]')
      return {id:c.id,name:text(by),body:text(own('.content,.note-text')),url:link(by?.href,profile)||link(face?.href,profile),
        avatar:image(own('.avatar img')),stamp:text(own('.date')),reply:!!c.parentElement?.closest('.comment-item,.reply-container,.sub-comment-list') || c.classList.contains('sub-comment-item')}
    }).filter(c=>c.body)
    return result('ready',{url:location.href,title,description,author:text(author)||published?.user?.nickname||'',authorAvatar:image(root?.querySelector('.author-wrapper .info .avatar-container img,.author-container .avatar img')),authorURL:link(author?.href,profile),photos:[...new Set(photos.filter(Boolean))].slice(0,40),videos:vid?.mediaKeys?[]:[...new Set(videos.filter(Boolean))],comments,canMoreComments:!!first(commentsRoot,'.show-more,.load-more'),canLike:!!like,canSave:!!save,canFollow:!!follow,canComment:!!(editor() || opener()),liked:selected(like,/#(?:liked|like-filled|red-like)$/i),saved:selected(save,/#(?:collected|collect-filled)$/i),followed:follows(follow),likeCount:text(like?.querySelector('.count')),saveCount:text(save?.querySelector('.count'))})
  }
  let root, name='',avatar='',bio='', follow, tabs=[], users=[]
  if (kind === 'profile' || kind === 'mine') {
    if (location.pathname.match(profile)?.[1] !== expected) return result('pending')
    const page = document.querySelector('.user-page,#userPageContainer')
    if (!page) return result('pending')
    name = text(page.querySelector('.user-name,.nickname'))
    avatar = image(page.querySelector('.user-avatar img,img.user-avatar,.avatar-wrapper img'))
    bio = text(page.querySelector('.user-desc,.user-description'))
    follow = followButton(page.querySelector('.user-info,.user-content') || page)
    const primary = all(page,'.reds-tab-item.sub-tab-list').filter(visible)
    const tabEls = primary.length ? primary : all(page,'.reds-tabs-list .reds-tab-item,[role="tab"]').filter(visible)
    tabs = tabEls.map(el=>({label:text(el),selected:el.matches('.active,[aria-selected="true"]')})).filter(t=>t.label)
    if (op === 'tab') {const el=tabEls.find(t=>text(t)===arg); if(!el)return result('unavailable'); (el.querySelector('.reds-tab-item-text,.reds-tab-item-label,span')||el).click();return result('acted')}
    if (op === 'follow') {if(!self)return result('signin'); if(!follow)return result('unavailable'); follow.click();return result('acted')}
    const selectedTab=tabs.find(t=>t.selected)?.label || ''
    let selector='[role="tabpanel"],.feeds-container'
    if (/^(笔记|作品|notes?|posts?)$/i.test(selectedTab)) selector='#userPostedFeeds'
    if (/^(收藏|saved|collections?|favorites?)$/i.test(selectedTab)) selector='#userCollectFeeds,#userCollectedFeeds'
    if (/^(赞过|喜欢|liked|likes)$/i.test(selectedTab)) selector='#userLikedFeeds,#userLikeFeeds'
    // Regional profiles lay the three panels out horizontally. Offscreen
    // panels still have client rects, even when they contain another tab's notes.
    const panes=all(page,'.feeds-tab-container .transform-container > .tab-content-item')
    const selectedIndex=tabEls.findIndex(el=>el.matches('.active,[aria-selected="true"]'))
    if(primary.length && panes.length===primary.length && selectedIndex>=0){
      root=panes[selectedIndex].querySelector('.feeds-container') || panes[selectedIndex]
    } else {
      root=first(page,selector) || first(page,'[role="tabpanel"]:not([hidden]),.tab-content-item:not(.static-layout) .feeds-container')
      if(!root && tabEls.length<=1)root=first(page,'.feeds-container')
    }
  } else if (kind === 'search') {
    const term = new URLSearchParams(location.search).get('keyword') || document.querySelector('header input.search-input')?.value
    if (term !== query) return result('pending')
    root = document.querySelector('.search-layout__main,.search-result-container,.search-page,#searchResult,.search-result-page,.search-container')
    users=all(root,'.user-item,.user-card,.user-list-item').slice(0,42).map(el=>({name:text(el.querySelector('.name,.user-name,.nickname')),url:link(el.querySelector('a[href*="/user/profile/"]')?.href,profile),avatar:image(el.querySelector('img'))})).filter(u=>u.name&&u.url)
  } else if (kind === 'videos') {
    const feed=document.querySelector('.feeds-page,#exploreFeeds')
    const channels=all(document,'.channel-container .channel,[role="tablist"] [role="tab"]').filter(visible)
    const channel=channels.find(e=>/^(视频|視頻|videos?)$/i.test(text(e)))
    if(channel && !channel.matches('.active,.selected,[aria-selected="true"]') && !document.__myDouyinVideoTab){
      document.__myDouyinVideoTab=true;channel.click();return result('pending')
    }
    root=feed?.matches('.feeds-container')?feed:feed?.querySelector('.feeds-container')
    if(!root && first(feed,'.error,[role="alert"]'))return result('unavailable')
  } else if (kind === 'following') {
    const nav=all(document,'.channel-container .channel,.channel-container a,[role="tablist"] [role="tab"],[role="tablist"] a').filter(visible)
    const following=nav.find(e=>/^(关注|關注|following)$/i.test(text(e)))
    if (following && !following.matches('.active,.selected,[aria-selected="true"],[aria-current="page"]') && !document.__myDouyinNativeFollowing) {
      document.__myDouyinNativeFollowing=new Set(all(document,'.feeds-page a.cover[href]').map(a=>a.href));following.click();return result('pending')
    }
    const active=nav.find(e=>e.matches('.active,.selected,[aria-selected="true"],[aria-current="page"]'))
    if (!/^(关注|關注|following)$/i.test(text(active))) return result('pending')
    root = first(document,'.feeds-page,[role="tabpanel"]')
    if (document.__myDouyinNativeFollowing && !all(root,'a.cover[href]').some(a=>!document.__myDouyinNativeFollowing.has(a.href)))return result('pending')
    if (root?.querySelector('.recommend-list,.recommended-notes,.suggested-posts,.error')) return result('unavailable')
  }
  if (op === 'more' && root) {
    let scroller = root
    while(scroller && !(scroller.scrollHeight>scroller.clientHeight+1 && /auto|scroll/.test(getComputedStyle(scroller).overflowY)))scroller=scroller.parentElement
    scroller ||= document.scrollingElement
    if(scroller)scroller.scrollTop+=Math.max(360,Math.floor(scroller.clientHeight*.82))
    return result('acted')
  }
  if (!root && !name) return result('pending')
  const coverFor = coverResolver()
  let waitingForCover = false
  const cards = all(root,'section.note-item').slice(0,160).map(n=>{
    const cover=n.querySelector('a.cover'), img=cover?.querySelector('img'), by=n.querySelector('a.author')
    const video=!!cover?.querySelector('.play-icon,video')
    if(kind==='videos' && !video)return null
    const href=link(cover?.getAttribute('href'),note), preview=!href && !!image(img) && (kind==='profile'||kind==='mine') && !!name && /^((笔记|作品|帖子)|posts?|notes?)$/i.test(tabs.find(t=>t.selected)?.label || '');
    if (!href && !preview)return null
    const artwork=coverFor(img,href && new URL(href).pathname.match(note)?.[1])
    if (artwork.pending) {
      waitingForCover = true
      return null
    }
    return {id:href, title:text(n.querySelector('.title'))||img?.alt||'',remarks:text(by?.querySelector('.name'))||text(by)||name,author_url:link(by?.href,profile)||(preview?location.href:''),poster_url:artwork.url,backdrop_url:artwork.fallback,poster_aspect_ratio:img?.naturalHeight?img.naturalWidth/img.naturalHeight:0,content_kind:preview?'preview':(video?'video':'note'),playable:video}
  }).filter(Boolean)
  if (waitingForCover && !cards.length && !users.length) return result('pending')
  if(kind==='search' && !cards.length && !users.length && !first(root,'.empty,.empty-container,.no-result,.no-results,.empty-state'))return result('pending')
  const end=!waitingForCover && all(root?.parentElement,'.end-container,.no-more,.bottom-text,.end').some(e=>visible(e)&&/^(没有更多.*|已经到底了|no more.*)$/i.test(text(e)))
  return result('ready',{end,url:location.href,name,avatar,description:bio,cards,users,tabs,followed:follows(follow),canFollow:!!follow})
})
