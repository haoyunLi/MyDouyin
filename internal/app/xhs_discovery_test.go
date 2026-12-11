package app

import (
	"context"
	"testing"

	"douyin/internal/plugin"
)

func TestXHSDiscoveryMergesOfficialCardsAcrossPages(t *testing.T) {
	const base = "https://www.rednote.com/zh/discovery/item/"
	one := plugin.CatalogCard{ID: base + "673000000000000000000001?xsec_token=first", Title: "第一条"}
	two := plugin.CatalogCard{ID: base + "673000000000000000000002", Title: "第二条"}
	updated := plugin.CatalogCard{ID: base + "673000000000000000000001?xsec_token=latest", Title: "第一条更新"}
	d := xhsDiscovery{}
	channel := xhsDiscoveryChannel{Label: "推荐", Selected: true}
	d.apply(xhsDiscoveryPage{Cards: []plugin.CatalogCard{one}, Channels: []xhsDiscoveryChannel{channel}, Likes: map[string]string{one.ID: "1.2万"}, Status: "ready", HasMore: true}, false)
	d.scroll.Y = 125
	d.apply(xhsDiscoveryPage{Cards: []plugin.CatalogCard{updated, {ID: "https://example.org/explore/673000000000000000000002"}, two}, Status: "ready", HasMore: true}, true)
	if len(d.cards) != 2 || d.cards[0].ID != updated.ID || d.cards[0].Title != updated.Title || d.cards[1].ID != two.ID || d.likes[updated.ID] != "1.2万" || d.likes[one.ID] != "" {
		t.Fatalf("duplicate, wrong order or stale signed link/likes: %#v, %#v", d.cards, d.likes)
	}
	if d.scroll.Y != 125 || len(d.channels) != 1 || d.channels[0] != channel {
		t.Fatal("append lost the current channel or scroll offset")
	}
	for i := 0; i < 2; i++ {
		d.apply(xhsDiscoveryPage{Cards: []plugin.CatalogCard{two}, Status: "ready", HasMore: true}, true)
	}
	if d.hasMore || len(d.cards) != 2 {
		t.Fatal("a repeated source cursor continued requesting pages")
	}
}

func TestXHSDiscoveryKeepsExistingRowsWhenPaginationStops(t *testing.T) {
	const id = "https://www.rednote.com/zh/discovery/item/673000000000000000000001"
	for _, status := range []string{"signin", "blocked", "unavailable"} {
		t.Run(status, func(t *testing.T) {
			d := xhsDiscovery{cards: []plugin.CatalogCard{{ID: id}}, likes: map[string]string{id: "18"}, channels: []xhsDiscoveryChannel{{Label: "摄影", Selected: true}}}
			d.scroll.Y = 609
			retry := status == "unavailable"
			d.apply(xhsDiscoveryPage{Status: status, HasMore: retry}, true)
			if len(d.cards) != 1 || len(d.channels) != 1 || d.likes[id] != "18" || d.scroll.Y != 609 || d.status != status || d.hasMore != retry {
				t.Fatal("pagination erased readable content or offered the wrong retry state")
			}
			if !retry {
				d.apply(xhsDiscoveryPage{Status: status}, false)
				if len(d.cards) != 0 || d.scroll.Y != 0 || len(d.likes) != 0 {
					t.Fatal("initial gated page retained an older gallery")
				}
			}
		})
	}
}

func TestXHSDiscoveryOldAccountCannotRestoreAnOpenedNote(t *testing.T) {
	a, p := &app{}, &pluginApp{id: xhsPluginID}
	d := &p.xhsDiscovery
	const oldID = "507f1f77bcf86cd799439011"
	was := xhsWebAccount{Status: "signedin", SelfURL: "https://www.rednote.com/zh/user/profile/" + oldID}
	next := xhsWebAccount{Status: "guest"}
	d.initialized, d.account, d.noteURL = true, oldID, "https://www.rednote.com/zh/discovery/item/673000000000000000000001"
	d.cards = []plugin.CatalogCard{{ID: d.noteURL}}
	d.scroll.Y = 521
	ctx, cancel := context.WithCancel(context.Background())
	d.whoCancel = cancel
	a.xhsDiscoveryAccountChanged(p, was, next)
	if ctx.Err() == nil || len(d.cards) != 0 || d.noteURL != "" || d.scroll.Y != 0 || d.account != "guest" || !d.returnFresh {
		t.Fatal("account switch retained the note, offset, or pending identity reader")
	}
	if !a.xhsBackDiscovery(p) || !d.open || d.returnFresh || d.noteURL != "" || len(d.cards) != 0 {
		t.Fatal("back restored notes belonging to the previous account")
	}
}

