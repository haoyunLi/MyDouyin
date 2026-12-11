package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

const (
	xhsPluginID          = "xiaohongshu"
	xhsMarketDescription = "在 MyDouyin 中登录小红书、浏览图文和视频，使用账号关注与收藏。"
)

var xhsMarketItem = sync.OnceValue(func() plugin.MarketItem {
	b, _ := plugin.BuiltinBundle(xhsPluginID)
	var m plugin.Manifest
	_ = json.Unmarshal(b.ManifestJSON, &m)
	return plugin.MarketItem{
		ID: m.ID, Name: m.Name, Label: m.Label, LabelEn: "RedNote", Version: m.Version,
		Group: m.Group, AccentColor: m.AccentColor, IconPNG: b.Files[m.IconPNG], Capabilities: m.Capabilities,
		Description: xhsMarketDescription, Tags: []string{"小红书"},
	}
})

func desktopMarketItems(items []plugin.MarketItem) []plugin.MarketItem {
	if slices.ContainsFunc(items, func(it plugin.MarketItem) bool { return it.ID == xhsPluginID }) {
		return items
	}
	item := xhsMarketItem()
	item.DescriptionEn = enText[xhsMarketDescription]
	return append(items, item)
}

// Accepted public note and share URLs for native content lookups.
func xhsSiteURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "xiaohongshu.com", "www.xiaohongshu.com", "rednote.com", "www.rednote.com", "xhslink.com", "xhslink.cn":
		return true
	}
	return false
}

// Preserve the published profile link. Display names alone never identify an account.
func xhsApplyAuthor(card *plugin.CatalogCard, authorURL, name string) {
	if card.AuthorURL == "" && xhsProfileID(authorURL) != "" {
		card.AuthorURL = authorURL
		card.Remarks = pluginFirstNonEmpty(name, card.Remarks)
	}
}

// Older history rows only stored a display name. Look for the same note in the
// loaded catalog first; opening its article can fill in the public byline later.
func (a *app) xhsRestoreAuthor(p *pluginApp, card *plugin.CatalogCard) {
	if card.AuthorURL != "" {
		return
	}
	key := xhsSavedID(*card)
	if key == "" {
		return
	}
	recover := func(cards []plugin.CatalogCard) bool {
		for _, c := range cards {
			if xhsSavedID(c) == key && xhsProfileID(c.AuthorURL) != "" {
				xhsApplyAuthor(card, c.AuthorURL, c.Remarks)
				if card.ContentKind == "" {
					card.ContentKind = c.ContentKind
				}
				return true
			}
		}
		return false
	}
	for _, s := range p.homeSections {
		if recover(s.Cards) {
			return
		}
	}
	if p.catalog != nil && recover(p.catalog.items) {
		return
	}
	recover(a.xhsPersonal(p).Saved())
}

func xhsTextKind(kind string) bool { return kind == "note" || kind == "share" }

func xhsShareQuery(s string) bool {
	return strings.Contains(strings.ToLower(s), "://")
}

// Picture and text notes stay in the same navigation stack as search results.
func (a *app) xhsOpenNote(p *pluginApp, card plugin.CatalogCard) {
	if top := p.top(); top != nil && (top.kind == pluginPagePlayer || top.kind == pluginPageNote) {
		a.pluginPopFor(p)
	}
	pg := &pluginPage{kind: pluginPageNote, note: card}
	p.push(pg)
	if p.hist != nil {
		p.hist.Put(plugin.HistoryEntry{VariantID: card.ID, Title: card.Title, PosterURL: card.PosterURL, ContentKind: card.ContentKind, Remarks: card.Remarks, AuthorURL: card.AuthorURL})
	}
	a.recordItem(hub.Item{Source: p.hubSource(), ID: card.ID, Title: card.Title, Author: card.Remarks, Cover: card.PosterURL})
	a.xhsReadNote(p, pg, card)
}

