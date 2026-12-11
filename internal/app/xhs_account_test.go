package app

import (
	"github.com/egoist/mygo/ui"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"douyin/internal/plugin"
)

func TestXHSOfficialWebsiteReaderBackdrop(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("set MYDOUYIN_TEST_WEBKIT=1 on macOS for the isolated WebKit fixture")
	}
	const fixture = `
(() => {
  for (const className of ['note-detail-mask', 'outer-link-container']) {
    const mask = document.createElement('div');
    mask.className = className;
    mask.innerHTML = '<main id="noteContainer"><button>下一张</button><input placeholder="评论"></main><button class="close-circle">关闭</button>';
    document.body.append(mask);
    const article = mask.firstElementChild;
    const photo = article.querySelector('button');
    const comment = article.querySelector('input');
    const close = mask.querySelector('.close-circle');
    let photoClicks = 0;
    photo.addEventListener('click', () => photoClicks++);
    comment.addEventListener('click', () => comment.focus());
    close.addEventListener('click', () => mask.remove());
    for (const type of ['pointerover','pointermove','pointerout','mouseover','mousemove','mouseout'])
      mask.dispatchEvent(new MouseEvent(type, {bubbles:true}));
    if (!article.isConnected) throw Error(className + ': hovering dismissed the note');
    photo.click(); comment.click();
    if (photoClicks !== 1 || document.activeElement !== comment) throw Error(className + ': blocked reader control');
    photo.dispatchEvent(new PointerEvent('pointerdown', {bubbles:true, button:0, isPrimary:true, clientX:10, clientY:20}));
    mask.dispatchEvent(new MouseEvent('click', {bubbles:true, button:0, detail:1, clientX:60, clientY:20}));
    if (!article.isConnected) throw Error(className + ': dragging out of the note dismissed it');
    mask.click();
    if (article.isConnected) throw Error(className + ': clicking the backdrop did not close the note');
    document.body.append(mask);
    close.click();
    if (article.isConnected) throw Error(className + ': explicit close was blocked');
    mask.replaceChildren();
    document.body.append(mask);
    mask.addEventListener('click', () => mask.remove(), {once:true});
    mask.click();
    if (mask.isConnected) throw Error(className + ': unrelated overlay was intercepted');
  }
  return 'passed';
})()`
	path := filepath.Join(t.TempDir(), "reader.js")
	if err := os.WriteFile(path, []byte(xhsWebChromeScript+";\n"+fixture), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "swift", "-module-cache-path", t.TempDir(), "testdata/xhs_follow_source_webkit.swift", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WebKit reader fixture: %s: %v", output, err)
	}
}

func TestXHSOfficialWebsiteMinimumWidth(t *testing.T) {
	p := &pluginApp{id: xhsPluginID, manifest: plugin.Manifest{ID: xhsPluginID, DesktopView: "official_web"}}
	a := &app{activePluginID: xhsPluginID, mode: pluginMode(xhsPluginID), plugins: map[string]*pluginApp{xhsPluginID: p}}
	check := func(want int) {
		t.Helper()
		w, h := a.modeMinSize()
		if w != want || h != minWinH {
			t.Fatalf("minimum window size = %d×%d, want %d×%d", w, h, want, minWinH)
		}
	}
	check(540)
	a.split.on = true
	check(minWinW)
	a.split.detached = true
	check(540)
	a.split.on, a.split.detached = false, false
	p.manifest.DesktopView = ""
	check(minWinW)
	a.mode = modeDouyin
	check(minWinW)
}

func TestXHSOfficialWebsiteUsesSharedDockAndReopensOriginalNotes(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	a.loadSettings(filepath.Join(t.TempDir(), "settings.json"))
	a.openExternalURL = func(raw string) error {
		t.Fatalf("official plugin opened an external browser: %s", raw)
		return nil
	}
	bundle, ok := plugin.BuiltinBundle(xhsPluginID)
	if !ok {
		t.Fatal("missing RedNote market package")
	}
	m, err := a.applyInstalledBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.pluginsClose)
	// An installed package from before native discovery still uses the website shell.
	m.DesktopView = "official_web"
	a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		return &plugin.BaseInstance{M: man, Hist: hist}, nil
	})
	a.switchMode(pluginMode(xhsPluginID))
	p := a.activePlugin()
	tt := newTester(a)
	tt.Frame()
	if p.homeLoaded || p.homeLoading || p.player != nil {
		t.Fatal("opening the official site also loaded the legacy catalog")
	}
	for _, label := range []string{"返回", "刷新", "网站菜单", "登录小红书"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("native browser action missing: %s", label)
		}
	}
	history, ok := tt.Find("历史")
	if !ok {
		t.Fatal("missing shared history button")
	}
	for _, tab := range []struct {
		label  string
		root   pluginRootKind
		action string
	}{{"视频", pluginRootXHSVideos, "video"}, {"我的", pluginRootXHSMine, "me"}, {"发现", pluginRootHome, "discover"}} {
		r, ok := tt.Find(tab.label)
		if !ok || r.X != history.X || r.W != history.W || r.Y <= history.Y {
			t.Fatalf("dock label %q is outside the shared rail: %+v", tab.label, r)
		}
		before, activeRoot := p.xhsWeb.request, p.root
		if err := tt.Click(tab.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.root != activeRoot || xhsRootAction(tab.root) != tab.action || p.xhsWeb.request == before || p.top() != nil || p.player != nil {
			t.Fatalf("dock label %q did not request the official website action", tab.label)
		}
	}
	const original = "https://www.rednote.com/zh/discovery/item/507f1f77bcf86cd799439012"
	const shared = original + "?xsec_source=share"
	a.pluginOpenCardFor(p, plugin.CatalogCard{ID: shared, ContentKind: "video", Playable: true})
	if p.xhsWeb.target != shared || p.top() != nil || p.player != nil {
		t.Fatal("shared post did not target the original official page")
	}
	a.xhsRecordWebNote(p, shared+"#comments", "港口日落")
	entry, ok := p.hist.Get(original)
	if !ok || entry.Title != "港口日落" || entry.VariantID != original {
		t.Fatal("a visited official page was not recorded under its canonical URL")
	}
	a.pluginOpenHistoryEntryFor(p, entry)
	if p.xhsWeb.target != original || p.top() != nil || p.player != nil {
		t.Fatal("reopening history mounted a legacy reader")
	}
	tt.SetSize(540, 760)
	tt.Frame()
	if _, ok := tt.Find("网站菜单"); ok {
		t.Fatal("compact header duplicates the website's mobile menu")
	}
	for _, rightInset := range []float32{0, 138} {
		if rightInset > 0 {
			// Keep room for the host's left controls as well in the macOS test window.
			tt.SetSize(615, 760)
			tt.SetTitleBar(ui.TitleBar{Right: rightInset})
			tt.Frame()
		}
		var right float32
		for _, label := range []string{"切换模式", "返回", "刷新", "下载列表", "登录小红书"} {
			bounds, ok := tt.Find(label)
			if !ok || bounds.X < right || bounds.X+bounds.W > float32(tt.Image().Bounds().Dx())-rightInset {
				t.Fatalf("compact header action %q overlaps or is clipped: %+v (previous right %.0f, inset %.0f)", label, bounds, right, rightInset)
			}
			right = bounds.X + bounds.W
		}
	}
}
