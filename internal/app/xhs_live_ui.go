package app

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"strings"
)

func xhsSourceViewport(c *ui.Context, key string, view *mygo.WebView) {
	if view == nil {
		return
	}
	ui.Box(c.Key(key)).Absolute().Top(0).Left(0).Size(2, 2).ZIndex(-3).Clip().IgnoreInput(true).AccessHidden(true).Children(func() {
		ui.WebView(c.Key(key+"-document"), view).Absolute().Top(0).Left(0).Size(1024, 768).Opacity(0).IgnoreInput(true).PassThrough().AccessHidden(true)
	})
}
func (a *app) xhsLiveContent(c *ui.Context, p *pluginApp) {
	if a.settingsOpen || a.brandMenuOpen || a.upd.dialogOpen || a.hubUI.open || a.dl.open || a.picViewer.open {
		return
	}
	l := &p.xhsLive
	if pg := l.warmVideos; pg != nil {
		xhsSourceViewport(c, "xhs-preload-videos", pg.view)
	}
	xhsSourceViewport(c, "xhs-identity", l.identity)
	for i, v := range p.xhsAccountFeed.sources {
		xhsSourceViewport(c, fmt.Sprintf("xhs-follow-source-%d", i), v)
	}
	if l.auth {
		a.xhsWebContent(c, p)
		return
	}
	if pg := l.top(); pg != nil {
		if f := pg.feed; f != nil && f.waiting {
			if f.source != nil {
				xhsSourceViewport(c, "xhs-source-more", f.source.view)
			} else if f.fromDiscovery {
				a.xhsDiscoveryViewport(c, p)
			}
		}
		xhsSourceViewport(c, "xhs-live-source", pg.view)
		if pg.kind == "note" {
			a.xhsLiveNote(c, p, pg)
		} else {
			a.xhsLiveCollection(c, p, pg)
		}
		return
	}
	if p.xhsAccountFeed.open {
		a.xhsAccountFeedView(c, p)
		return
	}
	if p.root == pluginRootXHSVideos {
		a.xhsLiveNavigate(p, "video")
		return
	}
	a.xhsDiscoveryView(c, p)
}
func (a *app) xhsLiveStatus(c *ui.Context, p *pluginApp, pg *xhsLivePage) {
	var msg string
	switch pg.status {
	case "signin":
		msg = tl("请登录小红书")
	case "blocked":
		msg = tl("请在网页版完成小红书验证")
	case "changed":
		msg = tl("账号已切换，请刷新关注动态")
	case "unavailable":
		msg = tl("暂时无法加载")
	case "loading":
		if pg.doc.Description != "" {
			return
		}
		msg = tl("正在加载笔记…")
	default:
		return
	}
	rawText(c, msg).FontSize(13).TextColor(pal.muted)
	if pg.status == "signin" || pg.status == "blocked" {
		if ui.Button(c.Key("xhs-auth-open"), tl("登录小红书")).Clicked() {
			a.xhsLiveNavigate(p, "login")
		}
	} else if pg.status != "loading" && ui.Button(c.Key("xhs-live-retry"), tl("重试")).Clicked() {
		a.xhsLiveLoad(p, pg)
	}
}
func (a *app) xhsLiveCollection(c *ui.Context, p *pluginApp, pg *xhsLivePage) {
	w, h := a.roomSize(c)
	inset := pluginPageInset(w)
	pane := ui.Scroll(c.Key("xhs-collection-"+pg.kind)).Grow(1).Padding(8, inset+barGutter, 24, inset).Gap(12).TrackScroll(&pg.scroll)
	pg.pull.bind(pane, &pg.scroll, func() {
		if pg.status != "loading" {
			a.xhsLiveLoad(p, pg)
		}
	})
	pane.Children(func() {
		pg.pull.feedback(c, pane, pg.status == "loading" && len(pg.doc.Cards) > 0)
		title := pg.doc.Name
		switch pg.kind {
		case "videos":
			title = tl("视频")
		case "following":
			title = tl("关注动态")
		case "search":
			title = pg.query
		case "mine":
			title = pluginFirstNonEmpty(title, tl("我的"))
		case "profile":
			title = pluginFirstNonEmpty(title, pg.card.Remarks, tl("作者主页"))
		}
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			if iconButton(c.Key("xhs-collection-back"), iconBack, 17, pal.muted, "返回").Clicked() {
				a.xhsLiveBack(p)
			}
			if url := xhsPublicImageURL(pg.doc.Avatar); url != "" && a.img != nil {
				a.avatar(c, pal, url, title, 36)
			}
			rawText(c, title).Grow(1).FontSize(20).FontWeight(700).TextColor(pal.strong)
			if pg.kind == "profile" && pg.doc.CanFollow {
				a.xhsLiveButton(c, p, pg, "follow", tl(onOff(pg.doc.Followed, "已关注", "关注")))
			}
		})
		if pg.doc.Description != "" {
			rawText(c, pg.doc.Description).FontSize(14).TextColor(pal.text)
		}
		if len(pg.doc.Tabs) > 0 {
			ui.Row(c).Gap(6).Children(func() {
				for _, t := range pg.doc.Tabs {
					if a.pluginPill(c, "xhs-tab:"+t.Label, xhsTabCaption(t.Label), t.Selected) && !t.Selected {
						pg.doc.Cards = nil
						a.xhsLiveRead(p, pg, "tab", t.Label)
					}
				}
			})
		}
		if pg.kind != "videos" || len(pg.doc.Cards) == 0 {
			a.xhsLiveStatus(c, p, pg)
		}
		for _, u := range pg.doc.Users {
			if !xhsFollowOrigin(u.URL) || xhsProfileID(u.URL) == "" {
				continue
			}
			if ui.ButtonBase(c.Key("xhs-search-user-" + u.URL)).Row().Gap(8).AlignItems(ui.Center).Label(rawStr(u.Name)).Children(func() {
				if img := xhsPublicImageURL(u.Avatar); img != "" && a.img != nil {
					a.avatar(c, pal, img, u.Name, 32)
				}
				rawText(c, u.Name).FontSize(14).TextColor(pal.text)
			}).Clicked() {
				a.xhsLiveSearch(p, u.URL)
			}
		}
		if len(pg.doc.Cards) > 0 {
			a.xhsGallery(c, p, "xhs-live-grid", pg.doc.Cards)
			if pg.pageRetry {
				ui.Text(c, tl("暂未收到新笔记")).FontSize(12).TextColor(pal.muted)
			}
			a.pluginLoadMoreBtn(c, "xhs-live-more", pg.paging || pg.queuedMore, !pg.ended, func() { a.xhsLiveRead(p, pg, "more", "") })
		} else if pg.status == "ready" && len(pg.doc.Users) == 0 {
			ui.Text(c, tl("暂无笔记")).TextColor(pal.muted)
		}
	})
	if !pg.pageRetry && !pg.paging && !pg.ended && pg.cancel == nil && pg.status == "ready" && (pg.scroll.Y > 0 && pg.scroll.MaxY-pg.scroll.Y < h*1.35 || pg.kind == "videos" && len(pg.doc.Cards) > 0 && len(pg.doc.Cards) < 12) {
		a.xhsLiveRead(p, pg, "more", "")
	}
}
func (a *app) xhsLiveButton(c *ui.Context, p *pluginApp, pg *xhsLivePage, op, label string) {
	if ui.Button(c.Key("xhs-action-"+op), rawStr(label)).Disabled(pg.busy).Clicked() {
		a.xhsLiveRead(p, pg, op, "")
	}
}
func (a *app) xhsLiveNote(c *ui.Context, p *pluginApp, pg *xhsLivePage) {
	w, h := a.roomSize(c)
	pane := w - a.pageLeft()
	wide := pane >= 680
	gutter := float32(8)
	if wide {
		gutter = max(16, (pane-1160)/2)
	}
	ui.Row(c.Key("xhs-native-note")).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		blank := func(key string) {
			if ui.ButtonBase(c.Key(key)).Width(gutter).AlignSelf(ui.Stretch).FocusRing(false).Label(tl("关闭笔记")).Clicked() {
				a.xhsLiveBack(p)
			}
		}
		blank("xhs-note-left")
		body := ui.Column(c.Key("xhs-native-note-content")).Grow(1).MinWidth(0).MinHeight(0).Gap(10)
		if wide {
			body.Row().AlignItems(ui.Stretch)
		}
		body.Children(func() {
			media := ui.Column(c.Key("xhs-native-media")).MinWidth(0).MinHeight(0)
			if wide {
				media.Grow(1)
			} else {
				media.Height(max(140, min((h-85)*.52, 480)))
			}
			media.Children(func() {
				if p.player != nil {
					a.pluginStage(c, p, p.player, false)
					return
				}
				pictures := pg.doc.Photos
				pg.photo = max(0, min(pg.photo, len(pictures)-1))
				src := pg.card.PosterURL
				if len(pictures) > 0 {
					src = pictures[pg.photo]
				}
				ui.Box(c.Key("xhs-live-picture")).Label(tl("笔记封面")).Grow(1).FillWidth().Radius(10).Clip().Center().Background(pal.well).Children(func() {
					if p.img != nil && src != "" {
						var bmp *ui.Bitmap
						if len(pictures) > 0 {
							bmp = p.img.getKeyed("xhs-photo:"+src, src, 2560)
						}
						preview := bmp == nil
						if bmp == nil && pg.photo == 0 {
							if cached := p.img.m["xhs-cover:"+pg.card.PosterURL]; cached != nil {
								bmp = cached.bmp
							}
						}
						if bmp != nil {
							if preview {
								bw, bh := bmp.Size()
								vw, vh := xhsNoteCoverSize(bw, bh, pg.displayScale, pane-2*gutter, h)
								ui.Image(c, bmp).Size(vw, vh).Fit(ui.Contain).PassThrough()
							} else {
								ui.Image(c, bmp).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Contain).PassThrough()
							}
						}
					}
					if len(pictures) > 1 {
						arrow := func(key, label string, glyph *ui.SVG, delta int) {
							dest := pg.photo + delta
							if dest < 0 || dest >= len(pictures) {
								return
							}
							edge := ui.Column(c.Key(key + "-edge")).Absolute().Top(0).Bottom(0).Width(48).Justify(ui.Center)
							if delta < 0 {
								edge.Left(8)
							} else {
								edge.Right(8)
							}
							edge.Children(func() {
								b := ui.ButtonBase(c.Key(key)).Size(48, 48).Radius(24).Center().Cursor(ui.CursorPointer).Label(tl(label))
								b.Background(ui.RGBA(0, 0, 0, onOff(b.Hovered(), float32(.76), float32(.51)))).Children(func() { ui.Icon(c, glyph).Size(24, 24).TextColor(white).PassThrough() })
								if b.Clicked() {
									pg.photo = dest
								}
							})
						}
						arrow("xhs-prev-photo", "上一张", iconBack, -1)
						arrow("xhs-next-photo", "下一张", iconNext, 1)
						rawText(c, fmt.Sprintf("%d / %d", pg.photo+1, len(pictures))).Absolute().Bottom(12).Radius(12).Padding(3, 9).FontSize(12).TextColor(white).Background(ui.RGBA(0, 0, 0, .58)).PassThrough()
						if p.img != nil && pg.photo+1 < len(pictures) {
							next := pictures[pg.photo+1]
							p.img.getKeyed("xhs-photo:"+next, next, 2560)
						}
					}
				})
			})
			detail := ui.Scroll(c.Key("xhs-live-text")).Grow(1).MinWidth(0).MinHeight(0).Padding(8, 10, 20, 8).Gap(12).TrackScroll(&pg.scroll)
			if wide {
				detail.MaxWidth(min(395, pane*.40))
			}
			detail.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if iconButton(c.Key("xhs-note-back"), iconBack, 17, pal.muted, "返回").Clicked() {
						a.xhsLiveBack(p)
					}
					if pg.card.Remarks != "" {
						a.xhsActorAvatar(c, p, "xhs-post-avatar", pg.card.Remarks, pg.doc.AuthorAvatar, pg.card.AuthorURL, cmAvatar)
					}
					if pg.card.AuthorURL != "" {
						if ui.ButtonBase(c.Key("xhs-author")).Grow(1).Label(rawStr(pg.card.Remarks)).Children(func() { rawText(c, pg.card.Remarks).FontWeight(600).TextColor(pal.text) }).Clicked() {
							a.xhsLiveSearch(p, pg.card.AuthorURL)
						}
					} else {
						rawText(c, pg.card.Remarks).Grow(1).TextColor(pal.text)
					}
					if pg.doc.CanFollow {
						a.xhsLiveButton(c, p, pg, "follow", tl(onOff(pg.doc.Followed, "已关注", "关注")))
					}
				})
				if pg.card.Title != "" {
					rawText(c, pg.card.Title).FontSize(19).FontWeight(700).TextColor(pal.strong)
				}
				if desc := strings.TrimSpace(pg.doc.Description); desc != "" && desc != pg.card.Title {
					rawText(c, desc).FontSize(15).TextColor(pal.text)
				}
				a.xhsLiveStatus(c, p, pg)
				if pg.card.ContentKind == "video" && pg.status == "ready" && p.player == nil && pg.cancel == nil {
					ui.Text(c, tl("这篇笔记未公开可播放的视频")).FontSize(13).TextColor(pal.muted)
					if ui.Button(c.Key("xhs-video-retry"), tl("重试")).Clicked() {
						a.xhsLiveLoad(p, pg)
					}
				}
				if f := pg.feed; f != nil && len(f.cards) > 1 {
					ui.Row(c).Gap(8).Children(func() {
						if iconButton(c.Key("xhs-prev-video"), iconChevronUp, 18, pal.muted, "上一篇笔记").Disabled(f.index == 0).Clicked() {
							a.xhsLiveStep(p, -1)
						}
						if iconButton(c.Key("xhs-next-video"), iconChevronDown, 18, pal.muted, "下一篇笔记").Disabled(f.waiting || (f.index+1 == len(f.cards) && (f.source == nil || f.source.ended) && !(f.fromDiscovery && p.xhsDiscovery.hasMore))).Clicked() {
							a.xhsLiveStep(p, 1)
						}
					})
				}
				ui.Row(c).Gap(8).Children(func() {
					if pg.doc.CanLike {
						a.xhsLiveButton(c, p, pg, "like", strings.TrimSpace(tl(onOff(pg.doc.Liked, "已赞", "赞"))+" "+pg.doc.LikeCount))
					}
					if pg.doc.CanSave {
						a.xhsLiveButton(c, p, pg, "save", strings.TrimSpace(tl(onOff(pg.doc.Saved, "已收藏", "收藏"))+" "+pg.doc.SaveCount))
					}
				})
				if len(pg.doc.Comments) > 0 {
					ui.Text(c, tl("评论")).FontSize(15).FontWeight(600).TextColor(pal.strong)
				}
				for i, comment := range pg.doc.Comments {
					key := fmt.Sprintf("xhs-comment-%d-%s", i, comment.ID)
					size, font, indent := float32(cmAvatar), float32(cmText), float32(0)
					if comment.Reply {
						size, font, indent = cmReplyAvatar, cmReplyText, cmAvatar+cmGap
					}
					ui.Row(c.Key(key)).Gap(cmGap).Padding(3, 0, 3, indent).AlignItems(ui.Start).Children(func() {
						a.xhsActorAvatar(c, p, key+"-avatar", comment.Name, comment.Avatar, comment.URL, size)
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							if xhsFollowOrigin(comment.URL) && xhsProfileID(comment.URL) != "" {
								b := ui.ButtonBase(c.Key(key + "-name")).AlignSelf(ui.Start).Label(rawStr(comment.Name)).Cursor(ui.CursorPointer)
								b.Children(func() {
									rawText(c, comment.Name).FontSize(font - 2).FontWeight(600).TextColor(onOff(b.Hovered(), pal.strong, pal.muted))
								})
								if b.Clicked() {
									a.xhsLiveSearch(p, comment.URL)
								}
							} else {
								rawText(c, comment.Name).FontSize(font - 2).TextColor(pal.muted)
							}
							rawText(c, comment.Body).FontSize(font).LineHeight(cmLineHeight).TextColor(pal.text)
							if comment.Stamp != "" {
								rawText(c, comment.Stamp).FontSize(cmSmall).TextColor(pal.faint)
							}
						})
					})
				}
				if pg.doc.CanMoreComments {
					a.xhsLiveButton(c, p, pg, "moreComments", tl("加载更多评论"))
				}
				if pg.doc.CanComment {
					ui.Row(c).Gap(6).Children(func() {
						in := ui.TextInputBase(c.Key("xhs-comment-entry"), &pg.draft).Grow(1).Placeholder(tl("写评论"))
						send := ui.Button(c.Key("xhs-comment-send"), tl("发送")).Disabled(pg.busy).Clicked()
						if (send || in.Submitted()) && strings.TrimSpace(pg.draft) != "" {
							a.xhsLiveRead(p, pg, "comment", pg.draft)
						}
					})
				}
			})
		})
		blank("xhs-note-right")
	})
}

func (a *app) xhsActorAvatar(c *ui.Context, p *pluginApp, key, name, img, link string, size float32) {
	img = xhsPublicImageURL(img)
	if !xhsFollowOrigin(link) || xhsProfileID(link) == "" {
		a.avatar(c, pal, img, name, size)
		return
	}
	b := ui.ButtonBase(c.Key(key)).Size(size, size).Radius(size / 2).Clip().Cursor(ui.CursorPointer).Label(rawStr(fmt.Sprintf(tl("查看%s的主页"), name)))
	b.Children(func() { a.avatar(c, pal, img, name, size) })
	if b.Clicked() {
		a.xhsLiveSearch(p, link)
	}
}
