(() => {
  // Installed before the site's parser. Only inspect layout and count user-visible frames.
  const result = window.__xhsFirstLayout = {
    generation: performance.timeOrigin, first: null, readable: null, frames: 0,
    skeletonFrames: 0, hydratedFrames: 0, leaks: 0, bad: null
  };
  const sample = source => {
    if (document.documentElement?.hasAttribute('data-mydouyin-xhs-menu')) return;
    const rail = document.querySelector('.main-container > .side-bar');
    const body = document.querySelector('.main-container > .with-side-bar.main-content');
    if (!rail || !body) return;
    const width = Math.round(rail.getBoundingClientRect().width);
    const css = getComputedStyle(body);
    const left = parseFloat(css.marginLeft) + parseFloat(css.paddingLeft);
    const hydrated = !!rail.querySelector('.channel-list');
    const time = Math.round(performance.now());
    if (!result.first) result.first = {time, width, left, hydrated, source};
    const card = body.querySelector('section.note-item');
    if (!result.readable && card && card.getBoundingClientRect().width > 0 &&
        card.getBoundingClientRect().height > 0 && card.textContent.trim()) {
      result.readable = {time, width, left, source};
    }
    if (source === 'frame') {
      result.frames++;
      if (hydrated) result.hydratedFrames++;
      else result.skeletonFrames++;
    }
    if (width > 0 || left > 1) {
      result.leaks++;
      if (!result.bad) result.bad = {source, time, width, left};
    }
  };
  new MutationObserver(() => sample('parser')).observe(document, {childList: true, subtree: true});
  const frame = () => { sample('frame'); requestAnimationFrame(frame); };
  requestAnimationFrame(frame);
})();
