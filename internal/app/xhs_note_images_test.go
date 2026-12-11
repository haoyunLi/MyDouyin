package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestXHSNoteImagesRendered(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("set MYDOUYIN_TEST_WEBKIT=1 on macOS for the isolated WebKit fixture")
	}
	js := `
const status = () => ` + xhsNoteReadinessJS + `;
const eq = (want, name) => { const got=status(); if(got!==want) throw new Error(name+': '+got+' != '+want); };
const src = (color,w=240,h=320) => 'data:image/svg+xml,'+encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="'+w+'" height="'+h+'"><rect width="100%" height="100%" fill="'+color+'"/></svg>');
let clock=1000;Object.defineProperty(performance,'now',{value:()=>clock});
const waitReady = async () => { for(let i=0;i<50;i++){ if(status()==='ready')return; await new Promise(r=>setTimeout(r,10)); } throw new Error('decode never ready'); };
document.body.innerHTML='<style>body{margin:0}.media-container,.swiper-slide,img,video{width:150px;height:220px}.swiper-slide{position:absolute;top:0}#noteContainer{height:300px}</style><div id="noteContainer"><div class="media-container"><div class="swiper-slide swiper-slide-active"><img></div><div class="swiper-slide"><img></div></div><div id="detail-desc">Caption</div></div>';
const media=document.querySelector('.media-container'),photo=media.querySelector('img'),other=media.lastElementChild.firstElementChild;
other.src=src('red');await other.decode();
eq('pending','inactive slide, caption and empty active image');
photo.src=src('blue');await photo.decode();await waitReady();
photo.src=src('green');eq('pending','reused img must decode new source');await photo.decode();await waitReady();
media.style.opacity='0';eq('pending','covered or fading invisible photo');media.style.opacity='1';
photo.style.cssText='width:500px;height:660px';photo.src=src('gray',184,246);await photo.decode();
eq('pending','184px intermediate');await Promise.resolve();clock+=1100;eq('pending','intermediate still enlarged');
photo.src=src('white',1080,1521);await photo.decode();await waitReady();
photo.src=src('purple',184,246);await photo.decode();eq('pending','legitimate small source initially held');
await new Promise(r=>setTimeout(r,10));clock+=1300;eq('ready','small original eventually visible');
const note=document.querySelector('#noteContainer');note.style.cssText='transform-origin:top left;transform:scale(.4)';
photo.src=src('orange',640,853);await photo.decode();eq('pending','dialog still at discovery-cover scale');
await new Promise(r=>setTimeout(r,10));eq('pending','opening transform still active');note.style.transform='none';eq('ready','dialog settled');
media.innerHTML='<video poster="data:,pending"></video>';eq('pending','poster attribute alone');
const player=media.firstElementChild;
Object.defineProperties(player,{readyState:{get:()=>2},videoWidth:{get:()=>480},videoHeight:{get:()=>640}});
eq('ready','video with frame');
const gate=document.createElement('div');gate.className='login-modal';gate.textContent='登录';document.body.prepend(gate);
eq('gate','official gate supersedes visible note');gate.remove();
const alert=document.createElement('div');alert.className='error-page';alert.textContent='笔记已删除';document.body.prepend(alert);
eq('error','official error');alert.remove();
media.remove();eq('pending','caption precedes media hydration');clock+=650;eq('ready','stable text-only note');
document.body.innerHTML='<div class="feeds-container"><img></div>';eq('pending','discovery is not the note');
history.replaceState({},'', '/website-login/error');eq('gate','official verification route');
return 'passed';`
	dir := t.TempDir()
	script := filepath.Join(dir, "images.js")
	if err := os.WriteFile(script, []byte(js), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "swift", "-module-cache-path", dir, "testdata/xhs_note_images_webkit.swift", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WebKit: %s: %v", out, err)
	}
}