// The discovery index and history keep summaries. Load the full text when opened.
func (a *app) xhsReadNote(p *pluginApp, pg *pluginPage, card plugin.CatalogCard) {
	pg.reading = true
	if pg.articleCancel != nil || pg.articleLoaded {
		return
	}
	if len(pg.photos) == 0 && card.PosterURL != "" {
		pg.photos = []string{card.PosterURL}
	}
	if p.inst == nil || (card.ContentKind == "video" && card.Description != "" && card.AuthorURL != "") {
		pg.articleLoaded = true
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
	pg.articleCancel = cancel
	inst := p.inst
	pg.articleGen++
	gen := pg.articleGen
	public := a.win != nil && xhsSiteURL(card.ID)
	go func() {
		defer cancel()
		var article xhsArticle
		if public {
			article, _ = a.xhsPublicArticle(ctx, card.ID)
		}
		desc := pluginFirstNonEmpty(article.Description, card.Description)
		if (desc == "" || (article.AuthorURL == "" && card.AuthorURL == "")) && ctx.Err() == nil {
			if d, err := inst.Detail(ctx, card.ID); err == nil && d.Card.ID == card.ID {
				desc = pluginFirstNonEmpty(desc, d.Description, d.Card.Description)
				if article.AuthorURL == "" && xhsProfileID(d.Card.AuthorURL) != "" {
					article.AuthorURL = d.Card.AuthorURL
					article.Author = pluginFirstNonEmpty(article.Author, d.Card.Remarks)
				}
			}
		}
		a.post(func() {
			if !a.pluginAlive(p) || p.top() != pg || pg.articleGen != gen {
				return
			}
			pg.articleCancel = nil
			pg.articleLoaded = true
			if len(article.Images) > 0 {
				pg.photos = article.Images
				pg.photoIndex = min(pg.photoIndex, len(pg.photos)-1)
			}
			if pg.kind == pluginPageNote {
				xhsApplyAuthor(&pg.note, article.AuthorURL, article.Author)
				pg.note.Description = desc
				pg.note.Title = pluginFirstNonEmpty(article.Title, pg.note.Title)
				pg.note.Remarks = pluginFirstNonEmpty(article.Author, pg.note.Remarks)
				if p.hist != nil && pg.note.AuthorURL != "" {
					if h, ok := p.hist.Get(pg.note.ID); ok && h.AuthorURL == "" {
						h.AuthorURL, h.Remarks = pg.note.AuthorURL, pg.note.Remarks
						p.hist.Put(h)
					}
				}
			} else if pg.player != nil {
				xhsApplyAuthor(&pg.player.card, article.AuthorURL, article.Author)
				pg.player.detail.Description = desc
			}
		})
	}()
}

func (a *app) xhsArticleText(c *ui.Context, p *pluginApp, card plugin.CatalogCard) {
	ui.Scroll(c.Key("xhs-note")).Grow(1).MinWidth(0).Padding(8, 12, 20, 12).Gap(12).Children(func() {
		rawText(c, card.Title).FontSize(19).FontWeight(600).TextColor(pal.strong)
		if author := pluginFirstNonEmpty(card.Remarks, strings.Join(card.Actors, "、")); author != "" {
			rawText(c, author).FontSize(12.5).TextColor(pal.muted)
		}
		if card.Description != "" {
			rawText(c, card.Description).FontSize(14).LineHeight(1.55).TextColor(pal.text)
		}
		a.xhsTryVideoButton(c, p, card)
		a.xhsNoteActions(c, p, card)
	})
}

func (a *app) xhsPhotos(c *ui.Context, p *pluginApp, pg *pluginPage) {
	ui.Box(c.Key("xhs-note-picture")).Grow(1).MinHeight(140).Radius(10).Clip().Center().Background(pal.well).Label(tl("笔记封面")).Children(func() {
		if p.img != nil && len(pg.photos) > 0 {
			if bmp := p.img.getSized(pg.photos[pg.photoIndex], 1280); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Bottom(0).Left(0).Right(0).Fit(ui.Contain).PassThrough()
			}
		}
		if len(pg.photos) > 1 {
			ui.Row(c.Key("xhs-photo-controls")).Absolute().Bottom(12).Height(32).Radius(16).PaddingX(4).Gap(6).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
				if iconButton(c.Key("xhs-photo-prev"), iconBack, 16, white, "上一张").Disabled(pg.photoIndex == 0).Clicked() {
					pg.photoIndex--
				}
				rawText(c, fmt.Sprintf("%d / %d", pg.photoIndex+1, len(pg.photos))).FontSize(12).TextColor(white)
				if iconButton(c.Key("xhs-photo-next"), iconNext, 16, white, "下一张").Disabled(pg.photoIndex+1 == len(pg.photos)).Clicked() {
					pg.photoIndex++
				}
			})
		}
	})
}

func (a *app) xhsPasteButton(c *ui.Context, p *pluginApp) {
	if ui.Button(c.Key("xhs-paste"), tl("粘贴分享链接")).AlignSelf(ui.Start).Clicked() {
		if input := strings.TrimSpace(pluginClipboardText()); xhsShareQuery(input) {
			p.searchQuery = input
			a.pluginSearchFor(p, input)
		} else {
			a.toast = tl("请先复制小红书笔记的分享链接")
		}
	}
}

