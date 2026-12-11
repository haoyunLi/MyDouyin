package app

import (
	"context"
	"encoding/json"
	"time"

	"douyin/internal/plugin"
)

// Supply just the two neighbours of the selected native card. A note opened
// from a share, the homepage of another account, or another channel cannot
// acquire a playlist from a previously viewed discovery feed.
func (a *app) xhsBindDiscoveryVideo(p *pluginApp, href string) {
	d, view := &p.xhsDiscovery, p.xhsWeb.view
	if d.noteURL == "" || view == nil {
		return
	}
	id := xhsSavedID(plugin.CatalogCard{ID: href})
	i := xhsCardIndex(d.cards, id, xhsSavedID)
	if i < 0 || d.cards[i].ContentKind != "video" {
		return
	}
	neighbour := func(step int) string {
		for j := i + step; j >= 0 && j < len(d.cards); j += step {
			card := d.cards[j]
			if card.ContentKind == "video" && xhsWebNoteLink(card.ID) {
				return card.ID
			}
		}
		return ""
	}
	adjacent, _ := json.Marshal(map[string]string{"id": id, "previous": neighbour(-1), "next": neighbour(1)})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		link, _ := json.Marshal(href)
		_, _ = view.Page().EvalContext(ctx, "if (location.href === "+string(link)+") window.__myDouyinDiscoveryStep = "+string(adjacent))
	}()
}
