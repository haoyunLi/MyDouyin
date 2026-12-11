package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestXHSOfficialWebFirstLayout(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("MYDOUYIN_TEST_WEBKIT") != "1" {
		t.Skip("set MYDOUYIN_TEST_WEBKIT=1 on macOS to run the isolated WebKit layout fixture")
	}
	monitor, err := os.ReadFile("testdata/xhs_first_layout.js")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{
		"monitor": string(monitor), "preload": xhsWebPreload, "chrome": xhsWebChromeScript,
		"menu": xhsWebActionScript("menu", ""), "back": xhsWebActionScript("back", ""),
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "scripts.json")
	if err := os.WriteFile(config, data, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("xcrun", "swift", "-module-cache-path", dir, "testdata/xhs_first_layout.swift", config).CombinedOutput()
	if err != nil {
		t.Fatalf("WebKit first-layout regression: %v\n%s", err, output)
	}
	t.Logf("%s", output)
}