func (a *app) xhsTryVideoButton(c *ui.Context, p *pluginApp, card plugin.CatalogCard) {
	if card.ContentKind != "share" || !xhsSiteURL(card.ID) {
		return
	}
	if ui.Button(c.Key("xhs-try-video"), tl("试播视频")).AlignSelf(ui.Start).Clicked() {
		f := p.top().feed
		a.pluginPopFor(p)
		card.ContentKind, card.Playable = "video", true
		a.pluginOpenCardFor(p, card)
		p.top().feed = f
	}
}

type xhsFeed struct {
	source                 *xhsLivePage
	fromDiscovery, waiting bool
	cards                  []plugin.CatalogCard
	index                  int
	wheelAt                time.Time
	pressX, pressY         float32
	pressed                bool
}

func (a *app) xhsOpenGalleryCard(p *pluginApp, cards []plugin.CatalogCard, selected int) {
	card := cards[selected]
	if p.xhsNativeSocial() {
		a.xhsLiveCard(p, cards, selected)
		return
	}
	if p.xhsDiscovery.open {
		a.xhsOpenDiscoveryPost(p, card)
		return
	}
	if p.xhsWebEnabled() && p.xhsAccountFeed.open {
		a.xhsOpenFollowPost(p, card)
		return
	}
	if card.ContentKind != "video" {
		a.pluginOpenCardFor(p, card)
		return
	}
	f := &xhsFeed{}
	for i, v := range cards {
		if v.ContentKind != "video" {
			continue
		}
		if i == selected {
			f.index = len(f.cards)
		}
		f.cards = append(f.cards, v)
	}
	a.xhsShowFeedItem(p, f)
}

func (a *app) xhsShowFeedItem(p *pluginApp, f *xhsFeed) {
	// The native player's replacement path preserves the underlying gallery.
	a.pluginOpenCardFor(p, f.cards[f.index])
	if top := p.top(); top != nil {
		top.feed = f
	}
}

func (a *app) xhsStep(p *pluginApp, delta int) {
	if p.xhsNativeSocial() {
		a.xhsLiveStep(p, delta)
		return
	}
	pg := p.top()
	if pg == nil || pg.feed == nil || pg.reading {
		return
	}
	f := pg.feed
	next := f.index + delta
	if next < 0 || next >= len(f.cards) {
		return
	}
	f.index = next
	a.xhsShowFeedItem(p, f)
}

// The trackpad emits a burst plus momentum per physical swipe, as in Douyin.
func (a *app) xhsFeedInput(p *pluginApp, f *xhsFeed, tap func(ui.InputEvent) bool) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			if ev.Mods != 0 || ev.DY == 0 || math.Abs(float64(ev.DX)) >= math.Abs(float64(ev.DY)) {
				return false
			}
			if ev.Momentum {
				return true
			}
			if ev.Precise {
				same := !f.wheelAt.IsZero() && ev.Time.Sub(f.wheelAt) < 200*time.Millisecond
				f.wheelAt = ev.Time
				if same {
					return true
				}
			}
			a.xhsStep(p, onOff(ev.DY > 0, 1, -1))
			return true
		case ui.InputPointerDown:
			if ev.Button == 0 {
				f.pressX, f.pressY, f.pressed = ev.X, ev.Y, true
			}
		case ui.InputPointerUp:
			dy, dx := ev.Y-f.pressY, ev.X-f.pressX
			wasPressed := f.pressed
			f.pressed = false
			if wasPressed && !ev.Canceled && math.Abs(float64(dy)) >= 48 && math.Abs(float64(dy)) > math.Abs(float64(dx)) {
				a.xhsStep(p, onOff(dy < 0, 1, -1))
				return true
			}
		}
		if tap != nil {
			return tap(ev)
		}
		return false
	}
}

