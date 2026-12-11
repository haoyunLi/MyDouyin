package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"douyin/internal/plugin"
)

func TestXHSFollowSourceIdentities(t *testing.T) {
	const root = "https://www.rednote.com/user/profile/"
	self := root + "111111111111111111111111"
	a := root + "aaaaaaaaaaaaaaaaaaaaaaaa"
	b := root + "bbbbbbbbbbbbbbbbbbbbbbbb"
	result := xhsFollowSource{SelfURL: self}
	row := func(url string) plugin.CatalogCard {
		return plugin.CatalogCard{AuthorURL: url, Remarks: "同名作者"}
	}
	if !result.addFollowBatch(xhsFollowSnapshot{SelfURL: self, Authors: []plugin.CatalogCard{row(a), row(a + "?via=other"), row(self), row("https://other.test/user/profile/aaaaaaaaaaaaaaaaaaaaaaaa")}, Count: "2"}) || !result.Partial || len(result.Authors) != 1 {
		t.Fatalf("first page %+v", result)
	}
	if !result.addFollowBatch(xhsFollowSnapshot{SelfURL: self, Authors: []plugin.CatalogCard{row(b)}, Count: "2"}) || result.Partial || len(result.Authors) != 2 {
		t.Fatalf("second page %+v", result)
	}
	if result.addFollowBatch(xhsFollowSnapshot{SelfURL: b, Authors: []plugin.CatalogCard{row(b)}}) {
		t.Fatal("accepted another account")
	}
}

func TestXHSFollowSourceOwnOrigin(t *testing.T) {
	for _, tc := range []struct {
		inputs []string
		want   string
	}{
		{nil, xhsWebHome},
		{[]string{"https://www.xiaohongshu.com/user/profile/111111111111111111111111", "https://www.rednote.com/zh"}, "https://www.xiaohongshu.com/explore"},
		{[]string{"https://www.xiaohongshu.com.example.org/", "https://rednote.com/en"}, "https://rednote.com/zh"},
		{[]string{"http://xiaohongshu.com/", "https://name@xiaohongshu.com/"}, xhsWebHome},
	} {
		if got := xhsFollowHome(tc.inputs...); got != tc.want {
			t.Errorf("home %q, want %q", got, tc.want)
		}
	}
}

func TestXHSFollowSourceRenderedDOM(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("set MYDOUYIN_TEST_WEBKIT=1 on macOS to run the isolated WebKit fixture")
	}
	dir := t.TempDir()
	fixture, err := os.ReadFile("testdata/xhs_follow_source_fixture.js")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "fixture.js")
	script := "const identity=()=>" + xhsWebAccountIdentityJS + ";\nconst read=args=>JSON.parse((" + xhsFollowReadPage + ")(args));\n" + string(fixture)
	if err = os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "swift", "-module-cache-path", dir, "testdata/xhs_follow_source_webkit.swift", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WebKit fixture: %s: %v", output, err)
	}
}
