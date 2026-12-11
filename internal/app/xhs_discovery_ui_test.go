package app

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func TestXHSNativeDiscoveryReturnsToSameMasonryPosition(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	bundle, ok := plugin.BuiltinBundle(xhsPluginID)
	if !ok {
		t.Fatal("missing RedNote package")
	}
	manifest, err := a.applyInstalledBundle(bundle)
	if err != nil || manifest.DesktopView != "native_social" {
		t.Fatalf("discovery package selection: %q, %v", manifest.DesktopView, err)
	}
	t.Cleanup(a.pluginsClose)
	a.openExternalURL = func(url string) error {
		t.Fatalf("discovery unexpectedly sent note outside the app: %s", url)
		return nil
	}
	a.switchMode(pluginMode(xhsPluginID))
	p := a.activePlugin()
	tt.Frame()
	d := &p.xhsDiscovery
	if !d.open || !d.initialized {
		t.Fatal("first visit did not open the native discovery screen")
	}
	for i := 0; i < 36; i++ {
		d.cards = append(d.cards, plugin.CatalogCard{
			ID:    fmt.Sprintf("https://www.rednote.com/zh/discovery/item/%024x?xsec_source=fixture", i+1),
			Title: fmt.Sprintf("街头摄影 %02d", i+1), Remarks: "访客作者", ContentKind: "note",
		})
	}
	d.status, d.loading = "ready", false
	tt.Frame()
	for _, width := range []int{540, 760, 1140} {
		tt.SetSize(width, 760)
		tt.Frame()
		cols := map[int]bool{}
		for _, c := range d.cards {
			box, ok := tt.Find(c.Title)
			if !ok || box.Y >= 730 || box.Y+box.H < 80 {
				continue
			}
			if box.X < 0 || box.X+box.W > float32(width)+1 {
				t.Fatalf("at width %d, card %q overflows: %+v", width, c.Title, box)
			}
			cols[int(math.Round(float64(box.X)))] = true
		}
		wantColumns := 2
		if width == 1140 {
			wantColumns = 3
		}
		if len(cols) != wantColumns {
			t.Fatalf("at width %d, got %d columns, want %d", width, len(cols), wantColumns)
		}
		if tt.WebViewAt(float32(width)/2, 340) != nil {
			t.Fatal("a website surface covers the native grid")
		}
	}
	tt.Scroll(670, 375, 0, 300)
	tt.Frame()
	offset := d.scroll.Y
	if offset < 10 {
		t.Fatal("could not scroll discovery")
	}
	var selected plugin.CatalogCard
	for _, c := range d.cards {
		if box, ok := tt.Find(c.Title); ok && box.Y > 100 && box.Y < 610 {
			selected = c
			break
		}
	}
	if selected.ID == "" {
		t.Fatal("no selectable note visible after scrolling")
	}
	// A large desktop viewport can have more than 12 MiB of decoded covers.
	// Re-entering the gallery must show these in its first frame.
	ink := color.RGBA{R: 16, G: 221, B: 97, A: 255}
	pixels := image.NewRGBA(image.Rect(0, 0, 4, 4))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
	bitmap := ui.NewBitmap(pixels)
	for i := range d.cards[:20] {
		url := fmt.Sprintf("https://fixture.invalid/cover-%d.jpg", i)
		d.cards[i].PosterURL = url
		p.img.m[url] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2)))}
		p.img.m["xhs-cover:"+url] = &picture{bmp: bitmap, bytes: 1 << 20, used: p.img.frame}
		p.img.bytes += 1 << 20
	}
	tt.Frame()
	box, ok := tt.Find(selected.Title)
	if !ok {
		t.Fatal("could not locate the selected cover")
	}
	x, y := int(box.X+box.W/2), int(box.Y+25)
	if got := tt.Image().RGBAAt(x, y); got != ink {
		t.Fatalf("cached cover before opening = %v, want %v", got, ink)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(selected.Title)
	if pg := p.xhsLive.top(); pg == nil || pg.link != selected.ID || tt.WebViewAt(550, 350) != nil {
		t.Fatalf("selected card %q did not open its original URL", selected.Title)
	}
	click("关闭笔记")
	if !d.open || math.Abs(float64(d.scroll.Y-offset)) > 1 || len(d.cards) != 36 {
		t.Fatal("return from a note lost the discovery results or scroll position")
	}
	if got := tt.Image().RGBAAt(x, y); got != ink {
		t.Fatalf("first frame after returning to a cached cover = %v, want %v", got, ink)
	}
	// The same signed-out visitor can read the initial public page even when
	// the website asks them to sign in on the next page.
	d.account = "guest"
	d.apply(xhsDiscoveryPage{Status: "signin", Account: xhsWebAccount{Status: "guest"}}, true)
	tt.Frame()
	if len(d.cards) != 36 || math.Abs(float64(d.scroll.Y-offset)) > 1 || d.hasMore {
		t.Fatalf("guest pagination gate lost existing cards or position: %d cards, offset %.0f", len(d.cards), d.scroll.Y)
	}
	tt.Scroll(675, 380, 0, d.scroll.MaxY+400)
	tt.Frame()
	if _, ok := tt.Find("登录小红书"); !ok {
		t.Fatal("the end of the public gallery did not offer official sign-in")
	}
	if _, ok := tt.Find("打开发现网页版"); ok {
		t.Fatal("discovery exposes a second website layout")
	}
	tt.SetSize(540, 760)
	tt.Frame() // The narrow layout puts the dock label on screen once.
	click("发现")
	if !d.open || d.status != "unavailable" {
		t.Fatal("reselecting discovery did not request a fresh page in the headless window")
	}
	const creator = "507f191e810c19729de86100"
	a.xhsWebAccountChanged(p, xhsWebAccount{Status: "signedin", SelfURL: "https://www.rednote.com/zh/user/profile/" + creator})
	d.cards = []plugin.CatalogCard{selected}
	d.scroll.Y = 90
	a.xhsWebAccountChanged(p, xhsWebAccount{Status: "guest"})
	if len(d.cards) != 0 || d.scroll.Y != 0 {
		t.Fatal("signed-out visitor retained the previous account's discovery cards")
	}
}