func (a *app) xhsItemView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	card := pg.note
	if pg.kind == pluginPagePlayer && p.player != nil {
		card = p.player.card
		if card.Description == "" {
			card.Description = p.player.detail.Description
		}
	}
	winW, _ := a.roomSize(c)
	inset := pluginPageInset(winW)
	if pg.reading || pg.kind == pluginPageNote {
		if !pg.articleLoaded && pg.articleCancel == nil {
			a.xhsReadNote(p, pg, card)
		}
		ui.Column(c.Key("xhs-article")).Grow(1).MinHeight(0).Padding(4, inset, 12, inset).Children(func() {
			if pg.kind == pluginPagePlayer && iconButton(c.Key("xhs-close-article"), iconBack, 16, pal.muted, "返回笔记流").Clicked() {
				pg.reading = false
			}
			sideBySide := winW-a.pageLeft() >= 680
			body := ui.Column(c.Key("xhs-reader-layout")).Grow(1).MinHeight(0).Gap(12)
			if sideBySide {
				body.Row()
			}
			body.Children(func() {
				withPicture := pg.kind == pluginPagePlayer || len(pg.photos) > 0
				if pg.kind == pluginPagePlayer && p.player != nil {
					a.pluginStage(c, p, p.player, false)
				} else if len(pg.photos) > 0 {
					a.xhsPhotos(c, p, pg)
				}
				txt := ui.Column(c.Key("xhs-article-body")).MinHeight(0).Grow(1)
				if sideBySide && withPicture {
					txt.MaxWidth(min(420, (winW-a.pageLeft())*0.42))
				}
				txt.Children(func() { a.xhsArticleText(c, p, card) })
			})
		})
		return
	}
	ui.Column(c.Key("xhs-feed-item")).Grow(1).MinHeight(0).Padding(4, inset, 12, inset).Gap(8).Children(func() {
		if p.player != nil {
			a.pluginStage(c, p, p.player, false)
		}
		ui.Row(c.Key("xhs-feed-caption")).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				rawText(c, card.Title).FontSize(16).FontWeight(600).TextColor(pal.strong).MaxLines(2)
				if author := pluginFirstNonEmpty(card.Remarks, strings.Join(card.Actors, "、")); author != "" {
					rawText(c, author).FontSize(12.5).TextColor(pal.muted).SingleLine()
				}
			})
			if ui.Button(c.Key("xhs-read"), tl("查看笔记")).Clicked() {
				a.xhsReadNote(p, pg, card)
			}
			if f := pg.feed; f != nil && len(f.cards) > 1 {
				if iconButton(c.Key("xhs-prev"), iconChevronUp, 17, pal.muted, "上一篇笔记").Disabled(f.index == 0).Clicked() {
					a.xhsStep(p, -1)
				}
				if iconButton(c.Key("xhs-next"), iconChevronDown, 17, pal.muted, "下一篇笔记").Disabled(f.index+1 >= len(f.cards)).Clicked() {
					a.xhsStep(p, 1)
				}
			}
		})
		a.xhsNoteActions(c, p, card)
	})
}

func (a *app) xhsCoverPreview(c *ui.Context, p *pluginApp, pg *pluginPage) {
	winW, _ := a.roomSize(c)
	inset := pluginPageInset(winW)
	ui.Column(c.Key("xhs-cover-preview")).Grow(1).MinHeight(0).Padding(4, inset, 12, inset).Gap(6).Children(func() {
		a.xhsPhotos(c, p, pg)
		rawText(c, pg.note.Title).FontSize(16).FontWeight(600).TextColor(pal.strong)
		if pg.note.Remarks != "" {
			rawText(c, pg.note.Remarks).FontSize(12.5).TextColor(pal.muted)
		}
		ui.Text(c, tl("此主页仅提供封面预览。")).FontSize(12.5).TextColor(pal.muted)
	})
}