func TestXHSDiscoveryNoteTransitionBelongsToTheSelectedCard(t *testing.T) {
	const base = "https://www.rednote.com/zh/discovery/item/"
	old := plugin.CatalogCard{ID: base + "673000000000000000000001", Title: "雪"}
	next := plugin.CatalogCard{ID: base + "673000000000000000000002", Title: "海"}
	a, p := &app{}, &pluginApp{id: xhsPluginID}
	d := &p.xhsDiscovery
	d.open, d.initialized, d.cards, d.scroll.Y = true, true, []plugin.CatalogCard{old, next}, 463
	p.xhsWeb.observed, _ = xhsWebRoute(old.ID)
	a.xhsOpenDiscoveryPost(p, next)
	for _, href := range []string{old.ID, xhsWebHome} {
		a.xhsWebLocation(p, href)
		if d.open || d.noteSeen || d.note.card.ID != next.ID || d.note.card.Title != next.Title || d.noteURL != next.ID {
			t.Fatal("a callback from the previous note dismissed the new selection")
		}
	}
	a.xhsWebLocation(p, next.ID)
	if !d.noteSeen {
		t.Fatal("selected document was not observed")
	}
	a.xhsWebLocation(p, xhsWebHome)
	if !d.open || d.note.card.ID != "" || d.scroll.Y != 463 || a.xhsBackDiscovery(p) {
		t.Fatal("website close did not restore the originating list exactly once")
	}
	a.xhsOpenDiscoveryPost(p, old)
	if !a.xhsBackDiscovery(p) || d.note.card.ID != "" || !d.open || d.scroll.Y != 463 {
		t.Fatal("back during initial navigation waited for the official page")
	}
}

func TestXHSFeedNoteWebsiteCloseRestoresFollowing(t *testing.T) {
	const note = "https://www.rednote.com/zh/discovery/item/673000000000000000000001"
	a, p := &app{}, &pluginApp{id: xhsPluginID}
	p.xhsAccountFeed.noteURL = note
	a.xhsWebLocation(p, xhsWebHome)
	if p.xhsAccountFeed.open {
		t.Fatal("old homepage callback closed the selected note")
	}
	a.xhsWebLocation(p, note)
	a.xhsWebLocation(p, xhsWebHome)
	if !p.xhsAccountFeed.open || p.root != pluginRootXHSFollowing || p.xhsAccountFeed.noteURL != "" {
		t.Fatal("official close returned to a different native tab")
	}
}

func TestXHSNoteCoverUsesActualPixelsAtWindowScale(t *testing.T) {
	for _, tc := range []struct {
		w, h                            int
		dpr, roomW, roomH, wantW, wantH float32
	}{
		{184, 246, 2, 2400, 1270, 92, 123},
		{640, 640, 1, 1800, 900, 300, 300},
		{640, 480, 2, 200, 400, 200, 150},
	} {
		w, h := xhsNoteCoverSize(tc.w, tc.h, tc.dpr, tc.roomW, tc.roomH)
		if w != tc.wantW || h != tc.wantH {
			t.Fatalf("preview %d×%d @%.1f rendered at %.1f×%.1f", tc.w, tc.h, tc.dpr, w, h)
		}
	}
}

func TestXHSNoteReturnAfterLateAccountConfirmation(t *testing.T) {
	const note = "https://www.rednote.com/zh/discovery/item/673000000000000000000001"
	guest := xhsWebAccount{Status: "guest"}
	a, p := &app{}, &pluginApp{id: xhsPluginID}
	d := &p.xhsDiscovery
	d.initialized, d.noteURL, d.noteSeen = true, note, true
	d.cards, d.scroll.Y = []plugin.CatalogCard{{ID: note}}, 287
	a.xhsDiscoveryAccountChanged(p, xhsWebAccount{}, guest)
	if d.account != "guest" || d.returnFresh || d.noteURL != note || !d.noteSeen || d.scroll.Y != 287 || len(d.cards) != 1 {
		t.Fatal("confirming the current guest discarded the origin of the open note")
	}
	a.xhsWebLocation(p, xhsWebHome)
	if !d.open || d.scroll.Y != 287 {
		t.Fatal("the official website close did not restore the guest gallery")
	}
	d.open, d.noteURL, d.noteSeen = false, note, true
	a.xhsDiscoveryAccountChanged(p, guest, xhsWebAccount{Status: "signedin", SelfURL: "https://www.rednote.com/zh/user/profile/507f1f77bcf86cd799439011"})
	if !d.returnFresh || len(d.cards) != 0 || d.scroll.Y != 0 || a.xhsNativeNoteReturnID(p, note) == "" {
		t.Fatal("a changed account must return to a fresh list without losing its return control")
	}
	a.xhsWebLocation(p, xhsWebHome)
	if !d.open || d.returnFresh || len(d.cards) != 0 {
		t.Fatal("return after an account change restored old cards")
	}
}
