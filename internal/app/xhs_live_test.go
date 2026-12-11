package app

import (
	"douyin/internal/plugin"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestXHSCoverRedirectStaysOnPublishedCDN(t *testing.T) {
	for raw, allowed := range map[string]bool{
		"https://sns-img.rednotecdn.com/cover":         true,
		"https://sns-img.xhscdn.com/cover":             true,
		"http://sns-img.xhscdn.com/cover":              false,
		"https://127.0.0.1/cover":                      false,
		"https://sns-img.xhscdn.com.example.org/cover": false,
	} {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if (xhsCoverRedirect(req, nil) == nil) != allowed {
			t.Errorf("unexpected cover redirect decision for %s", raw)
		}
	}
}

func TestXHSLiveChoosesPublishedVideoOfSelectedNote(t *testing.T) {
	const first = "https://www.rednote.com/zh/discovery/item/aaaaaaaaaaaaaaaaaaaaaaaa"
	const next = "https://www.rednote.com/zh/discovery/item/bbbbbbbbbbbbbbbbbbbbbbbb"
	p := &pluginApp{}
	pg := &xhsLivePage{kind: "note", card: plugin.CatalogCard{ID: first}, doc: xhsLiveSnapshot{URL: first, Videos: []string{"blob:https://www.rednote.com/local", "https://unrelated.test/a.mp4", "http://sns-v28.rednotecdn.com/stream/file.mp4?token=example"}}}
	p.xhsLive.pages = []*xhsLivePage{pg}
	v, ok := xhsLiveStream(p, pg.card)
	if !ok || v.StreamURL != "https://sns-v28.rednotecdn.com/stream/file.mp4?token=example" || v.URLKind != "mp4" {
		t.Fatalf("published stream was lost: %#v", v)
	}
	if _, ok = xhsLiveStream(p, plugin.CatalogCard{ID: next}); ok {
		t.Fatal("previous video reused after swiping")
	}
}

func TestXHSLiveOwnPostsAndActionsWebKit(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("requires WebKit")
	}
	dir := t.TempDir()
	script := "(()=>{const read=" + xhsLiveSource + "; const identity=()=>" + xhsWebAccountIdentityJS + ";" + xhsLiveFixture + "})()"
	file := filepath.Join(dir, "read.js")
	if err := os.WriteFile(file, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "swift", "-module-cache-path", dir, "testdata/xhs_follow_source_webkit.swift", file)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v: %s", e, b)
	}
}

