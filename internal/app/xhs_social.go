package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type xhsMineState struct {
	imports bool
	linking bool
	draft   string
	box     ui.Handle
	err     string
	scroll  ui.ScrollState
}

type xhsProfileViewState struct {
	link      string
	associate bool
	data      plugin.BrowsePage
	loading   bool
	loaded    bool
	err       string
	gen       uint64
	cancel    context.CancelFunc
	scroll    ui.ScrollState
}

func (s *xhsProfileViewState) stop() {
	s.associate = false
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.gen++
		s.loading = false
	}
}

func (a *app) xhsNoteActions(c *ui.Context, p *pluginApp, card plugin.CatalogCard) {
	store := a.xhsPersonal(p)
	canFollow := xhsFollowID(card) != ""
	ui.Row(c.Key("xhs-note-actions")).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
		if canFollow {
			following := store.IsFollowing(card)
			if a.pluginPill(c, "xhs-follow", onOff(following, "已关注", "关注作者"), following) {
				if err := store.ToggleFollow(card); err != nil {
					a.toast = err.Error()
				}
			}
		}
		saved := store.IsSaved(card)
		if a.pluginPill(c, "xhs-save", onOff(saved, "已收藏", "收藏笔记"), saved) {
			if err := store.ToggleSaved(card); err != nil {
				a.toast = err.Error()
			}
		}
		if canFollow && a.pluginPill(c, "xhs-author", "查看作者", false) {
			a.xhsOpenProfile(p, card.AuthorURL, card.Remarks)
		}
	})
}

func (a *app) xhsOpenProfile(p *pluginApp, link, name string) *xhsProfileViewState {
	if strings.TrimSpace(link) == "" {
		return nil
	}
	if a.pluginPlayingFor(p) && p.player != nil {
		a.pluginCheckpointFor(p, true)
		p.player.resume = p.player.currentPos()
		p.player.releasePlayer()
		p.xhsStreams.clear()
	}
	pg := &pluginPage{kind: pluginPageXHSProfile, title: pluginFirstNonEmpty(name, tl("公开主页")), profile: &xhsProfileViewState{link: link}}
	p.push(pg)
	a.xhsStartProfile(p, pg)
	return pg.profile
}

func (a *app) xhsStartProfile(p *pluginApp, pg *pluginPage) {
	st := pg.profile
	if st == nil || st.loading {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
	st.gen++
	st.loading, st.err, st.cancel = true, "", cancel
	gen := st.gen
	go func() {
		defer cancel()
		page, err := a.xhsLoadProfile(ctx, p, st.link)
		a.post(func() {
			if !a.pluginAlive(p) || st.gen != gen {
				return
			}
			st.cancel, st.loading = nil, false
			if err != nil {
				st.err = err.Error()
				return
			}
			if st.associate {
				if p.top() != pg {
					st.associate = false
					return
				}
				if page.Profile == nil || xhsProfileID(page.Profile.URL) == "" {
					st.err = tl("未找到可关联的公开主页")
					return
				}
				if err := a.xhsPersonal(p).SetProfileURL(page.Profile.URL); err != nil {
					st.err = err.Error()
					return
				}
				p.xhsMine.linking, p.xhsMine.draft, p.xhsMine.err = false, "", ""
				st.associate = false
			}
			st.data, st.loaded = a.xhsMatchPublicCovers(p, page), true
			if page.Profile != nil && page.Profile.Name != "" {
				pg.title = page.Profile.Name
			}
		})
	}()
}

func (a *app) xhsProfileView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	st := pg.profile
	if st == nil {
		return
	}
	if !st.loading && !st.loaded && st.err == "" {
		a.xhsStartProfile(p, pg)
	}
	w, _ := a.roomSize(c)
	inset := pluginPageInset(w)
	ui.Scroll(c.Key("xhs-profile")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(16).TrackScroll(&st.scroll).Children(func() {
		if profile := st.data.Profile; profile != nil {
			ui.Row(c.Key("xhs-profile-head")).AlignItems(ui.Center).Gap(12).Children(func() {
				if profile.AvatarURL != "" && p.img != nil {
					if bmp := p.img.getSized(profile.AvatarURL, 128); bmp != nil {
						ui.Box(c).Size(52, 52).Radius(26).Clip().Children(func() { ui.Image(c, bmp).Fill().Fit(ui.Cover) })
					}
				}
				rawText(c, profile.Name).FontSize(20).FontWeight(700).TextColor(pal.strong).Grow(1)
				// Keep a real post as the preview for this author when one is available.
				card := plugin.CatalogCard{}
				for _, candidate := range st.data.Cards {
					if candidate.ContentKind != "preview" && xhsSavedID(candidate) != "" {
						card = candidate
						break
					}
				}
				card.Remarks, card.AuthorURL = profile.Name, profile.URL
				if xhsFollowID(card) != "" {
					saved := a.xhsPersonal(p).IsFollowing(card)
					if a.pluginPill(c, "xhs-profile-follow", onOff(saved, "已关注", "关注作者"), saved) {
						if err := a.xhsPersonal(p).ToggleFollow(card); err != nil {
							a.toast = err.Error()
						}
					}
				}
			})
			var counts []string
			for _, v := range []struct{ value, label string }{{profile.Following, "关注"}, {profile.Followers, "粉丝"}, {profile.Likes, "获赞与收藏"}} {
				if v.value != "" {
					counts = append(counts, v.value+" "+tl(v.label))
				}
			}
			if len(counts) > 0 {
				rawText(c, strings.Join(counts, "  ·  ")).FontSize(12.5).TextColor(pal.muted)
			}
			if bio := strings.TrimSpace(profile.Bio); bio != "" && !strings.EqualFold(bio, "No bio yet") {
				rawText(c, bio).FontSize(13.5).LineHeight(1.5).TextColor(pal.text)
			}
		}
		a.pluginErrorBanner(c, "xhs-profile", st.err, func() { a.xhsStartProfile(p, pg) })
		if st.loading && !st.loaded {
			ui.Text(c, tl("正在加载公开主页…")).FontSize(13).TextColor(pal.muted)
		}
		if st.loaded && len(st.data.Cards) == 0 {
			ui.Text(c, tl("这个主页暂时没有公开笔记")).FontSize(13).TextColor(pal.muted)
		}
		a.xhsGallery(c, p, "xhs-author-posts", st.data.Cards)
	})
}

func (a *app) xhsVideosView(c *ui.Context, p *pluginApp) {
	w, _ := a.roomSize(c)
	inset := pluginPageInset(w)
	ui.Scroll(c.Key("xhs-videos")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(16).TrackScroll(&p.xhsVideoScroll).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("视频")).FontSize(20).FontWeight(700).TextColor(pal.strong).Grow(1)
			a.pluginRefreshBtn(c, "xhs-videos-refresh", p.homeLoading, func() { a.pluginLoadHomeFor(p, false) })
		})
		var videos []plugin.CatalogCard
		for _, section := range p.homeSections {
			for _, card := range section.Cards {
				if card.ContentKind == "video" {
					videos = append(videos, card)
				}
			}
		}
		a.pluginErrorBanner(c, "xhs-videos", p.homeErr, func() { a.pluginLoadHomeFor(p, false) })
		if len(videos) == 0 && p.homeErr == "" {
			msg := onOff(p.homeLoading, "正在加载视频…", "暂时没有公开视频")
			ui.Text(c, tl(msg)).FontSize(13).TextColor(pal.muted)
		}
		a.xhsGallery(c, p, "xhs-video-posts", videos)
	})
}

