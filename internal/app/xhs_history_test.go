package app

import (
	"testing"

	"douyin/internal/plugin"
)

func TestXHSLegacyHistoryRecoversAuthorByNoteIdentity(t *testing.T) {
	const noteID = "https://www.rednote.com/zh/discovery/item/507f1f77bcf86cd799439011"
	const authorURL = "https://www.rednote.com/zh/user/profile/507f191e810c19729de860ea"
	known := plugin.CatalogCard{ID: noteID + "?xsec_source=share", AuthorURL: authorURL, Remarks: "港口摄影师", ContentKind: "video"}
	p := &pluginApp{homeSections: []plugin.FeedSection{{Cards: []plugin.CatalogCard{known}}}}
	a := &app{}
	old := plugin.CatalogCard{ID: noteID, Remarks: known.Remarks}
	a.xhsRestoreAuthor(p, &old)
	if old.AuthorURL != authorURL || old.ContentKind != "video" {
		t.Fatalf("legacy history missed its published author: %+v", old)
	}
	different := plugin.CatalogCard{ID: "https://www.rednote.com/zh/discovery/item/507f1f77bcf86cd799439012", Remarks: known.Remarks}
	a.xhsRestoreAuthor(p, &different)
	if different.AuthorURL != "" {
		t.Fatalf("inferred authority from a display name: %+v", different)
	}
	xhsApplyAuthor(&different, "https://example.com/user/profile/507f191e810c19729de860ea", known.Remarks)
	if different.AuthorURL != "" {
		t.Fatal("accepted a third-party byline")
	}
}
