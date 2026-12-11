package app

// Extend only an actual playing surface. The official site's list and player own
// all links, navigation, media, scroll positions and controls.
const xhsWebVideoSwipeJS = `(() => {
  if (!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin)) return 'unavailable';
  if (!document.documentElement) return 'pending';
  if (document.documentElement.hasAttribute('data-mydouyin-video-gestures')) return 'ok';
  document.documentElement.setAttribute('data-mydouyin-video-gestures','');
  const noteID = href => {
    try {
      const u=new URL(href,location.href);
      return u.origin === location.origin && !u.username && !u.password &&
        u.pathname.match(/^\/(?:[a-z]{2}(?:-[a-z]{2,4})?\/)?(?:explore|discovery\/item|user\/profile\/[a-f\d]{24})\/([a-f\d]{24})\/?$/i)?.[1]?.toLowerCase() || '';
    } catch {return '';}
  };
  const coverSelector='section.note-item a.cover[href]:has(.play-icon)';
  let list=null, openedID='';
  // Capture the originating list, not another gallery visible behind a modal.
  // Keep only a DOM reference: a standalone share has no inferred playlist.
  document.addEventListener('click', event => {
    const link=event.target.closest?.('a.cover,a.title');
    const card=link?.closest('section.note-item');
    if (!card) return;
    const cover=card.querySelector('a.cover[href]');
    openedID=cover && card.querySelector('.play-icon') ? noteID(cover.href) : '';
    list=openedID ? card.closest('.feeds-container') : null;
  }, {capture:true, passive:true});
  const controls='a,button,input,select,textarea,[contenteditable="true"],[role="button"],[role="slider"],[role="menu"],[role="menuitem"],xg-controls,xg-progress,xg-slider,xg-icon,.xgplayer-controls,.xgplayer-progress,.xgplayer-panel,.control-bar,.player-controls,.progress-bar';
  const painted = e => {
    const box=e?.getBoundingClientRect();
    if (!box || box.width<2 || box.height<2 || box.right<=0 || box.left>=innerWidth || box.bottom<=0 || box.top>=innerHeight) return false;
    const css=getComputedStyle(e);
    return css.display!=='none' && css.visibility!=='hidden' && css.opacity!=='0';
  };
  const surface = (target,x,y) => {
    if (!(target instanceof Element) || target.closest(controls+',img,picture') || document.fullscreenElement) return null;
    const media=target.closest('.media-container,.video-player-media');
    const note=media?.closest('#noteContainer,.note-container');
    if (!note || !media || target.closest('.swiper-vertical,.swiper-container-vertical,[aria-roledescription="carousel"][aria-orientation="vertical"]')) return null;
    const video=media.querySelector('video');
    if (!video || video.readyState<2 || !video.videoWidth || !video.videoHeight || video.webkitDisplayingFullscreen || !painted(video)) return null;
    if (video.checkVisibility && !video.checkVisibility({opacityProperty:true,visibilityProperty:true})) return null;
    const slide=video.closest('.swiper-slide');
    if (slide && (!slide.matches('.swiper-slide-active') || !slide.contains(target))) return null;
    const b=video.getBoundingClientRect(), margin=video.controls ? Math.min(50,b.height/4) : 0;
    if (x<b.left || x>=b.right || y<b.top || y>=b.bottom-margin) return null;
    // CSS scroll-snap and scrollable native detail feeds already own vertical pans.
    for (let p=target;p && p!==document.body;p=p.parentElement) {
      const css=getComputedStyle(p);
      if (p.matches('.swiper-vertical,.swiper-container-vertical') || /^(y|both|block)\s/.test(css.scrollSnapType) ||
          (/^(auto|scroll)$/.test(css.overflowY) && p.scrollHeight>p.clientHeight+4)) return null;
      if (p.matches('.note-detail-mask,.outer-link-container')) break;
    }
    const id=noteID(location.href);
    return id ? {id,video,note,media,x,y,src:video.currentSrc} : null;
  };
  const badgeLink = (now,step) => {
    if (!list?.isConnected || openedID!==now) return null;
    const videos=Array.from(list.querySelectorAll(coverSelector)).filter(a=>noteID(a.href));
    const at=videos.findIndex(a=>noteID(a.href)===now);
    if (at<0) return null;
    for (let i=at+step;i>=0 && i<videos.length;i+=step)
      if (noteID(videos[i].href)!==now) return videos[i];
    return null;
  };
  let requestedID='', requestedAt=-Infinity;
  const advance = (s,step,event) => {
    const now=performance.now();
    if (s.id===requestedID && now-requestedAt<500) return;
    requestedID=s.id; requestedAt=now;
    // Let the site's own handlers act first. A changed note/player, consumed
    // event, new overlay, or scrolling the pointer away invalidates this gesture.
    setTimeout(() => {
      const hit=document.elementFromPoint(s.x,s.y);
      if (s.cancelled || event.defaultPrevented || !s.media.contains(hit) || hit.closest(controls) || noteID(location.href)!==s.id ||
          !s.video.isConnected || s.video.currentSrc!==s.src || !painted(s.video)) return;
      const scope=s.note.closest('.note-detail-mask,.outer-link-container') || s.note;
      const name=step>0 ? /^(next video|下(?:一[个個条條則部]?|个)(?:视频|視頻|影片))$/i :
        /^(previous video|上(?:一[个個条條則部]?|个)(?:视频|視頻|影片))$/i;
      const native=Array.from(scope.querySelectorAll('button,a,[role="button"]')).find(e=>
        !e.matches(':disabled,[aria-disabled="true"]') && painted(e) && getComputedStyle(e).pointerEvents!=='none' &&
        (!e.matches('a[href]') || new URL(e.href).origin===location.origin) &&
        [e.getAttribute('aria-label'),e.title,e.textContent].some(v=>name.test((v||'').trim())));
      const action=native || badgeLink(s.id,step);
      if (action?.matches('a[target="_blank" i]')) {if (noteID(action.href)) location.assign(action.href);}
      else if (action) action.click();
      else {
        const adjacent=window.__myDouyinDiscoveryStep;
        const link=adjacent?.id===s.id && (step>0 ? adjacent.next : adjacent.previous);
        if (link && noteID(link) && noteID(link)!==s.id) location.assign(link);
      }
    }, 190);
  };
  let wheel=null;
  window.addEventListener('wheel', event => {
    if (!event.isTrusted || event.ctrlKey || event.metaKey || event.shiftKey) {wheel=null;return;}
    const now=performance.now();
    if (!wheel || now-wheel.last>260) {
      if (!event.deltaY || Math.abs(event.deltaX)>Math.abs(event.deltaY)) {wheel=null;return;}
      const s=surface(event.target,event.clientX,event.clientY);
      wheel=s ? {last:now,x:0,y:0,used:false,s} : null;
    }
    if (!wheel) return;
    wheel.last=now;
    if (event.defaultPrevented || !wheel.s.media.contains(event.target) || event.target.closest?.(controls)) {
      wheel.used=true; wheel.s.cancelled=true;
    }
    if (wheel.used) return;
    const unit=event.deltaMode===1 ? 16 : event.deltaMode===2 ? innerHeight : 1;
    wheel.x+=Math.abs(event.deltaX*unit);
    wheel.y+=event.deltaY*unit;
    if (Math.abs(wheel.y)>=72 && Math.abs(wheel.y)>wheel.x*1.6) {
      wheel.used=true;
      advance(wheel.s,Math.sign(wheel.y),event);
    }
  },{passive:true});
  let touch=null;
  window.addEventListener('touchstart',event=>{
    touch=null;
    if (!event.isTrusted || event.defaultPrevented || event.touches.length!==1) return;
    const t=event.touches[0], s=surface(event.target,t.clientX,t.clientY);
    if (s) touch={s,finger:t.identifier};
  },{passive:true});
  window.addEventListener('touchmove',e=>{if (touch && (e.defaultPrevented || e.touches.length!==1)) touch=null;},{passive:true});
  window.addEventListener('touchcancel',()=>{touch=null;},{passive:true});
  window.addEventListener('touchend',event=>{
    const start=touch; touch=null;
    if (!start || !event.isTrusted || event.defaultPrevented || event.touches.length) return;
    const t=Array.from(event.changedTouches).find(t=>t.identifier===start.finger);
    if (!t) return;
    const dy=start.s.y-t.clientY, dx=start.s.x-t.clientX;
    if (Math.abs(dy)>=65 && Math.abs(dy)>Math.abs(dx)*1.6) advance(start.s,Math.sign(dy),event);
  },{passive:true});
  return 'ok';
})()`
