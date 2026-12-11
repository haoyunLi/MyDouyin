package app

import (
	"encoding/json"
	"runtime"
	"strconv"
)

// RedNote's own palette is selected by :root[dark]. Apply only to this document,
// without writing to the website's settings, storage or logged-in profile.
func xhsWebThemeScript(dark bool) string {
	if runtime.GOOS == "darwin" {
		// WKWebView observes the actual NSAppearance selection. One listener per
		// document handles all subsequent switches during WebKit's own update.
		return `(() => {
  if (!/^https:\/\/(www\.)?(rednote|xiaohongshu)\.com$/.test(location.origin)) return 'unavailable';
  const root=document.documentElement;
  if (!root) return 'pending';
  const mode=window.matchMedia('(prefers-color-scheme: dark)');
  root.toggleAttribute('dark',mode.matches);
  if (!root.hasAttribute('data-mydouyin-theme-listener')) {
    root.setAttribute('data-mydouyin-theme-listener','');
    mode.addEventListener('change', e=>root.toggleAttribute('dark',e.matches));
  }
  return 'ok';
})()`
	}
	return `(() => {
  if (location.protocol !== 'https:' || !/^(www\.)?(rednote|xiaohongshu)\.com$/.test(location.hostname)) return 'unavailable';
  const root = document.documentElement;
  if (!root) return 'pending';
  root.toggleAttribute('dark', ` + strconv.FormatBool(dark) + `);
  return 'ok';
})()`
}

// Attach the rail rules before WebKit paints the site's initial HTML. Styling
// the rail container also covers the placeholder before its links hydrate.
const xhsWebPreload = `(() => {
  if (!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin) || window !== window.top) return;
  ` + xhsNativeBackdropEvents + `;
  const css = 'html:not([data-mydouyin-xhs-menu]) .main-container > .side-bar {display:none !important}' +
    'html:not([data-mydouyin-xhs-menu]) .main-container > .with-side-bar.main-content {padding-left:0 !important;margin-left:0 !important}';
  const marker='mydouyin-xhs-rail';
  if (window.__myDouyinRailSheet || document.getElementById(marker)) return;
  try {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    document.adoptedStyleSheets = [...document.adoptedStyleSheets,sheet];
    window.__myDouyinRailSheet=sheet;
    return;
  } catch {}
  const install = () => {
    const parent=document.head || document.documentElement;
    if (!parent) return false;
    const style=document.createElement('style');
    style.id=marker;
    style.textContent=css;
    parent.appendChild(style);
    return true;
  };
  if (!install()) {
    const observer=new MutationObserver(() => {if (install()) observer.disconnect()});
    observer.observe(document,{childList:true,subtree:true});
  }
})()`

// Some desktop readers dismiss on mouse-up before their click bubbles. Install
// at document start, and take only a primary tap on a verified native reader.
const xhsNativeBackdropEvents = `(() => {
  const key=Symbol.for('mydouyin.xhs.native-backdrop');
  if (window[key]) return;
  window[key]=true;
  const reader='.note-detail-mask,.outer-link-container';
  const targetOf=e=>{
    if (!e.isTrusted || e.button!==0 || !(e.target instanceof Element)) return null;
    const id=document.documentElement?.getAttribute('data-mydouyin-xhs-native-note');
    if (!id || location.pathname.replace(/\/$/,'').split('/').pop()?.toLowerCase()!==id) return null;
    const mask=e.target.closest(reader);
    if (!mask?.querySelector(':scope > #noteContainer')) return null;
    if (e.target===mask) return mask;
    const close=e.target.closest('.close-circle,.close-box,[aria-label="关闭"],[aria-label="Close"]');
    return close?.parentElement===mask ? close : null;
  };
  let start=null, sent=0;
  const stop=e=>{e.preventDefault();e.stopImmediatePropagation()};
  const back=()=>{
    const now=performance.now();
    if (!sent || now-sent>400) { sent=now; location.assign('mydouyin://xhs-note-back'); }
  };
  window.addEventListener('pointerdown',e=>{
    start=null;
    const target=targetOf(e);
    if (!target || !e.isPrimary) return;
    start={target,id:e.pointerId,x:e.clientX,y:e.clientY};
    e.stopImmediatePropagation();
  },true);
  window.addEventListener('pointercancel',()=>{start=null},true);
  window.addEventListener('pointerup',e=>{
    const target=targetOf(e), down=start;
    start=null;
    if (!target || !e.isPrimary) return;
    stop(e);
    if (down && down.target===target && down.id===e.pointerId && Math.hypot(e.clientX-down.x,e.clientY-down.y)<=8) back();
  },true);
  for (const type of ['mousedown','mouseup','click']) window.addEventListener(type,e=>{
    if (!targetOf(e)) return;
    stop(e);
    if (type==='click' && (e.detail===0 || !window.PointerEvent)) back();
  },true);
})()`

