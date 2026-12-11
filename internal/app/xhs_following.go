package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type xhsFollowingFeed struct {
	posts   map[string][]plugin.CatalogCard
	next    int
	version uint64
	gen     uint64
	failed  bool
	cancel  context.CancelFunc
}

func (f *xhsFollowingFeed) stop() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
		f.gen++
	}
}

// Read a small batch on demand. Show each author's published notes as they arrive.
// The callback runs on the UI loop and cannot update a feed that has been closed.
func (a *app) xhsLoadFollowing(p *pluginApp, authors []plugin.CatalogCard, more bool) {
	f := &p.xhsFollowing
	if p.inst == nil || f.cancel != nil || f.next >= len(authors) || (!more && f.next > 0) {
		return
	}
	if f.posts == nil {
		f.posts = make(map[string][]plugin.CatalogCard)
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	f.gen++
	gen := f.gen
	start, end := f.next, min(len(authors), f.next+3)
	go func() {
		defer cancel()
		for i := start; i < end; i++ {
			if ctx.Err() != nil {
				return
			}
			author := authors[i]
			page, err := a.xhsLoadProfile(ctx, p, author.AuthorURL)
			if ctx.Err() != nil {
				return
			}
			a.post(func() {
				if !a.pluginAlive(p) || f.gen != gen {
					return
				}
				if err != nil {
					f.failed = true
				} else {
					f.posts[xhsFollowID(author)] = a.xhsMatchPublicCovers(p, page).Cards
				}
				f.next = i + 1
				if f.next == end {
					f.cancel = nil
				}
			})
		}
	}()
}

func (a *app) xhsFollowingView(c *ui.Context, p *pluginApp) {
	w, _ := a.roomSize(c)
	inset := pluginPageInset(w)
	store := a.xhsPersonal(p)
	authors := store.Following()
	f := &p.xhsFollowing
	if f.version != store.followVersion {
		f.stop()
		f.version, f.next, f.failed = store.followVersion, 0, false
		for id := range f.posts {
			if xhsCardIndex(authors, id, xhsFollowID) < 0 {
				delete(f.posts, id)
			}
		}
	}
	a.xhsLoadFollowing(p, authors, false)
	ui.Scroll(c.Key("xhs-following")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(16).TrackScroll(&p.xhsFollowScroll).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("本机关注")).Grow(1).FontSize(20).FontWeight(700).TextColor(pal.strong)
			if len(authors) > 0 {
				a.pluginRefreshBtn(c, "xhs-follow-refresh", f.cancel != nil, func() {
					if f.cancel == nil {
						f.next, f.failed = 0, false
						a.xhsLoadFollowing(p, authors, true)
					}
				})
			}
		})
		if len(authors) == 0 {
			ui.Text(c, tl("在笔记中关注作者，就能在这里查看他们的公开笔记。")).FontSize(13).TextColor(pal.muted)
			return
		}
		ui.Row(c.Key("xhs-authors")).Wrap().Gap(8).Children(func() {
			for _, card := range authors {
				if ui.Button(c.Key("xhs-author:"+card.AuthorURL), rawStr(card.Remarks)).Clicked() {
					a.xhsOpenProfile(p, card.AuthorURL, card.Remarks)
				}
			}
		})
		seen := make(map[string]bool)
		var cards []plugin.CatalogCard
		appendCard := func(card plugin.CatalogCard) {
			id := xhsSavedID(card)
			if card.ContentKind == "preview" && card.Title != "" {
				id = xhsFollowID(card) + ":" + card.Title
			}
			if id != "" && !seen[id] && store.IsFollowing(card) {
				seen[id] = true
				cards = append(cards, card)
			}
		}
		for _, author := range authors {
			for _, card := range f.posts[xhsFollowID(author)] {
				appendCard(card)
			}
		}
		for _, section := range p.homeSections {
			for _, card := range section.Cards {
				appendCard(card)
			}
		}
		for _, card := range store.Saved() {
			appendCard(card)
		}
		for _, card := range authors {
			appendCard(card)
		}
		if f.failed {
			ui.Text(c, tl("部分作者的公开笔记暂未更新")).FontSize(13).TextColor(pal.muted)
		}
		a.xhsGallery(c, p, "xhs-followed-posts", cards)
		a.pluginLoadMoreBtn(c, "xhs-follow-more", f.cancel != nil, f.next < len(authors), func() { a.xhsLoadFollowing(p, authors, true) })
	})
}
