package plugin

import (
	"fmt"
	"net/http"
	"testing"
	"testing/fstest"
)

func TestXiaohongshuFeedAfterAuthCheck(t *testing.T) {
	const guest = `{"loggedIn":false}`
	const member = `{"loggedIn":true,"userInfo":{"userId":"reader"}}`
	const other = `{"loggedIn":true,"userInfo":{"userId":"other"}}`
	const a = "111111111111111111111111"
	const b = "222222222222222222222222"
	page := func(user string, extra bool) *fstest.MapFile {
		rows := `{"id":"` + a + `","noteCard":{"type":"normal"}}`
		if extra {
			rows += `,{"id":"` + b + `","noteCard":{"type":"video"}}`
		}
		html := `<a href="/explore/` + a + `"></a><a href="/explore/` + b + `"></a>` +
			`<script>window.__INITIAL_STATE__={"user":` + user + `,"feed":{"feeds":[` + rows + `]}}</script>`
		return &fstest.MapFile{Data: []byte(html)}
	}
	for _, tc := range []struct {
		name, before, after string
		keep                bool
	}{
		{"guest", guest, guest, true},
		{"member", member, member, true},
		{"signed in", guest, member, false},
		{"switched", member, other, false},
		{"unknown", member, "{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst, err := LoadDir("builtin/xiaohongshu", RuntimeConfig{})
			if err != nil {
				t.Fatal(err)
			}
			defer inst.Close()
			pages := fstest.MapFS{"zh": page(tc.before, false)}
			inst.(*scriptInstance).net.tr.RegisterProtocol("https", http.NewFileTransportFS(pages))
			if _, err := inst.AuthStatus(t.Context()); err != nil {
				t.Fatal(err)
			}
			first, err := inst.HomeFeed(t.Context(), "")
			if err != nil || first.NextCursor != a {
				t.Fatalf("first: %+v, %v", first, err)
			}
			pages["zh"] = page(tc.after, false)
			if _, err := inst.AuthStatus(t.Context()); (err != nil) != (tc.after == "{}") {
				t.Fatalf("auth check: %v", err)
			}
			pages["zh"] = page(tc.after, true)
			next, err := inst.HomeFeed(t.Context(), first.NextCursor)
			if err != nil || len(next.Sections) != 1 || next.NextCursor != b {
				t.Fatalf("next: %+v, %v", next, err)
			}
			cards := next.Sections[0].Cards
			if tc.keep {
				if len(cards) != 1 || cards[0].WorkID != b || next.Sections[0].ID == first.Sections[0].ID {
					t.Fatalf("repeated visible section: %+v", next)
				}
				pages["zh"] = page(tc.after, false)
				if _, err := inst.AuthStatus(t.Context()); err != nil {
					t.Fatal(err)
				}
				pages["zh"] = page(tc.after, true)
				refreshed, err := inst.HomeFeed(t.Context(), "")
				if err != nil || refreshed.NextCursor != b {
					t.Fatalf("refresh reused the login page: %+v, %v", refreshed, err)
				}
			} else if len(cards) != 2 || cards[0].WorkID != a {
				t.Fatalf("reused another account's feed: %+v", next)
			}
		})
	}
}