// Use the same shortest-column placement as the other native waterfall view.
// The source dimensions reserve cover space before thumbnails arrive.
func (a *app) xhsGallery(c *ui.Context, p *pluginApp, key string, cards []plugin.CatalogCard) {
	winW, _ := a.roomSize(c)
	const gap float32 = 16
	width := max(1, winW-a.pageLeft()-2*pluginPageInset(winW)-barGutter)
	cols := max(1, min(5, int((width+gap)/194)))
	if p.xhsDiscovery.open {
		cols = max(1, min(10, int((width+gap)/278)))
	}
	if width >= 300 {
		cols = max(2, cols)
	}
	cardW := (width - gap*float32(cols-1)) / float32(cols)
	height := func(i int) float32 {
		ratio := cards[i].PosterAspectRatio
		if ratio <= 0 || math.IsNaN(ratio) {
			ratio = 0.75
		}
		return cardW / float32(max(0.48, min(2.1, ratio)))
	}
	buckets := hgDistributeMasonry(len(cards), cols, gap, func(i int) float32 { return height(i) + 63 })
	var lookahead []string
	prefix, edge := "", coverEdge
	if p.xhsNativeSocial() {
		prefix, edge = "xhs-cover:", xhsGalleryImageEdge
	}
	ui.Row(c.Key(key + "-waterfall")).Gap(gap).AlignItems(ui.Start).Children(func() {
		for col, indices := range buckets {
			ui.Column(c.Key(fmt.Sprintf("%s:column:%d", key, col))).Width(cardW).Gap(gap).Children(func() {
				for _, i := range indices {
					card := cards[i]
					id := fmt.Sprintf("%s:%d:%s", key, i, card.ID)
					coverOnly := card.ContentKind == "preview" && card.ID == ""
					if coverOnly {
						card.PosterURL = xhsPublicImageURL(card.PosterURL)
					}
					interactive := card.ID != "" || (coverOnly && card.PosterURL != "")
					label := card.Title
					if coverOnly {
						if p.xhsWebEnabled() {
							label = tl("在作者主页打开") + " " + card.Title
						} else {
							label = tl("查看封面") + " " + card.Title
						}
					}
					var tile ui.Element
					if interactive {
						tile = ui.ButtonBase(c.Key(id)).Column().FocusRing(false).Label(rawStr(label))
						if coverOnly {
							tile.Tooltip(tl(onOff(p.xhsWebEnabled(), "在作者主页打开", "查看封面")))
						}
					} else {
						tile = ui.Column(c.Key(id))
					}
					hover := interactive && tile.Hovered()
					tile.Width(cardW).Gap(6).AlignItems(ui.Stretch).Children(func() {
						cover := ui.Box(c.Key(id+":cover")).Width(cardW).Height(height(i)).Radius(11).Clip().Background(pal.well).Border(1, onOff(hover, pal.cardHoverBd, pal.cardBorder))
						cover.Children(func() {
							if p.img != nil && card.PosterURL != "" {
								var bmp *ui.Bitmap
								key := prefix + card.PosterURL
								visible := cover.InView()
								if !p.xhsNativeSocial() {
									visible = cover.InViewMargin(300)
								}
								if visible {
									bmp = p.img.getKeyed(key, card.PosterURL, edge)
									if bmp == nil && card.BackdropURL != "" && p.img.failedAt(key) {
										bmp = p.img.getKeyed(prefix+card.BackdropURL, card.BackdropURL, edge)
									}
								} else {
									// Back can render a frame before the viewport is known.
									if loaded := p.img.m[key]; loaded != nil && p.xhsDiscovery.open {
										bmp = loaded.bmp
									}
									if p.xhsNativeSocial() && cover.InViewMargin(240, 0, 480, 0) {
										lookahead = append(lookahead, card.PosterURL)
									}
								}
								if bmp != nil {
									img := ui.Image(c, bmp).Absolute().Top(0).Right(0).Bottom(0).Left(0).Fit(ui.Cover).PassThrough()
									if !p.xhsDiscovery.open {
										img.Transition(coverFade)
									}
								}
							}
							if card.ContentKind == "video" {
								ui.Box(c).Absolute().Top(8).Right(8).Size(24, 24).Radius(12).Center().Background(ui.RGBA(0, 0, 0, 0.5)).PassThrough().Children(func() {
									ui.Icon(c, iconPlay).Size(12, 12).TextColor(white).PassThrough()
								})
							}
						})
						rawText(c, card.Title).FontSize(14).FontWeight(600).TextColor(onOff(hover, pal.accent, pal.strong)).MaxLines(2)
						if author := pluginFirstNonEmpty(card.Remarks, strings.Join(card.Actors, "、")); author != "" {
							if likes := p.xhsDiscovery.likes[card.ID]; p.xhsDiscovery.open && likes != "" {
								ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
									rawText(c, author).Grow(1).MinWidth(0).FontSize(12).TextColor(pal.muted).SingleLine()
									ui.Icon(c, iconHeart).Size(12, 12).TextColor(pal.muted)
									rawText(c, likes).FontSize(11.5).TextColor(pal.muted).SingleLine()
								})
							} else {
								rawText(c, author).FontSize(12).TextColor(pal.muted).SingleLine()
							}
						}
					})
					if interactive && tile.Clicked() {
						if p.xhsNativeSocial() {
							pull := &p.xhsDiscovery.pull
							if pg := p.xhsLive.top(); pg != nil {
								pull = &pg.pull
							} else if p.xhsAccountFeed.open {
								pull = &p.xhsAccountFeed.pull
							}
							if pull.consumed {
								continue
							}
						}
						if coverOnly && !p.xhsWebEnabled() {
							p.push(&pluginPage{kind: pluginPageXHSCover, title: tl("封面预览"), note: card, photos: []string{card.PosterURL}})
						} else {
							a.xhsOpenGalleryCard(p, cards, i)
						}
					}
				}
			})
		}
	})
	// Issue visible requests first. Leave slots free for the next scroll frame.
	for _, url := range lookahead {
		key := prefix + url
		// Retain nearby covers even when new downloads are throttled. Otherwise
		// a full queue can evict and re-fetch the same images every frame.
		if p.img.m[key] != nil || len(p.img.slots) < cap(p.img.slots)/2 {
			p.img.picture(key, url, edge, false)
		}
	}
}