// The official desktop layout reserves padding for its fixed navigation rail.
// Keep its header, search, page grids and modal content under the site's control.
const xhsWebChromeScript = `(() => {
  if (location.protocol !== 'https:' || !/^(www\.)?(rednote|xiaohongshu)\.com$/.test(location.hostname))
    return 'unavailable';
  if (!document.head || !document.documentElement) return 'pending';
  if (document.getElementById('mydouyin-xhs-chrome')) return 'ok';
  ` + xhsWebPreload + `;
  ` + xhsWebVideoSwipeJS + `;
  const style = document.createElement('style');
  style.id = 'mydouyin-xhs-chrome';
  const reader = ':is(.note-detail-mask,.outer-link-container):has(> #noteContainer)';
  const grid = 'html:not([data-mydouyin-xhs-menu]) .main-container > .side-bar:has(.channel-list) ~ .main-content .feeds-page > .feeds-container';
  style.textContent = [
    reader + ' {background-color:var(--color-background,Canvas) !important}',
    '@media (min-width:960px) {' + grid + ' {width:var(--mydouyin-xhs-grid-width,100%) !important; zoom:var(--mydouyin-xhs-grid-zoom,1)}' +
      grid + ' .note-item .footer .title {font-size:calc(14px / var(--mydouyin-xhs-grid-zoom,1))}' +
      grid + ' .note-item .footer .author-wrapper {font-size:calc(12px / var(--mydouyin-xhs-grid-zoom,1))}}'
  ].join('\n');
  document.head.appendChild(style);
  // The site's virtualized cards have absolute positions for its original lane
  // count. Expand the grid as one unit so its hit targets, heights and scroll
  // extent stay in the same coordinate space. Leave notes and mobile grids alone.
  const root = document.documentElement;
  const dismissMenu = () => root.removeAttribute('data-mydouyin-xhs-menu');
  window.addEventListener('popstate', dismissMenu);
  window.addEventListener('hashchange', dismissMenu);
  window.navigation?.addEventListener('currententrychange', dismissMenu);
  document.addEventListener('click', event => {
    if (root.hasAttribute('data-mydouyin-xhs-menu') && event.target.closest?.('a[href]:not([href="#"])')) dismissMenu();
  }, {capture:true});
  // The backdrop's own close button follows the right return route for both
  // a direct note and a note opened inside the website's feed.
  let press = null;
  document.addEventListener('pointerdown', e => {
    if (e.isPrimary !== false && e.button === 0) press = {target:e.target, x:e.clientX, y:e.clientY};
  }, {capture:true, passive:true});
  document.addEventListener('pointercancel', () => { press = null; }, {capture:true, passive:true});
  document.addEventListener('click', e => {
    const start = press;
    press = null;
    if (e.defaultPrevented || e.button !== 0 || !(e.target instanceof Element)) return;
    const mask = e.target.closest(reader);
    if (!mask) return;
    const backdrop = e.target === mask;
    const close = Array.from(mask.querySelectorAll(':scope > :is(.close-circle,.close-box,[aria-label="关闭"],[aria-label="Close"])'))
      .find(el => el.getClientRects().length && getComputedStyle(el).visibility !== 'hidden');
    if (!backdrop && !close?.contains(e.target)) return;
    if (backdrop && e.detail && start && (start.target !== mask || Math.hypot(e.clientX-start.x,e.clientY-start.y)>8)) {
      e.stopImmediatePropagation();
      return;
    }
    if (backdrop && close) {
      e.stopImmediatePropagation();
      close.click();
    }
  }, true);
  const fitGrid = () => {
    const width = Math.min(innerWidth, 1728);
    if (width < 960) return;
    const layout = getComputedStyle(root);
    const gap = parseFloat(layout.getPropertyValue('--horizontalGapPx'));
    const lanes = parseInt(layout.getPropertyValue('--feeds-columns'), 10);
    if (!(gap > 0 && lanes >= 2 && lanes <= 8)) return;
    const tile = (width - gap * (lanes + 2)) / (lanes + 1);
    const occupied = lanes * tile + (lanes - 1) * gap;
    root.style.setProperty('--mydouyin-xhs-grid-width', occupied + 'px');
    root.style.setProperty('--mydouyin-xhs-grid-zoom', (width - 2 * gap) / occupied);
  };
  let frame = 0;
  window.addEventListener('resize', () => {
    if (!frame) frame = requestAnimationFrame(() => { frame = 0; fitGrid(); });
  }, {passive:true});
  fitGrid();
  return 'ok';
})()`

