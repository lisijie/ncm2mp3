package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestViewStartsEmpty(t *testing.T) {
	m := newModel()
	tt := ui.NewTester(m.view, 1080, 720)
	defer tt.Close()

	for _, want := range []string{"NCM 转 MP3", "还没有文件", "输出设置", "开始转换"} {
		if !tt.HasText(want) {
			t.Errorf("view does not show %q: %q", want, tt.Texts())
		}
	}
}

func TestDropInvalidFileShowsFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.ncm")
	if err := os.WriteFile(path, []byte("not an ncm"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newModel()
	tt := ui.NewTester(m.view, 1080, 720)
	defer tt.Close()
	if !tt.DropFiles(ui.Point{X: 420, Y: 300}, path) {
		t.Fatal("drop target did not take the file")
	}
	if !tt.HasText("broken") || !tt.HasText("失败") {
		t.Fatalf("row after a broken file: %q", tt.Texts())
	}
}
