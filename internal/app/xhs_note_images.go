package app

// The host polls this only while handing off a newly opened note. A page-load
// callback can precede WebKit's image decoder and the site's active slide.
const xhsNoteReadinessJS = `(() => {
  if (!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin)) return 'pending';
  const visible = e => {
    if (!e || e.closest('[hidden],[aria-hidden="true"]')) return false;
    if (e.checkVisibility && !e.checkVisibility({checkOpacity:true,checkVisibilityCSS:true})) return false;
    const r=e.getBoundingClientRect();
    return r.width>0 && r.height>0 && r.right>0 && r.bottom>0 && r.left<innerWidth && r.top<innerHeight;
  };
  const shown = (parent, selector) => Array.from(parent.querySelectorAll(selector)).find(visible);
  if (/\/(?:website-login|login|captcha|verify)(?:\/|$)/i.test(location.pathname) ||
      shown(document,'.xhs-login-modal,.login-container,.login-modal,.captcha-container')) return 'gate';
  const failure = shown(document,'.error-page,.error-container,.not-found-page,[role="alert"]');
  if (failure && /(?:笔记.{0,8}(?:不存在|已删除|不可见|无法查看)|内容不存在|服务器错误|加载失败|not found|unavailable|deleted|failed to load|network error|server error)/i.test(failure.textContent)) return 'error';
  const note = shown(document,'#noteContainer');
  if (!note) return 'pending';
  const media = note.querySelector('.media-container');
  if (!media) {
    if (!shown(note,'#detail-desc,.note-text')?.textContent.trim()) return 'pending';
    // The caption can mount before the media element during hydration.
    const key=Symbol.for('mydouyin.xhs.note-text-ready');
    const prior=note[key];
    if (!prior || prior.route!==location.pathname) note[key]={route:location.pathname,at:performance.now()};
    return performance.now()-note[key].at>=600 ? 'ready' : 'pending';
  }
  const active = media.querySelector('.swiper-slide-active');
  if (media.querySelector('.swiper-slide') && !active) return 'pending';
  const region = active || media;
  if (Array.from(region.querySelectorAll('video')).some(v=>visible(v) && v.readyState>=2 && v.videoWidth>0 && v.videoHeight>0)) return 'ready';

  // Memoize decode by element and currentSrc. A reused slide can replace its
  // source while the previous image's decode promise is still resolving.
  const key = Symbol.for('mydouyin.xhs.note-image-decodes');
  const decodes = document[key] ||= new WeakMap();
  const noteWidth=note.offsetWidth;
  const entering=noteWidth>0 && note.getBoundingClientRect().width < noteWidth*0.8;
  const images=active ? 'img' : '.img-container img,.video-poster img,.xgplayer-poster img,img.poster';
  for (const image of region.querySelectorAll(images)) {
    if (!visible(image) || !image.complete || !image.currentSrc ||
        image.closest('.player-controls,.avatar,.author-wrapper,button,[role="button"]')) continue;
    const box=image.getBoundingClientRect();
    if (box.width<32 || box.height<32 || image.naturalWidth<24 || image.naturalHeight<24) continue;
    const src=image.currentSrc;
    let decoded=decodes.get(image);
    if (!decoded || decoded.src!==src) {
      decoded={src,ready:false,started:performance.now()};
      decodes.set(image,decoded);
      image.decode().then(()=>{decoded.ready=true;},()=>{});
    }
    if (!decoded.ready) continue;
    // A cover may already be decoded while the site replaces it with the note's
    // image, sometimes resizing the entire dialog from the discovery card.
    // Give a heavily enlarged or transitioning source a short settling period.
    // A real low-resolution original remains readable when no replacement comes.
    const upsample=Math.min(box.width/image.naturalWidth,box.height/image.naturalHeight);
    if ((!entering && upsample<1.8) || performance.now()-decoded.started>=1200) return 'ready';
  }
  return 'pending';
})()`