func (a *app) xhsMineView(c *ui.Context, p *pluginApp) {
	w, _ := a.roomSize(c)
	inset := pluginPageInset(w)
	m, store := &p.xhsMine, a.xhsPersonal(p)
	ui.Scroll(c.Key("xhs-mine")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(16).TrackScroll(&m.scroll).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("我的")).FontSize(20).FontWeight(700).TextColor(pal.strong).Grow(1)
			if u := store.ProfileURL(); u != "" {
				if a.pluginPill(c, "xhs-my-profile", "查看关联主页", false) {
					a.xhsOpenProfile(p, u, "")
				}
				if a.pluginPill(c, "xhs-unlink", "解除关联", false) {
					if err := store.SetProfileURL(""); err != nil {
						m.err = err.Error()
					} else {
						m.err = ""
					}
				}
			} else if a.pluginPill(c, "xhs-bind", "关联公开主页", m.linking) {
				m.linking = !m.linking
				m.err = ""
			}
		})
		if m.linking {
			ui.Row(c.Key("xhs-associate-profile")).Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("xhs-profile-link"), &m.draft).Bind(&m.box).Grow(1).MinWidth(0).Placeholder(tl("粘贴小红书公开主页链接")).Label(tl("公开主页链接"))
				if ui.Button(c.Key("xhs-bind-submit"), tl("确认关联")).Clicked() || in.Submitted() {
					link := xhsProfileLinkFromText(m.draft)
					if link == "" {
						m.err = tl("请粘贴公开主页链接")
						return
					}
					m.err = ""
					if profile := a.xhsOpenProfile(p, link, ""); profile != nil {
						profile.associate = true
					}
				}
			})
		}
		if m.err != "" {
			rawText(c, m.err).FontSize(13).TextColor(pal.accent)
		}
		ui.Row(c.Key("xhs-mine-tabs")).AlignItems(ui.Center).Gap(8).Children(func() {
			if a.pluginPill(c, "xhs-saved-tab", "本机收藏", !m.imports) && m.imports {
				m.imports = false
				m.scroll = ui.ScrollState{}
			}
			if a.pluginPill(c, "xhs-imported-tab", "已导入", m.imports) && !m.imports {
				m.imports = true
				m.scroll = ui.ScrollState{}
				a.pluginEnsureLoadedFor(p)
			}
			if m.imports {
				ui.Box(c).Grow(1)
				a.xhsPasteButton(c, p)
			}
		})
		if m.imports {
			a.pluginErrorBanner(c, "xhs-imports", p.catalog.err, func() { a.pluginLoadCatalogFor(p, false) })
			if p.catalog.loading && len(p.catalog.items) == 0 {
				ui.Text(c, tl("正在加载笔记…")).FontSize(13).TextColor(pal.muted)
			}
			if p.catalog.loaded && len(p.catalog.items) == 0 {
				ui.Text(c, tl("粘贴小红书分享链接，添加第一篇笔记。")).FontSize(13).TextColor(pal.muted)
			}
			a.xhsGallery(c, p, "xhs-imports", p.catalog.items)
			a.pluginLoadMoreBtn(c, "xhs-imports", p.catalog.loading, p.catalog.hasMore, func() { a.pluginLoadCatalogFor(p, true) })
		} else {
			saved := store.Saved()
			if len(saved) == 0 {
				ui.Text(c, tl("在笔记中点“收藏笔记”，即可保存在这里。")).FontSize(13).TextColor(pal.muted)
			}
			a.xhsGallery(c, p, "xhs-saved", saved)
		}
	})
}
