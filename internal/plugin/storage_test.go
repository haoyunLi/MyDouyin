package plugin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/MoeForge/moejs"
)

func TestPluginStorageProfileAndConcurrentEdits(t *testing.T) {
	root := t.TempDir()
	var a, b pluginStorage
	a.configure(root, "sample")
	b.configure(root, "sample")
	get := func(s *pluginStorage) string {
		v, err := s.jsGet(nil, moejs.Undefined(), []moejs.Value{moejs.String("notes")})
		if err != nil {
			t.Fatal(err)
		}
		if v.IsNullish() {
			return ""
		}
		return v.String()
	}
	set := func(s *pluginStorage, value string, old moejs.Value) (bool, error) {
		v, err := s.jsSet(nil, moejs.Undefined(), []moejs.Value{moejs.String("notes"), moejs.String(value), old})
		return v == moejs.Bool(true), err
	}
	var wg sync.WaitGroup
	winners := make(chan bool, 2)
	for i, instance := range []*pluginStorage{&a, &b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := set(instance, []string{"first", "second"}[i], moejs.Undefined())
			if err != nil {
				t.Error(err)
			}
			winners <- ok
		}()
	}
	wg.Wait()
	if <-winners == <-winners {
		t.Fatal("exactly one concurrent compare-and-set should succeed")
	}
	saved := get(&b)
	if saved != "first" && saved != "second" {
		t.Fatalf("reopened storage = %q", saved)
	}
	if ok, err := set(&a, strings.Repeat("x", pluginStorageQuota), moejs.String(saved)); err == nil || ok || get(&b) != saved {
		t.Fatal("oversize write changed saved data")
	}
	var fresh pluginStorage
	fresh.configure(root, "other")
	if get(&fresh) != "" {
		t.Fatal("another plugin could read the notes")
	}
	fresh.configure("", "sample")
	if get(&fresh) != "" {
		t.Fatal("in-memory profile could read disk")
	}
	fresh.configure(root, "sample")
	if get(&fresh) != saved {
		t.Fatal("profile did not restore saved data")
	}
	if info, err := os.Stat(filepath.Join(root, "sample-storage.json")); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal("storage permissions", err)
	}
	unprivileged := (&scriptInstance{manifest: Manifest{ID: "other"}}).hostGlobals()
	if unprivileged["storageGet"] != nil || unprivileged["storageSet"] != nil {
		t.Fatal("storage exposed without capability")
	}
}