// Use the site's own navigation handlers. The optional query only goes to its
// search input. A pending return allows the host to retry while the site hydrates
// or moves through the first step of a two-step navigation.
func xhsWebActionScript(action, query string) string {
	args, _ := json.Marshal([2]string{action, query})
	return xhsWebAction + "(" + string(args) + ")"
}

const xhsWebAction = `(([action, query]) => {
  if (location.protocol !== 'https:' || !/^(www\.)?(rednote|xiaohongshu)\.com$/.test(location.hostname))
    return 'unavailable';
  const root = document.documentElement;
  if (!root || !document.body) return 'pending';
  const rail = document.querySelector('.main-container > .side-bar:has(.channel-list)');
  const visible = e => !!e?.getClientRects().length && getComputedStyle(e).visibility !== 'hidden' && getComputedStyle(e).pointerEvents !== 'none';
  const firstVisible = selector => Array.from(document.querySelectorAll(selector)).find(visible);
  const text = e => (e?.textContent || '').trim();
  const click = e => { if (!e) return 'unavailable'; e.click(); return 'ok'; };
  const control = (scope, selector, re) => Array.from(scope?.querySelectorAll(selector) || [])
    .find(e => re.test(text(e)) || re.test(e.getAttribute('aria-label') || '') || re.test(e.getAttribute('title') || ''));
  const menuKey = 'data-mydouyin-xhs-menu';
  if (action === 'menu') {
    if (!rail) return 'unavailable';
    root.toggleAttribute(menuKey);
    return 'ok';
  }
  if (action === 'back' && root.hasAttribute(menuKey)) {root.removeAttribute(menuKey); return 'ok';}
  root.removeAttribute(menuKey);

  const loginLayer = firstVisible('.xhs-login-modal,.login-container,.login-modal');
  const noteLayer = firstVisible('.note-detail-mask,.note-detail-modal,[role="dialog"]:has(#noteContainer)');
  const close = layer => Array.from(layer?.querySelectorAll(
    '.xhs-third-party-close,.xhs-login-close,.close-box,.close-circle,.close-icon,.close,[aria-label="关闭"],[aria-label="Close"]'
  ) || []).find(visible);
  if (action === 'back') return click(close(loginLayer) || close(noteLayer));
  const nav = 'a,button,[role="button"],li';
  const my = control(rail, 'a,button,[role="button"]', /^(我|我的|个人主页|me|my profile|profile)$/i) ||
    Array.from(rail?.querySelectorAll('a[href]') || []).find(a => {
      const u = new URL(a.href);
      return u.origin === location.origin && /\/user\/profile\/[a-f0-9]{24}\/?$/i.test(u.pathname);
    });
  const login = rail?.querySelector('a.xhs-sidebar-login-link,a.login-btn,button.login-btn') ||
    control(rail, nav, /^(登录|登入|登錄|login|log in|sign in)$/i);
  const gate = () => loginLayer ? 'ok' : login ? click(login) : 'pending';
  if (action === 'login') {
    if (!rail && !loginLayer && document.readyState === 'complete' && !/login|verify|captcha/i.test(location.pathname)) return 'homeLogin';
    return my && !login && !loginLayer ? click(my) : gate();
  }
  if (action === 'me') return my ? click(my) : gate();
  const home = control(rail, 'a,button', /^(发现|發現|explore|discover|home)$/i);
  const channelBar = document.querySelector('.channel-container');
  const channel = re => control(channelBar, 'a,button,.channel,[role="tab"]', re);
  const profile = document.querySelector('.user-page');
  const deferClick = e => {
    if (!e) return 'unavailable';
    // Do not click the same intermediate control twice while its route is opening.
    const key = action + ':' + location.href;
    if (window.__myDouyinXHSNavigation !== key) {
      window.__myDouyinXHSNavigation = key;
      e.click();
      setTimeout(() => { if (window.__myDouyinXHSNavigation === key) delete window.__myDouyinXHSNavigation; }, 9000);
    }
    return 'pending';
  };
  if (action === 'discover') return home ? click(home) : 'pending';
  if (action === 'notifications') return click(control(rail, 'a,button', /^(通知|notifications?)$/i));
  if (action === 'publish') return click(control(rail, 'a,button', /^(发布|發佈|post|publish)$/i));
  const videoCover = () => firstVisible('.feeds-page section.note-item a.cover[href]:has(.play-icon)');
  if (action === 'public-video') {
    if (loginLayer) return 'ok';
    if (!document.querySelector('.feeds-page') || new URLSearchParams(location.search).get('channel_id') === 'homefeed.video_v3') return 'pending';
    const cover = videoCover();
    return cover ? click(cover) : 'pending';
  }
  if (action === 'video') {
    if (loginLayer) return 'ok';
    const tab = channel(/^(视频|視頻|video|videos)$/i);
    if (tab) {
      if (!tab.matches('.active,[aria-selected="true"],[aria-current="page"]')) return click(tab);
      const error = firstVisible('.feeds-page > .error');
      const message = text(error?.querySelector('.message'));
      const retry = text(error?.querySelector('.button,button'));
      if (/未连接到服务器|未連接到伺服器|connect.{0,24}server|server.{0,20}(error|unavailable)/i.test(message) &&
          /刷新|重试|重試|refresh|try again|retry/i.test(retry)) return 'videoFallback';
      return 'ok';
    }
    if (!channelBar && home && !document.querySelector('.feeds-page')) return deferClick(home);
    const cover = videoCover();
    return cover ? click(cover) : document.readyState === 'complete' ? 'unavailable' : 'pending';
  }
  if (action === 'search') {
    const input = firstVisible('header input.search-input,header input[type=search],input#search-input');
    if (!input) return 'unavailable';
    if (loginLayer || (/登录|登入|登錄|log in|sign in/i.test(input.placeholder) && !my)) return gate();
    input.focus();
    if (!query.trim()) return 'ok';
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value')?.set;
    if (!setter) return 'unavailable';
    setter.call(input, query);
    input.dispatchEvent(new Event('input', {bubbles:true}));
    const submit = input.closest('form,.input-box')?.querySelector('button[type=submit],.search-icon');
    if (submit) return click(submit);
    input.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', code:'Enter', bubbles:true}));
    return 'ok';
  }
  return 'unavailable';
})`
