package app

import (
	"context"
	"encoding/json"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type xhsOpeningNote struct {
	card          plugin.CatalogCard
	scale         float32
	serial        uint64
	watch         string
	watchDocument uint64
	cancel        context.CancelFunc
	timeout       *time.Timer
}

func (n *xhsOpeningNote) clear() {
	if n.cancel != nil {
		n.cancel()
	}
	if n.timeout != nil {
		n.timeout.Stop()
	}
	*n = xhsOpeningNote{}
}

func (a *app) xhsShowOfficialNote(p *pluginApp, card plugin.CatalogCard) {
	d, s := &p.xhsDiscovery, &p.xhsWeb
	d.note.clear()
	if s.view != nil && !s.failed && !s.loading && s.readyNote == card.ID && s.readyAccount == d.account && xhsSameFollowURL(s.view.Page().URL(), card.ID) {
		d.noteSeen = true
		a.xhsWebWake(p)
		a.xhsMarkNoteReturn(p, s.view, card.ID)
		return
	}
	d.note.card, d.note.serial = card, s.document
	d.note.scale = 1
	if a.win != nil {
		d.note.scale = max(1, float32(mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor)*a.zoomScale())
	}
	s.readyNote = ""
	a.xhsLoadOfficialLink(p, card.ID)
	if a.win != nil {
		req := s.request
		d.note.timeout = time.AfterFunc(18*time.Second, func() {
			a.post(func() {
				if d.note.card.ID == card.ID && !d.open && s.request == req {
					s.failed, s.loading = true, false
				}
			})
		})
	}
}

// Only an official note reached from this native list can return to it.
// Browsing the standalone website keeps the website's own close behavior.
func (a *app) xhsNativeNoteReturnID(p *pluginApp, href string) string {
	if !xhsWebNoteLink(href) {
		return ""
	}
	id := xhsSavedID(plugin.CatalogCard{ID: href})
	if id == "" {
		return ""
	}
	if d := &p.xhsDiscovery; !d.open && (d.noteURL != "" || d.returnFresh) {
		if d.returnFresh || id == xhsSavedID(plugin.CatalogCard{ID: d.noteURL}) {
			return id
		}
		if d.noteSeen {
			i := xhsCardIndex(d.cards, id, xhsSavedID)
			first := xhsCardIndex(d.cards, xhsSavedID(plugin.CatalogCard{ID: d.noteURL}), xhsSavedID)
			if i >= 0 && first >= 0 && d.cards[i].ContentKind == "video" && d.cards[first].ContentKind == "video" {
				return id
			}
		}
	}
	if f := &p.xhsAccountFeed; !f.open && f.noteURL != "" {
		if xhsSavedID(plugin.CatalogCard{ID: f.noteURL}) == id || (p.xhsWeb.followNoteSeen && xhsProfileID(f.noteURL) != "") {
			return id
		}
	}
	return ""
}

func (a *app) xhsMarkNoteReturn(p *pluginApp, view *mygo.WebView, href string) {
	s := &p.xhsWeb
	if view == nil || s.suspended || !s.styleReady {
		return
	}
	id := a.xhsNativeNoteReturnID(p, href)
	if id == "" || s.nativeCloseID == id || s.closeBinding == id {
		return
	}
	s.closeBinding = id
	doc, req := s.document, s.request
	quoted, _ := json.Marshal(id)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		result, _ := view.Page().EvalContext(ctx, `(() => {
  const id=`+string(quoted)+`;
  if (!document.documentElement || location.pathname.toLowerCase().replace(/\/$/,'').split('/').pop()!==id) return false;
  document.documentElement.setAttribute('data-mydouyin-xhs-native-note',id);
  return true;
})()`)
		a.post(func() {
			if s.view != view || s.suspended || s.request != req || s.document != doc || s.closeBinding != id {
				return
			}
			s.closeBinding = ""
			if result == true {
				s.nativeCloseID = id
			}
		})
	}()
}

// A committed page can still contain an empty image box. Keep showing the
// selected thumbnail until that document draws its actual contents. A
// first-party login or error immediately takes over instead.
func (a *app) xhsWaitForNote(p *pluginApp, view *mygo.WebView, href string) {
	d, s := &p.xhsDiscovery, &p.xhsWeb
	n := &d.note
	if d.open || n.card.ID == "" || s.suspended || n.serial == s.document || (n.watch == href && n.watchDocument == s.document) || !xhsWebURL(href) {
		return
	}
	cardID := n.card.ID
	expected := xhsSavedID(n.card)
	actual := xhsSavedID(plugin.CatalogCard{ID: href})
	if actual != "" && actual != expected {
		return
	}
	if n.cancel != nil {
		n.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	n.watch, n.watchDocument, n.cancel = href, s.document, cancel
	req, doc := s.request, s.document
	quoted, _ := json.Marshal(href)
	script := `new Promise(resolve => {
  const end = performance.now() + 3800;
  const check = () => {
    if (location.href !== ` + string(quoted) + `) { resolve('changed'); return; }
    const result = ` + xhsNoteReadinessJS + `;
    if (result !== 'pending' || performance.now() >= end) { resolve(result); return; }
    setTimeout(check, 110);
  };
  check();
})`
	go func() {
		result, _ := view.Page().EvalContext(ctx, script)
		a.post(func() {
			defer cancel()
			if s.request != req || s.document != doc || s.view != view || s.suspended || n.card.ID != cardID || n.watch != href {
				return
			}
			if result == "changed" || view.Page().URL() != href {
				n.watch = ""
				return
			}
			if result == "ready" && actual == expected {
				s.readyNote, s.readyAccount = cardID, d.account
				a.xhsWebRecordDocument(p, view, href)
			}
			// Unknown templates and slow media ultimately show the original
			// website, which owns its login, errors, and retry controls.
			n.clear()
		})
	}()
}

// The gallery already requested this cover. Share its bitmap while the
// selected website page loads, sized to the pane without covering the toolbar.
func (a *app) xhsNotePreview(c *ui.Context, p *pluginApp, card plugin.CatalogCard) {
	w, h := a.roomSize(c)
	ui.Column(c.Key("xhs-opening-note")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(pal.bg).Center().Padding(12).Gap(6).Children(func() {
		if p.img != nil {
			if item := p.img.m[card.PosterURL]; item != nil && item.bmp != nil {
				bmp := p.img.getSized(card.PosterURL, coverEdge)
				bw, bh := bmp.Size()
				vw, vh := xhsNoteCoverSize(bw, bh, p.xhsDiscovery.note.scale, w-a.pageLeft()-24, h-140)
				ui.Image(c, bmp).Size(vw, vh).Radius(11).Clip().Fit(ui.Contain).PassThrough()
			}
		}
		rawText(c, card.Title).FontSize(17).FontWeight(600).TextColor(pal.strong).MaxLines(2)
		if card.Remarks != "" {
			rawText(c, card.Remarks).FontSize(13).TextColor(pal.muted)
		}
		ui.Text(c, tl("正在加载笔记…")).FontSize(12).TextColor(pal.muted)
	})
}

func xhsNoteCoverSize(width, height int, screenScale, roomW, roomH float32) (float32, float32) {
	w, h := float32(max(1, width)), float32(max(1, height))
	scale := min(1/max(1, screenScale), min(300, max(1, roomW))/w, min(360, max(1, roomH))/h)
	return w * scale, h * scale
}
