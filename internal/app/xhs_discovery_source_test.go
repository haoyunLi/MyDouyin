package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"douyin/internal/plugin"
)

func TestXHSDiscoverySanitizesPage(t *testing.T) {
	const note = "https://www.rednote.com/zh/discovery/item/aaaaaaaaaaaaaaaaaaaaaaaa?xsec_token=share"
	const self = "https://www.rednote.com/user/profile/bbbbbbbbbbbbbbbbbbbbbbbb"
	s := xhsDiscoverySnapshot{Status: "ready", HasMore: true, Likes: map[string]string{note: "1.2万"},
		Cards: []plugin.CatalogCard{
			{ID: note, ContentKind: "video", PosterURL: "http://img.xhscdn.com/n.jpg", AuthorURL: self},
			{ID: note + "&duplicate=1", ContentKind: "video"},
			{ID: "https://other.test/explore/cccccccccccccccccccccccc", ContentKind: "note"},
		}}
	s.Account.Status = "ready"
	s.Account.URL = self
	s.Account.Name = "测试"
	p := s.page()
	if len(p.Cards) != 1 || p.Cards[0].PosterURL != "https://img.xhscdn.com/n.jpg" || p.Cards[0].ID != note || !p.Cards[0].Playable || p.Likes[note] != "1.2万" || p.Account.Status != "signedin" {
		t.Fatalf("page: %+v", p)
	}
	s.Cards[0].PosterURL = "https://track.example/unknown.jpg"
	s.Cards[0].AuthorURL = "https://www.rednote.com/"
	s.Account.URL = "https://other.test/" + self
	p = s.page()
	if p.Cards[0].PosterURL != "" || p.Cards[0].AuthorURL != "" || p.Account.Status != "" {
		t.Fatal("accepted unverified account or artwork")
	}
}

func TestXHSDiscoveryRenderedDOM(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("set MYDOUYIN_TEST_WEBKIT=1 for the offline macOS WebKit fixture")
	}
	dir := t.TempDir()
	js := `(() => {
  const read=args=>JSON.parse((` + xhsDiscoveryDOM + `)(args));
  const check=(ok,label)=>{if(!ok)throw new Error(label)};
  const note=i=>'/zh/discovery/item/'+i.repeat(24)+'?from=share';
  const profile='/user/profile/'+('b'.repeat(24));
  const card=(i,video=false)=>'<section class="note-item" data-width="800" data-height="800"><a class="cover" href="'+note(i)+'"><img alt="封面">'+(video?'<span class="play-icon"></span>':'')+'</a><div class="footer"><a class="title">笔记 '+i+'</a><a class="author" href="'+profile+'"><span class="name">甲</span></a><span class="like-wrapper"><span class="count">1.2万</span></span></div></section>';
  const home='<div class="channel-container"><a class="channel active" id="homefeed_recommend">推荐</a><button class="channel" id="food">美食</button></div>';
  document.body.innerHTML='<style>.feeds-page{height:100px;overflow:auto}a.cover{display:block;width:120px;height:180px}</style><nav><a title="我" href="'+profile+'"><span class="nickname">测试账号</span></a></nav>'+home+'<div class="feeds-page"><div class="feeds-container">'+card('a',true)+card('a',true)+card('b')+'</div></div><section class="note-item"><a class="cover" href="'+note('d')+'">not a feed card</a></section>';
  const g=document.querySelector('.feeds-container'),feed=document.querySelector('.feeds-page'),tabs=[...document.querySelectorAll('.channel')];
  const preview="https://img.xhscdn.com/feed!nc_n_nwebp_prv_1", full="https://img.xhscdn.com/feed!nc_n_nwebp_mw_1";
  g.querySelector('img').src=preview;
  window.__INITIAL_STATE__={...window.__INITIAL_STATE__,feed:{feeds:{_value:[{id:"a".repeat(24),noteCard:{cover:{urlPre:preview,infoList:[{imageScene:"WB_DFT",url:full}]}}}]}}};
  const batch=()=>read(['read','',null,false,false]);
  const artwork=batch().cards[0];
  check(artwork.poster_url===full && artwork.backdrop_url==='', 'never fall back to the blocky version of a published cover');
  const ack=p=>read(['ack',p.key,p.cards.map(c=>new URL(c.id).pathname.split('/').pop())]);
  let p=read(['read','',null,true,false]);
  check(p.status==='ready' && p.cards.length===2 && p.channels.length===2 && p.channels[0].selected && p.account.status==='ready','ordered discovery, account and categories');
  check(p.cards[0].playable && !p.cards[1].playable && p.cards[0].poster_aspect_ratio===2/3 && p.likes[p.cards[0].id]==='1.2万' && p.cards[0].author_url.endsWith(profile),'original display ratio, genre, likes, official author');
  document.documentElement.setAttribute('dark','');
  check(batch().cards.length===2,'theme change or unacknowledged read must not consume results');
  check(ack(p).status==='ok','commit batch');
  check(read(['read','',null,false,true]).status==='scrolled' && feed.scrollTop>0,'normal feed scroll');
  g.insertAdjacentHTML('beforeend',card('c'));
  const lazy=g.lastElementChild.querySelector('img');
  lazy.src='https://img.xhscdn.com/next!nc_n_nwebp_prv_1?source=gallery';
  check(batch().status==='pending','leave a preview-only note unacknowledged during hydration');
  Object.defineProperty(lazy,'currentSrc',{value:lazy.src,configurable:true});
  lazy.src='https://img.xhscdn.com/next!nc_n_nwebp_mw_1';
  p=batch();check(p.cards.length===1 && p.cards[0].title==='笔记 c','only new note on page two');
  check(p.cards[0].poster_url===lazy.src && !p.cards[0].backdrop_url,'prefer a newly assigned full image over stale currentSrc');
  ack(p);check(batch().status==='pending','unchanged DOM is not another page or false end');
  feed.insertAdjacentHTML('beforeend','<div class="no-more">没有更多了</div>');check(batch().status==='end','explicit terminal state');
  feed.querySelector('.no-more').remove();
  let taps=0;tabs[1].onclick=()=>{taps++;tabs[0].classList.remove('active');tabs[1].classList.add('active');history.replaceState({},'','/zh?channel_id=food')};
  tabs[1].textContent='Food';
  check(read(['select','不存在']).status==='unavailable','no invented category');
  check(read(['select','美食']).status==='clicked' && read(['selected','美食']).status==='ok' && taps===1,'switch existing official category once');
  check(read(['read','',null,true,false]).status==='pending','no stale previous-category notes');
  g.innerHTML=card('d');p=batch(); check(p.status==='ready' && p.cards.length===1 && p.cards[0].title==='笔记 d','new category');
  feed.insertAdjacentHTML('afterbegin','<div class="error"><span class="message">未连接到服务器</span></div>');
  check(batch().status==='unavailable','network error is not empty');feed.querySelector('.error').remove();
  g.innerHTML='';feed.insertAdjacentHTML('beforeend','<div class="empty">暂无笔记</div>');check(batch().status==='empty','explicit empty');
  document.body.insertAdjacentHTML('beforeend','<div class="xhs-login-modal">登录</div>');check(batch().status==='signin','official modal gates feed');
  history.replaceState({},'','/website-login/error'); check(batch().status==='blocked','verification blocked');
  return 'passed';
})()`
	path := filepath.Join(dir, "discovery.js")
	if err := os.WriteFile(path, []byte(js), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "swift", "-module-cache-path", dir, "testdata/xhs_follow_source_webkit.swift", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WebKit: %s: %v", out, err)
	}
}