const xhsLiveFixture = `
 const assert=(ok,why)=>{if(!ok)throw new Error(why)}
 const id='aaaaaaaaaaaaaaaaaaaaaaaa',owner='bbbbbbbbbbbbbbbbbbbbbbbb',other='cccccccccccccccccccccccc'
 const self=location.origin+'/zh/user/profile/'+owner, link='/zh/discovery/item/'+id
 window.__INITIAL_STATE__={user:{loggedIn:true,userInfo:{userId:owner,nickname:'测试用户',avatar:'https://img.xhscdn.com/me.jpg'}}}
 document.body.innerHTML='<div class="channel-container"><a class="active">关注</a></div><div class="feeds-page"><section class="note-item"><a class="cover" href="'+link+'">封面</a><div class="title">关注作者的笔记</div></section></div>'
 const info=identity()
 assert(info.status==='ready' && info.name==='测试用户' && info.avatar.endsWith('/me.jpg') && info.url.endsWith(owner),'viewer name/avatar')
 const q=(kind,id,op='',arg='')=>JSON.parse(read([kind,id,'',owner,op,arg,owner,identity()]))
 assert(q('following','').cards?.length===1,'authenticated following')
 document.querySelector('.active').textContent='推荐'
 assert(!q('following','').cards,'unrelated recommendations')
 document.querySelector('.active').textContent='关注'
 window.__INITIAL_STATE__.user.userInfo.userId=other
 assert(q('following','').status==='changed','account switch')
 window.__INITIAL_STATE__.user.userInfo.userId=owner
 history.replaceState({},'',link)
 document.body.innerHTML='<div id="noteContainer"><div id="detail-title">标题</div><div id="detail-desc">真实正文</div><div class="note-slider"><div class="swiper-slide"><img src="https://img.xhscdn.com/full.jpg"></div></div><div class="interactions"><button class="like-wrapper" aria-pressed="false">赞</button></div></div>'
 let calls=0
 const like=document.querySelector('.like-wrapper');like.onclick=()=>{calls++;like.setAttribute('aria-pressed','true')}
 window.__INITIAL_STATE__.note={noteDetailMap:{[id]:{note:{noteId:id,video:{media:{stream:{EF4:[{masterUrl:'http://media.xhscdn.com/published.mp4'}]}}}}}}};
 const panel=document.createElement('div');panel.className='comments-el';document.querySelector('#noteContainer').append(panel);
 panel.innerHTML='<div class="comment-item" id="first"><div class="avatar"><a href="'+self+'"><img src="https://img.xhscdn.com/face.jpg"></a></div><div class="author"><a class="name" href="'+self+'">同名</a></div><div class="content">第一条</div><div class="reply-container"><div class="comment-item" id="reply"><div class="author"><a class="name" href="/user/profile/'+other+'">同名</a></div><div class="content">回复</div></div></div></div>'
 const bar=document.querySelector('#noteContainer > .interactions')
 bar.before(panel)
 panel.querySelector('.comment-item').insertAdjacentHTML('beforeend','<div class="interactions"><button class="like-wrapper">评论赞</button></div>')
 let commentLikes=0, sent=0
 panel.querySelector('.like-wrapper').onclick=()=>commentLikes++
 bar.insertAdjacentHTML('beforeend','<button class="collect-wrapper">收藏</button><button class="input-box">写评论</button>')
 bar.querySelector('.collect-wrapper').onclick=e=>e.currentTarget.setAttribute('aria-pressed','true')
 bar.querySelector('.input-box').onclick=()=>bar.insertAdjacentHTML('beforeend','<textarea class="comment-input"></textarea><button class="submit gray">发送</button>')
 const note=q('note',id);assert(note.comments.length===2 && note.comments[0].body==='第一条' && note.comments[0].url.endsWith(owner) && note.comments[0].avatar && !note.comments[0].reply && note.comments[1].url.endsWith(other)&&note.comments[1].reply,'individual comment identities');assert(note.videos.includes('http://media.xhscdn.com/published.mp4'),'signed-session video rendition');assert(note.description==='真实正文' && note.photos.length===1&&!note.liked&&calls===0,'read without mutation')
 assert(q('note',other,'like').status==='pending' && calls===0,'wrong note')
 assert(q('note',id,'like').status==='acted' && q('note',id).liked && calls===1,'official like confirmed')
 assert(commentLikes===0 && note.canSave && note.canComment && q('note',id,'save').status==='acted' && q('note',id).saved,'note actions ignore comment controls')
 assert(q('note',id,'commentOpen','好看').status==='acted' && q('note',id,'commentFill','好看').status==='acted','open and fill composer')
 const submit=bar.querySelector('button.submit'); submit.onclick=()=>sent++
 assert(q('note',id,'comment','好看').status==='pending' && sent===0,'wait for enabled submit')
 submit.classList.remove('gray')
 assert(q('note',other,'comment','好看').status==='pending' && sent===0,'do not send on another note')
 assert(q('note',id,'comment','好看').status==='acted' && sent===1,'send once')
 document.body.insertAdjacentHTML('beforeend','<div class="xhs-login-modal">请登录</div>')
 assert(q('note',id,'like').status==='signin' && calls===1,'honor login')
 document.body.innerHTML='<div class="search-layout__main"><section class="note-item"><a class="cover" href="/zh/search_result/'+id+'"><img alt="搜索结果"></a><span class="title">搜索结果</span></section></div>';
 history.replaceState({},'','/zh/search_result?keyword=摄影');
 const sharp='https://img.xhscdn.com/search-large.webp'
 document.querySelector('.cover img').src='https://img.xhscdn.com/search!nc_n_webp_prv_1'
 assert(JSON.parse(read(['search','','摄影','','','',owner,identity()])).status==='pending','search waits for the full cover')
 window.__INITIAL_STATE__.search={feeds:{value:[{id,noteCard:{cover:{urlDefault:sharp}}}]}}
 const search=JSON.parse(read(['search','','摄影','','','',owner,identity()]));
 assert(search.cards[0].poster_url===sharp && !search.cards[0].backdrop_url,'search only uses the full cover')
 assert(search.cards.length===1 && search.cards[0].id.endsWith('/search_result/'+id),'published search permalink');
 history.replaceState({},'',self)
 document.body.innerHTML='<div class="user-page"><span class="user-name">我</span><div class="reds-tabs-list"><button class="reds-tab-item sub-tab-list">笔记</button><button class="reds-tab-item sub-tab-list active">收藏</button></div><div class="feeds-tab-container"><div class="transform-container"><div class="tab-content-item static-layout"><div class="feeds-container" id="userPostedFeeds"><section class="note-item"><a class="cover" href="/explore/'+other+'">旧笔记</a></section></div></div><div class="tab-content-item"><div class="feeds-container"><section class="note-item"><a class="cover" href="/explore/'+id+'">我的收藏</a></section></div></div></div></div></div>'
 const fav=q('mine',owner);assert(fav.cards?.length===1 && fav.cards[0].id.endsWith(id),'only active saved panel')
 return 'passed'
`