func TestXHSAlbumEdgesAndCommentProfile(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	b, _ := plugin.BuiltinBundle(xhsPluginID)
	if _, err := a.applyInstalledBundle(b); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.pluginsClose)
	a.switchMode(pluginMode(xhsPluginID))
	p := a.activePlugin()
	const actor = "https://www.rednote.com/user/profile/aaaaaaaaaaaaaaaaaaaaaaaa"
	pg := &xhsLivePage{kind: "note", status: "ready", doc: xhsLiveSnapshot{Photos: []string{"one", "two", "three"}, Comments: []xhsLiveComment{{ID: "first", Name: "试读", Body: "一条评论", URL: actor}}}}
	p.xhsLive.pages = []*xhsLivePage{pg}
	for _, w := range []int{540, 1100} {
		tt.SetSize(w, 760)
		pg.photo = 1
		tt.Frame()
		tt.Frame()
		left, okL := tt.Find("上一张")
		right, okR := tt.Find("下一张")
		photo, ok := tt.Find("笔记封面")
		if !ok || !okL || !okR || left.W < 44 || right.H < 44 || left.X-photo.X > 18 || photo.X+photo.W-right.X-right.W > 18 || math.Abs(float64((left.Y+left.H/2)-(photo.Y+photo.H/2))) > 8 {
			t.Fatalf("width %d, image %+v, arrows %+v %+v", w, photo, left, right)
		}
		if err := tt.Click("下一张"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if pg.photo != 2 {
			t.Fatalf("wrong photo after click: %d", pg.photo)
		}
	}
	if err := tt.Click("查看试读的主页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if top := p.xhsLive.top(); top.kind != "profile" || top.link != actor {
		t.Fatal("comment avatar did not open its owner")
	}
	a.xhsLiveBack(p)
	tt.Frame()
	if p.xhsLive.top() != pg || pg.photo != 2 {
		t.Fatal("profile back lost the current slide")
	}
}
func TestXHSPullRefreshAtTopOnce(t *testing.T) {
	var state ui.ScrollState
	var pull xhsFeedPull
	count := 0
	handle := pull.handler(&state, func() { count++ })
	now := time.Now()
	send := func(dy float32, momentum bool) {
		now = now.Add(time.Millisecond * 12)
		handle(ui.InputEvent{Kind: ui.InputScroll, Time: now, DY: dy, Precise: true, Momentum: momentum})
	}
	state.Y = 200
	send(-120, false)
	state.Y = 0
	send(-30, false)
	send(-60, true)
	if count != 0 {
		t.Fatal("ordinary scroll or momentum refreshed")
	}
	send(-45, false)
	send(-80, false)
	if count != 1 {
		t.Fatal("pull should refresh exactly once")
	}
	now = now.Add(time.Second)
	send(-80, false)
	if count != 2 {
		t.Fatal("next pull could not refresh")
	}
}

func TestXHSDiscoveryPullOverCardAndPinnedChannel(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	bundle, _ := plugin.BuiltinBundle(xhsPluginID)
	if _, err := a.applyInstalledBundle(bundle); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.pluginsClose)
	a.switchMode(pluginMode(xhsPluginID))
	tt.Frame()
	p := a.activePlugin()
	d := &p.xhsDiscovery
	d.channels = []xhsDiscoveryChannel{{Label: "推荐", Selected: true}}
	for i := 0; i < 20; i++ {
		d.cards = append(d.cards, plugin.CatalogCard{ID: fmt.Sprintf("https://www.rednote.com/explore/%024x", i+1), Title: fmt.Sprintf("测试封面%d", i), ContentKind: "note"})
	}
	d.status = "ready"
	tt.Frame()
	box, ok := tt.Find(d.cards[0].Title)
	if !ok {
		t.Fatal("cover missing")
	}
	x, y := box.X+box.W/2, box.Y+16
	tt.Press(x, y)
	tt.Move(x, y+75)
	tt.Frame()
	if _, ok := tt.Find("松开刷新"); !ok {
		t.Fatal("no release feedback during card drag")
	}
	tt.Release(x, y+75)
	tt.Frame()
	if d.status != "unavailable" || p.xhsLive.top() != nil {
		t.Fatal("drag on a cover failed to refresh in place")
	}
	d.status = "ready"
	header, ok := tt.Find("推荐")
	if !ok {
		t.Fatal("pinned channel missing")
	}
	for i := 0; i < 8; i++ {
		tt.Scroll(header.X+header.W/2, header.Y+header.H/2, 0, -9)
	}
	tt.Frame()
	if d.status != "unavailable" {
		t.Fatal("small scroll events on pinned channel did not refresh")
	}
	if err := tt.Click(d.cards[0].Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if pg := p.xhsLive.top(); pg == nil || pg.link != d.cards[0].ID {
		t.Fatal("a new plain click should open the card")
	}
}
