package plugin

import (
	"net/http"
	"testing"
	"testing/fstest"
)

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