func TestXiaohongshuOpenGraphStreams(t *testing.T) {
	inst, err := LoadDir("builtin/xiaohongshu", RuntimeConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	pages := fstest.MapFS{}
	inst.(*scriptInstance).net.tr.RegisterProtocol("https", http.NewFileTransportFS(pages))
	for i, tc := range []struct{ path, kind string }{
		{"playlist.M3U8?x=1", "m3u8"}, {"clip.mp4?preview=seg.m4s", "mp4"}, {"clip.mp4?src=live.m3u8", "mp4"},
		{"chunk.m4s", ""}, {"chunk.M4S?x=1", ""},
	} {
		id := fmt.Sprintf("%024x", i)
		raw := "https://video.xhscdn.com/" + tc.path
		html := `<meta property="og:video" content="` + raw + `"><meta property="og:video:type" content="video/mp4">` +
			`<script>window.__INITIAL_STATE__={"noteDetailMap":{"` + id + `":{"note":{"type":"video"}}}}</script>`
		pages["explore/"+id] = &fstest.MapFile{Data: []byte(html)}
		stream, err := inst.ResolvePlayable(t.Context(), "https://www.rednote.com/explore/"+id, "")
		if (err != nil) != (tc.kind == "") || stream.URLKind != tc.kind || tc.kind != "" && stream.StreamURL != raw {
			t.Errorf("%s: got %q, %v, want %q", tc.path, stream.URLKind, err, tc.kind)
		}
	}
}

func TestXiaohongshuEpisodesOutsideHomeFeed(t *testing.T) {
	inst, err := LoadDir("builtin/xiaohongshu", RuntimeConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()

	const base = "https://www.rednote.com/explore/"
	const gallery = "1234567890abcdef12345678"
	const video = "abcdef1234567890abcdef12"
	note := func(id, data string) *fstest.MapFile {
		html := `<script>window.__INITIAL_STATE__={"noteDetailMap":{"` + id + `":{"note":` + data + `}}}</script>`
		return &fstest.MapFile{Data: []byte(html)}
	}
	pages := fstest.MapFS{
		"explore/" + gallery: note(gallery, `{"type":"normal","imageList":[{"url":"https://img.xhscdn.com/a.jpg"}]}`),
		"explore/" + video:   note(video, `{"type":"video","title":"海岸"}`),
	}
	inst.(*scriptInstance).net.tr.RegisterProtocol("https", http.NewFileTransportFS(pages))

	result, err := inst.BrowseCatalog(t.Context(), BrowseQuery{Query: base + gallery})
	if err != nil || len(result.Cards) != 1 || result.Cards[0].ContentKind != "gallery" {
		t.Fatalf("pasted gallery: %+v, %v", result, err)
	}
	page, err := inst.Episodes(t.Context(), result.Cards[0].ID, 0, 10)
	if err != nil || len(page.Episodes) != 0 || page.TotalCount != 0 {
		t.Errorf("gallery episodes: %+v, %v", page, err)
	}
	page, err = inst.Episodes(t.Context(), base+video, 0, 10)
	if err != nil || len(page.Episodes) != 1 || page.TotalCount != 1 ||
		page.Episodes[0].Token != base+video || page.Episodes[0].Title != "海岸" {
		t.Errorf("video episodes: %+v, %v", page, err)
	}
	if _, err := inst.Episodes(t.Context(), base+"000000000000000000000000", 0, 10); err == nil {
		t.Error("missing note returned episodes without an error")
	}
}

func TestXiaohongshuMediaKindsAndImageSizes(t *testing.T) {
	inst, err := LoadDir("builtin/xiaohongshu", RuntimeConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()

	const gallery = "111111111111111111111111"
	const video = "222222222222222222222222"
	const tagged = "333333333333333333333333"
	const sparse = "444444444444444444444444"
	const stream = "https://video.xhscdn.com/note.mp4"
	const og = `<meta property="og:video" content="` + stream + `">`
	const photos = `{"type":"normal","og:video":"https://unrelated.example/movie.mp4","imageList":[
		{"url":"https://img.xhscdn.com/1.jpg","width":719.6,"height":"959.4"},
		{"url":"https://img.xhscdn.com/2.jpg","width":"invalid","height":-1}]}`
	const clip = `{"type":"normal","video":{"media":{"stream":{"h264":[{"masterUrl":"` + stream + `"}]}}}}`
	page := func(tags, data string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(tags + `<script>window.__INITIAL_STATE__=` + data + `</script>`)}
	}
	links := og
	for _, id := range []string{gallery, video, tagged, sparse} {
		links += `<a href="/explore/` + id + `"></a>`
	}
	pages := fstest.MapFS{
		"zh": page(links, `{"feed":{"feeds":[
			{"id":"`+gallery+`","noteCard":`+photos+`},
			{"id":"`+video+`","noteCard":`+clip+`},
			{"id":"`+tagged+`","noteCard":{"type":"normal","og:video":"`+stream+`"}},
			{"id":"`+sparse+`","noteCard":{"type":"normal"}}]}}`),
		"explore/" + gallery: page("", `{"noteDetailMap":{"`+gallery+`":{"note":`+photos+`}}}`),
		"explore/" + video:   page(og, `{"noteDetailMap":{"`+video+`":{"note":{"type":"normal"}}}}`),
		"explore/" + sparse:  page(og, `{"noteDetailMap":{"`+sparse+`":{"note":{"type":"normal"}}}}`),
	}
	inst.(*scriptInstance).net.tr.RegisterProtocol("https", http.NewFileTransportFS(pages))
	feed, err := inst.HomeFeed(t.Context(), "")
	if err != nil || len(feed.Sections) != 1 || len(feed.Sections[0].Cards) != 4 {
		t.Fatalf("feed: %+v, %v", feed, err)
	}
	cards := feed.Sections[0].Cards
	for i, want := range []string{ContentKindGallery, "video", "video"} {
		if cards[i].ContentKind != want || cards[i].Playable != (want == "video") {
			t.Errorf("card %d: got %q, playable=%t, want %q", i, cards[i].ContentKind, cards[i].Playable, want)
		}
	}
	detail, err := inst.Detail(t.Context(), cards[0].ID)
	if err != nil || len(detail.Images) != 2 || detail.Images[0].Width != 720 || detail.Images[0].Height != 959 ||
		detail.Images[1].Width != 0 || detail.Images[1].Height != 0 {
		t.Errorf("gallery dimensions: %+v, %v", detail.Images, err)
	}
	detail, err = inst.Detail(t.Context(), cards[1].ID)
	if err != nil || detail.Card.ContentKind != "video" || !detail.Card.Playable {
		t.Fatalf("video detail: %+v, %v", detail.Card, err)
	}
	resolved, err := inst.ResolvePlayable(t.Context(), cards[1].ID, "")
	if err != nil || resolved.StreamURL != stream {
		t.Fatalf("video stream: %q, %v", resolved.StreamURL, err)
	}
	episodes, err := inst.Episodes(t.Context(), cards[3].ID, 0, 10)
	if err != nil || len(episodes.Episodes) != 1 {
		t.Fatalf("video identified only in detail: %+v, %v", episodes, err)
	}
}
