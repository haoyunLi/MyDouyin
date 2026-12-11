package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// This fixture uses real WebKit hit testing, layout, DOM event targets and note
// links. It supplies deterministic input bursts and media metadata; no account,
// network access or physical trackpad input is needed.
func TestXHSWebVideoSwipeRendered(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("set MYDOUYIN_TEST_WEBKIT=1 on macOS for the isolated WebKit fixture")
	}
	dir := t.TempDir()
	js := `(() => {
  const assert=(ok,label)=>{if(!ok)throw new Error(label);};
  const assigned=[], browserLocation=window.location;
  const location={origin:browserLocation.origin,get href(){return browserLocation.href;},assign(href){assigned.push(href);}};
  const ids=['a','b','c','d'].map(x=>x.repeat(24));
  const route=i=>'/zh/discovery/item/'+ids[i];
  const url=i=>history.replaceState({},'',route(i));
  const card=(i,video)=>'<section class="note-item"><a class="cover" href="'+route(i)+'">'+(video?'<span class="play-icon"></span>':'')+'post</a></section>';
  document.body.innerHTML='<style>body{margin:0}.note-detail-mask{position:fixed;inset:0;background:#fff}.media-container,video{width:320px;height:260px}video{display:block}.notes{position:absolute;top:300px}.scrub{position:absolute;top:218px}</style><div class="feeds-container">'+card(0,true)+card(1,false)+card(2,true)+card(3,true)+'</div><div class="note-detail-mask"><div id="noteContainer"><div class="media-container video-player-media"><video></video><input class="scrub" type="range"></div><div class="notes">Comments</div></div></div>';
  const media=document.querySelector('.media-container'),video=media.querySelector('video'),comments=document.querySelector('.notes'),scrub=document.querySelector('.scrub');
  let drawn=true,now=0,waiting=[],native=0,clicked=[],listeners={};
  Object.defineProperties(video,{readyState:{get:()=>drawn?3:0},videoWidth:{get:()=>drawn?320:0},videoHeight:{get:()=>drawn?260:0}});
  Object.defineProperty(performance,'now',{value:()=>now});
  window.setTimeout=cb=>{waiting.push(cb);return waiting.length;};
  const add=window.addEventListener.bind(window);
  window.addEventListener=(k,fn,opts)=>{assert(!listeners[k],'duplicate '+k);listeners[k]=fn;add(k,fn,opts);};
  const init=()=>` + xhsWebVideoSwipeJS + `;
  assert(init()==='ok'&&init()==='ok','idempotent installation');
  const covers=[...document.querySelectorAll('a.cover')];
  for (const [i,a] of covers.entries()) a.addEventListener('click',e=>{e.preventDefault();clicked.push(i);url(i);});
  const flush=()=>{const batch=waiting;waiting=[];for(const cb of batch)cb();now+=600;};
  const wheel=(target=video,dy=90,dx=0,props={})=>listeners.wheel({isTrusted:true,defaultPrevented:false,target,clientX:90,clientY:100,deltaX:dx,deltaY:dy,deltaMode:0,...props});
  const drag=(type,id=7,x=90,y=170,target=video)=>{const t={identifier:id,clientX:x,clientY:y};listeners[type]({isTrusted:true,target,touches:type==='touchend'?[]:[t],changedTouches:[t],defaultPrevented:false});};
  assert(document.elementFromPoint(90,100)===video,'actual video hit target');
  covers[0].click();clicked=[];
  wheel(video,28);wheel(video,48);wheel(video,150);wheel(video,90);flush();
  assert(clicked.join()==='2','one gesture skips photo and opens one genuine video');
  wheel(video,0,90);flush();wheel(comments);flush();wheel(scrub);flush();wheel(video,100,0,{ctrlKey:true});flush();
  assert(clicked.join()==='2','comments, scrubbing, horizontal navigation and zoom left alone');
  drawn=false;wheel();flush();drawn=true;assert(clicked.join()==='2','unpainted player ignored');
  video.style.opacity='0';wheel();flush();video.style.opacity='1';assert(clicked.join()==='2','hidden player behind cover ignored');
  media.classList.add('swiper-vertical');wheel();flush();media.classList.remove('swiper-vertical');
  assert(clicked.join()==='2','website native vertical swiper owns the gesture');
  wheel(video,100,0,{defaultPrevented:true});flush();assert(clicked.join()==='2','site-consumed wheel');
  drag('touchstart');drag('touchend',7,95,80);flush();assert(clicked.join()==='2,3','single finger up advances');
  wheel();flush();assert(clicked.join()==='2,3','no fabricated link at end');
  wheel(video,-95);flush();assert(clicked.join()==='2,3,2','previous real video');
  drag('touchstart');drag('touchend',7,250,160);flush();assert(clicked.join()==='2,3,2','horizontal touch ignored');
  drag('touchstart');listeners.touchcancel({});drag('touchend',7,95,80);flush();assert(clicked.join()==='2,3,2','cancelled touch ignored');
  wheel();url(0);flush();assert(clicked.join()==='2,3,2','native route change is never doubled');
  covers[0].click();clicked=[];
  const next=document.createElement('button');next.setAttribute('aria-label','下一条视频');next.textContent='>';document.querySelector('#noteContainer').append(next);
  next.onclick=()=>{native++;url(3);};wheel();flush();assert(native===1 && !clicked.length,'official next-video control has priority');
  next.remove();covers[0].click();clicked=[];covers[2].target='_blank';wheel();flush();
  assert(assigned.length===1 && assigned[0]===covers[2].href && !clicked.length,'new-window card uses same-view published URL');
  document.querySelector('.feeds-container').remove();url(0);wheel();flush();assert(!clicked.length && assigned.length===1,'standalone page has no implicit feed');
  return 'passed';
})()`
	p := filepath.Join(dir, "video.js")
	if err := os.WriteFile(p, []byte(js), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "swift", "-module-cache-path", dir, "testdata/xhs_follow_source_webkit.swift", p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WebKit: %s: %v", out, err)
	}
}
