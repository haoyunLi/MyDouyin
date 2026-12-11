package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestXiaohongshuPublicNotes(t *testing.T) {
	const path = "/zh/discovery/item/abc123abc123abc123abc123"
	const note = "https://www.rednote.com" + path + "?xsec_token=a%2Bb&xsec_source=pc_feed"
	const schemaPath = "/zh/discovery/item/111123abc123abc123abc123"
	const ownerID = "5b02413711be102a41b38121"
	const ownerPath = "/user/profile/" + ownerID
	const profile = "https://www.rednote.com" + ownerPath + "?xsec_token=author%2Bkey&xsec_source=pc_feed"
	const authorHTML = `<head><meta property="og:type" content="profile"><meta property="og:title" content="作者甲 - rednote"><meta property="og:url" content="https://www.rednote.com/user/profile/5b02413711be102a41b38121"><meta property="og:description" content="影像日记"><meta property="og:image:secure_url" content="https://sns-avatar-qc.rednotecdn.com/avatar/pic.jpg"></head>
<div class="user-interactions"><span class="count">3</span><span>关注</span><span class="count">1万+</span><span>粉丝</span><span class="count">10K+</span><span>Likes and saves</span></div>
<section class="note-item"><a class="cover mask" href="/user/profile/5b02413711be102a41b38121/abc123abc123abc123abc123?xsec_token=n%2B1&amp;xsec_source=pc_user"><span class="play-icon"></span></a><a class="title">First post</a></section>
<section class="note-item"><a class="cover mask" href="/user/profile/5b02413711be102a41b38121/?xsec_token=nested"><img src="https://sns-web-i10.rednotecdn.com/cover.jpg"><span class="play-icon"></span></a><a class="title">Preview only</a></section>`
	const stream = "https://sns-video-qc.xhscdn.com/public/clip.mp4"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/zh":
			fmt.Fprint(w, "<section class='note-item'><a class='cover' href='/zh/discovery/item/222123abc123abc123abc123'></a><span class='title'>山景</span></section>")
			fmt.Fprint(w, "<section class='note-item' data-width='1080' data-height='1440'><a class='cover mask' href='"+path+"?xsec_token=a%2Bb&amp;xsec_source=pc_feed'><img src='https://sns-img-qc.xhscdn.com/a.jpg'><span class='play-icon'></span></a><a class='title'><span>日记 &amp; 海</span></a><a class='author' href='"+ownerPath+"?xsec_token=author%2Bkey&amp;xsec_source=pc_feed'><span class='name'>用户</span></a></section>")
		case path:
			if r.URL.Query().Get("xsec_token") != "a+b" {
				t.Error("share query did not reach the note")
			}
			fmt.Fprint(w, "<html><head><meta content='日记 &amp; 海 - rednote' property='og:title'><meta name='author' content='用户'><meta name='og:video' content='"+stream+"'><meta property='og:description' content='视频笔记'></head></html>")
		case ownerPath:
			fmt.Fprint(w, authorHTML)
		case "/m/author":
			http.Redirect(w, r, ownerPath, http.StatusFound)
		case schemaPath:
			fmt.Fprint(w, "<script type='application/ld+json'>{\"@graph\":[{\"@type\":\"VideoObject\",\"name\":\"短片\",\"contentUrl\":\""+stream+"\"}]}</script>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	reg, err := NewRegistry(RegistryOptions{PluginsDir: filepath.Join(t.TempDir(), "plugins"), ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	bundle, _ := BuiltinBundle("xiaohongshu")
	if _, err := reg.Install(bundle); err != nil {
		t.Fatal(err)
	}
	cfg := RuntimeConfig{BaseURL: server.URL, Direct: true, ProfileDir: t.TempDir()}
	inst, err := reg.NewInstance("xiaohongshu", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	home, err := inst.HomeFeed(ctx, "")
	if err != nil || len(home.Sections) != 1 || len(home.Sections[0].Cards) != 2 {
		t.Fatalf("home: %+v, %v", home, err)
	}
	if first := home.Sections[0].Cards[0]; first.Title != "山景" || first.Playable || first.AuthorURL != "" {
		t.Fatal("lost mixed index order", first)
	}
	card := home.Sections[0].Cards[1]
	if card.PosterAspectRatio != 0.75 || card.ID != note || card.Title != "日记 & 海" || !card.Playable || card.Remarks != "用户" || card.AuthorURL != profile {
		t.Fatalf("discovery card: %+v", card)
	}
	imported, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "收藏 " + note + " 复制本条信息"})
	if err != nil || len(imported.Cards) != 1 || imported.Cards[0].Title != card.Title || imported.Cards[0].ContentKind != "video" || imported.Cards[0].AuthorURL != profile {
		t.Fatalf("import: %+v, %v", imported, err)
	}
	for _, q := range []BrowseQuery{
		{Kind: "author", Query: profile}, {Query: "小红书主页 " + profile + " 复制分享"},
		{Query: "https://xhslink.cn/m/author"}, {Kind: "author-page", Query: profile, Filters: map[string]string{"html": authorHTML}},
	} {
		result, err := inst.BrowseCatalog(ctx, q)
		if err != nil || result.Profile == nil {
			t.Fatalf("profile (%s): %v", q.Kind, err)
		}
		pr := result.Profile
		if pr.ID != ownerID || pr.Name != "作者甲" || pr.Bio != "影像日记" || pr.AvatarURL == "" || pr.Following != "3" || pr.Followers != "1万+" || pr.Likes != "10K+" {
			t.Fatalf("profile fields: %+v", pr)
		}
		if q.Kind == "author" && pr.URL != profile {
			t.Fatal("dropped original profile share query")
		}
		if len(result.Cards) != 2 || !result.Cards[0].Playable || result.Cards[0].AuthorURL != pr.URL || result.Cards[1].ContentKind != "preview" || result.Cards[1].ID != "" || result.Cards[1].Playable {
			t.Fatalf("public posts: %+v", result.Cards)
		}
	}
	for _, q := range []BrowseQuery{
		{Kind: "author", Query: "https://www.rednote.com.evil.test" + ownerPath},
		{Kind: "author-page", Query: "https://xhslink.com/m/unresolved", Filters: map[string]string{"html": authorHTML}},
		{Kind: "author-page", Query: "https://www.rednote.com/user/profile/ffffffffffffffffffffffff", Filters: map[string]string{"html": authorHTML}},
		{Kind: "author-page", Query: profile, Filters: map[string]string{"html": "<title>Log in</title>"}},
		{Kind: "author-page", Query: profile, Filters: map[string]string{"html": strings.Repeat("汉", 1<<20) + authorHTML}},
	} {
		if _, err := inst.BrowseCatalog(ctx, q); err == nil {
			t.Fatalf("accepted invalid profile input %q", q.Query)
		}
	}
	results, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "日记"})
	if err != nil || len(results.Cards) != 1 {
		t.Fatalf("library search: %+v, %v", results, err)
	}
	play, err := inst.ResolvePlayable(ctx, note, "")
	if err != nil || play.StreamURL != stream {
		t.Fatalf("resolution: %+v, %v", play, err)
	}
	for _, query := range []string{"https://www.rednote.com.evil.test" + path, "https://www.rednote.com:4815" + path, "https://invalid@www.rednote.com" + path, "https://www.rednote.com/zh", "javascript:confirm(1)"} {
		if _, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: query}); err == nil {
			t.Errorf("accepted non-note: %s", query)
		}
	}
	blocked, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "我的游记 https://xhslink.cn/o/NoPreview"})
	if err != nil || len(blocked.Cards) != 1 || blocked.Cards[0].Title != "我的游记" || blocked.Cards[0].Playable || blocked.Cards[0].ContentKind != "share" {
		t.Fatalf("original-only link: %+v, %v", blocked, err)
	}
	play, err = inst.ResolvePlayable(ctx, "https://www.rednote.com"+schemaPath, "")
	if err != nil || play.StreamURL != stream {
		t.Fatalf("JSON-LD: %+v, %v", play, err)
	}
	// Independent runtime workers import concurrently and a fresh instance reads all the notes.
	const workers = 4
	errs := make(chan error, workers)
	for i := range workers {
		go func() {
			_, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: fmt.Sprintf("最近测试 https://xhslink.com/o/parallel%d", i)})
			errs <- err
		}()
	}
	for range workers {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := reg.NewInstance("xiaohongshu", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	page, err := reopened.BrowseCatalog(ctx, BrowseQuery{Query: "最近测试"})
	if err != nil || len(page.Cards) != workers {
		t.Fatalf("persisted imports: %+v, %v", page, err)
	}

}
