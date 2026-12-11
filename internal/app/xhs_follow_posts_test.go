package app

import (
	"fmt"
	"reflect"
	"testing"

	"douyin/internal/plugin"
)

const xhsPostsTestHost = "https://www.rednote.com"
const xhsPostsTestOwner = "507f1f77bcf86cd799439011"
const xhsPostsTestForeign = "507f1f77bcf86cd799439022"

func TestXHSFollowPostsChecksBothAuthorAndNote(t *testing.T) {
	who := plugin.CatalogCard{AuthorURL: xhsPostsTestHost + "/zh/user/profile/" + xhsPostsTestOwner, Remarks: "相同名字"}
	other := xhsPostsTestHost + "/zh/user/profile/" + xhsPostsTestForeign
	generic := xhsPostsTestHost + "/zh/explore/507f1f77bcf86cd799439033?xsec_source=pc_user"
	nested := who.AuthorURL + "/507f1f77bcf86cd799439033?xsec_source=pc_user"
	for _, tc := range []struct{ label, href, byline, kind string }{
		{"generic with own byline", generic, who.AuthorURL, "video"},
		{"nested with no byline", nested, "", "video"},
		{"nested with both proofs", nested, who.AuthorURL, "video"},
		{"generic lacks stable author", generic, "", ""},
		{"different author same name", generic, other, ""},
		{"nested owner conflicts with byline", nested, other, ""},
		{"foreign nested even with our byline", other + "/507f1f77bcf86cd799439033", who.AuthorURL, ""},
		{"untrusted note domain", "https://rednote.com.evil.invalid/explore/507f1f77bcf86cd799439033", who.AuthorURL, ""},
		{"cover only", "", who.AuthorURL, "preview"},
		{"cover attributed to someone else", "", other, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			card, ok := xhsOwnedPost(who, xhsPublishedRow{Title: "同名笔记", Link: tc.href, Byline: tc.byline, Cover: "https://sns-web.rednotecdn.com/public/cover", Video: true})
			if (tc.kind != "") != ok || card.ContentKind != tc.kind {
				t.Fatalf("accepted=%v kind=%q", ok, card.ContentKind)
			}
			if ok && (card.ID != tc.href || xhsFollowID(card) != xhsPostsTestOwner || card.Playable != (tc.kind == "video")) {
				t.Fatalf("identity, note link or playable flag lost")
			}
		})
	}
}

func TestXHSFollowPostsPagesAndFairMerge(t *testing.T) {
	a := plugin.CatalogCard{AuthorURL: xhsPostsTestHost + "/user/profile/" + xhsPostsTestOwner}
	b := plugin.CatalogCard{AuthorURL: xhsPostsTestHost + "/user/profile/" + xhsPostsTestForeign}
	cards := func(author plugin.CatalogCard, n, offset int) []plugin.CatalogCard {
		var ret []plugin.CatalogCard
		for i := 0; i < n; i++ {
			ret = append(ret, plugin.CatalogCard{ID: xhsPostsTestHost + fmt.Sprintf("/explore/%024x", offset+i), AuthorURL: author.AuthorURL, ContentKind: "note"})
		}
		return ret
	}
	ac, bc := cards(a, 10, 1), cards(b, 2, 20)
	page1 := xhsPageOfPosts(ac, 1, xhsPostsTestOwner)
	page2 := xhsPageOfPosts(ac, 2, xhsPostsTestOwner)
	if len(page1.Cards) != 8 || !page1.HasMore || len(page2.Cards) != 2 || page2.HasMore || page2.Cards[0].ID != ac[8].ID {
		t.Fatal("pagination repeated or dropped notes")
	}
	preview := plugin.CatalogCard{Title: "封面", PosterURL: "https://sns-web.rednotecdn.com/cover", AuthorURL: a.AuthorURL, ContentKind: "preview"}
	covers := xhsPageOfPosts([]plugin.CatalogCard{preview}, 1, xhsPostsTestOwner)
	if len(covers.Cards) != 0 || len(covers.Previews) != 1 || covers.Status != "covers" {
		t.Fatal("cover presented as an actionable post")
	}
	foreignNested := plugin.CatalogCard{AuthorURL: a.AuthorURL, ID: b.AuthorURL + "/507f1f77bcf86cd799439099", ContentKind: "note"}
	unresolvedShare := plugin.CatalogCard{AuthorURL: a.AuthorURL, ID: "https://xhslink.com/o/Unverified", ContentKind: "note"}
	actual := xhsInterleaveFollowPosts([]plugin.CatalogCard{a, b, a}, map[string][]plugin.CatalogCard{
		xhsPostsTestOwner: {ac[0], bc[0], preview, foreignNested, unresolvedShare, ac[1], ac[0], ac[2]}, xhsPostsTestForeign: bc,
	})
	want := []plugin.CatalogCard{ac[0], bc[0], ac[1], bc[1], ac[2]}
	if !reflect.DeepEqual(actual, want) {
		t.Fatal("non-members, repeats or previews leaked into the mixed feed")
	}
}
