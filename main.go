package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ncm2mp3-app/internal/ncm"
)

type itemStatus int

const (
	statusWaiting itemStatus = iota
	statusRunning
	statusDone
	statusFailed
	statusSkipped
)

// fileItem is one row of the list. Its fields that change during conversion
// are signals, so the row updates without rebuilding the list.
type fileItem struct {
	ID        int
	Path      string
	Title     string
	Artist    string
	Album     string
	Format    string
	Size      int64
	CoverFrom string
	Thumb     *ui.Bitmap
	Status    *ui.Signal[itemStatus]
	Progress  *ui.Signal[float64]
	Message   *ui.Signal[string]
	Output    *ui.Signal[string]
	OutFormat *ui.Signal[string]
	OutSize   *ui.Signal[int64]
	Warn      *ui.Signal[bool]
}

// model is the window's state. It outlives the view, which is made once.
type model struct {
	files *ui.Signal[[]*fileItem]

	format   *ui.Signal[int]
	bitrate  *ui.Signal[string]
	outDir   *ui.Signal[string]
	tag      *ui.Signal[bool]
	cover    *ui.Signal[bool]
	onExists *ui.Signal[string]

	busy     *ui.Signal[bool]
	progress *ui.Signal[float64]
	status   *ui.Signal[string]
	done     *ui.Signal[int]
	failed   *ui.Signal[int]
	skipped  *ui.Signal[int]
	dragOver *ui.Signal[bool]

	win     *mygo.Window
	ctx     *ui.Context
	cancel  context.CancelFunc
	nextID  int
	pending []string
}

func newModel() *model {
	return &model{
		files:    ui.NewSignalFunc([]*fileItem(nil), nil),
		format:   ui.NewSignal(0),
		bitrate:  ui.NewSignal("320 kbps"),
		outDir:   ui.NewSignal(""),
		tag:      ui.NewSignal(true),
		cover:    ui.NewSignal(false),
		onExists: ui.NewSignal("自动重命名"),
		busy:     ui.NewSignal(false),
		progress: ui.NewSignal(0.0),
		status:   ui.NewSignal("添加 NCM 文件，或把它们拖进窗口"),
		done:     ui.NewSignal(0),
		failed:   ui.NewSignal(0),
		skipped:  ui.NewSignal(0),
		dragOver: ui.NewSignal(false),
	}
}

func (m *model) toast(text string) {
	if m.ctx == nil || text == "" {
		return
	}
	m.ctx.Toast(text)
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func (it *fileItem) subtitle() string {
	parts := make([]string, 0, 2)
	if it.Artist != "" {
		parts = append(parts, it.Artist)
	}
	if it.Album != "" {
		parts = append(parts, it.Album)
	}
	if len(parts) == 0 {
		return "未知歌手"
	}
	return strings.Join(parts, "  ·  ")
}

// expandPaths accepts files and folders; folders are searched recursively.
func expandPaths(paths []string) []string {
	var out []string
	for _, path := range paths {
		path = filepath.Clean(path)
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		if st.IsDir() {
			_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".ncm") {
					out = append(out, p)
				}
				return nil
			})
			continue
		}
		if strings.EqualFold(filepath.Ext(path), ".ncm") {
			out = append(out, path)
		}
	}
	return out
}

func (m *model) addPaths(paths []string) {
	if m.busy.Get() {
		m.toast("转换进行中，完成后再添加文件")
		return
	}
	paths = expandPaths(paths)
	if len(paths) == 0 {
		m.toast("没有找到 .ncm 文件")
		return
	}

	seen := make(map[string]bool, len(m.files.Peek()))
	for _, item := range m.files.Peek() {
		seen[item.Path] = true
	}

	var added []*fileItem
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		item := &fileItem{
			ID:        m.nextID,
			Path:      abs,
			Status:    ui.NewSignal(statusWaiting),
			Progress:  ui.NewSignal(0.0),
			Message:   ui.NewSignal(""),
			Output:    ui.NewSignal(""),
			OutFormat: ui.NewSignal(""),
			OutSize:   ui.NewSignal(int64(0)),
			Warn:      ui.NewSignal(false),
		}
		m.nextID++

		c, err := ncm.Parse(abs)
		if err != nil {
			item.Format = "?"
			item.Title = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
			item.Status.Set(statusFailed)
			item.Message.Set(err.Error())
			if st, e := os.Stat(abs); e == nil {
				item.Size = st.Size()
			}
			added = append(added, item)
			continue
		}
		item.Format = strings.ToUpper(c.AudioFormat)
		item.Title = c.Meta.Title
		if item.Title == "" {
			item.Title = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
		}
		item.Artist = c.Meta.ArtistText()
		item.Album = c.Meta.Album
		item.Size = c.FileSize
		switch c.CoverSource {
		case "meta":
			item.CoverFrom = "封面来自 " + c.CoverPath
		case "embedded":
			item.CoverFrom = "封面来自 NCM 内嵌图片"
		}
		if len(c.Cover) > 0 {
			if bmp, err := ui.DecodeBitmapScaled(c.Cover, 96); err == nil {
				item.Thumb = bmp
			}
		}
		added = append(added, item)
	}

	if len(added) == 0 {
		m.toast("这些文件已经在列表里了")
		return
	}
	m.files.Update(func(list []*fileItem) []*fileItem {
		return append(list, added...)
	})
	m.status.Set(fmt.Sprintf("已添加 %d 个文件，可以开始转换", len(added)))
	m.toast(fmt.Sprintf("已添加 %d 个文件", len(added)))
}

func (m *model) remove(id int) {
	if m.busy.Get() {
		return
	}
	m.files.Update(func(list []*fileItem) []*fileItem {
		out := list[:0]
		for _, item := range list {
			if item.ID != id {
				out = append(out, item)
			}
		}
		return out
	})
}

func (m *model) clear() {
	if m.busy.Get() {
		return
	}
	m.files.Set(nil)
	m.progress.Set(0)
	m.status.Set("添加 NCM 文件，或把它们拖进窗口")
	m.done.Set(0)
	m.failed.Set(0)
	m.skipped.Set(0)
}

func (m *model) chooseFiles() {
	if m.win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      m.win,
			Title:       "选择 NCM 文件",
			ButtonLabel: "添加",
			Multiple:    true,
			Filters: []mygo.FileFilter{
				{Name: "网易云音乐 NCM", Extensions: []string{"ncm"}},
				{Name: "所有文件", Extensions: []string{"*"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if m.ctx != nil {
			m.ctx.Post(func() { m.addPaths(paths) })
		}
	}()
}

func (m *model) chooseOutDir() {
	if m.win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            m.win,
			Title:             "选择输出文件夹",
			ButtonLabel:       "选择",
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if m.ctx != nil {
			m.ctx.Post(func() { m.outDir.Set(paths[0]) })
		}
	}()
}

func (m *model) options() ncm.Options {
	formats := []string{"auto", "mp3", "flac"}
	onExists := map[string]string{
		"跳过":    "skip",
		"自动重命名": "rename",
		"覆盖":    "overwrite",
	}
	bitrate := strings.TrimSuffix(m.bitrate.Get(), " kbps") + "k"
	return ncm.Options{
		OutDir:   m.outDir.Get(),
		Format:   formats[m.format.Get()],
		Bitrate:  bitrate,
		Tag:      m.tag.Get(),
		Cover:    m.cover.Get(),
		Template: ncm.DefaultTemplate,
		OnExists: onExists[m.onExists.Get()],
		Verify:   true,
	}
}

func (m *model) openResult(path string) {
	if path == "" {
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

func (m *model) start() {
	if m.busy.Get() || m.ctx == nil {
		return
	}
	all := m.files.Peek()
	items := make([]*fileItem, 0, len(all))
	for _, item := range all {
		if item.Format == "?" {
			continue
		}
		if item.Status.Peek() == statusDone || item.Status.Peek() == statusSkipped {
			continue
		}
		items = append(items, item)
	}
	rerun := false
	if len(items) == 0 {
		// Pressing Start again after everything finished reconverts the list,
		// which is how a changed format or output setting is applied.
		for _, item := range all {
			if item.Format != "?" {
				items = append(items, item)
			}
		}
		rerun = len(items) > 0
	}
	if len(items) == 0 {
		m.toast("没有待转换的文件")
		return
	}

	opts := m.options()
	total := len(items)
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.busy.Set(true)
	m.progress.Set(0)
	m.done.Set(0)
	m.failed.Set(0)
	m.skipped.Set(0)
	if rerun {
		m.status.Set("重新转换…")
	}
	c := m.ctx

	for _, item := range items {
		item.Status.Set(statusWaiting)
		item.Progress.Set(0)
		item.Message.Set("")
		item.OutFormat.Set("")
		item.OutSize.Set(int64(0))
		item.Warn.Set(false)
	}

	go func() {
		done, failed, skipped := 0, 0, 0
		for i, item := range items {
			if ctx.Err() != nil {
				break
			}
			idx, it := i, item
			c.Post(func() {
				it.Status.Set(statusRunning)
				it.Progress.Set(0)
				m.status.Set("正在转换：" + it.Title)
			})

			res, err := ncm.Convert(ctx, it.Path, opts, func(f float64) {
				if f < 0 || ctx.Err() != nil {
					return
				}
				c.Post(func() {
					it.Progress.Set(f)
					m.progress.Set((float64(idx) + f) / float64(total))
				})
			})

			if err != nil {
				if ctx.Err() != nil {
					c.Post(func() {
						it.Status.Set(statusWaiting)
						it.Progress.Set(0)
					})
					break
				}
				failed++
				msg := err.Error()
				f := failed
				c.Post(func() {
					it.Status.Set(statusFailed)
					it.Message.Set(msg)
					m.failed.Set(f)
					m.progress.Set(float64(idx+1) / float64(total))
				})
				continue
			}

			if res.Status == "skipped" {
				skipped++
				s := skipped
				c.Post(func() {
					it.Status.Set(statusSkipped)
					it.Progress.Set(1)
					it.Message.Set(res.Message)
					m.skipped.Set(s)
					m.progress.Set(float64(idx+1) / float64(total))
				})
				continue
			}

			done++
			message := res.Message
			if res.Verified != nil {
				prefix := ""
				if message != "" {
					prefix = message + " · "
				}
				if *res.Verified {
					message = prefix + "MD5 校验通过"
				} else {
					message = prefix + "MD5 校验失败"
				}
			}
			if len(res.Warnings) > 0 {
				message += "\n" + strings.Join(res.Warnings, "\n")
			}
			d := done
			c.Post(func() {
				it.Status.Set(statusDone)
				it.Progress.Set(1)
				it.Output.Set(res.Output)
				it.OutFormat.Set(res.TargetFormat)
				it.OutSize.Set(res.Size)
				it.Warn.Set(res.Verified != nil && !*res.Verified)
				it.Message.Set(message)
				m.done.Set(d)
				m.progress.Set(float64(idx+1) / float64(total))
			})
		}

		c.Post(func() {
			m.busy.Set(false)
			m.cancel = nil
			m.progress.Set(float64(done+skipped+failed) / float64(total))
			switch {
			case ctx.Err() != nil:
				m.status.Set(fmt.Sprintf("已取消 · 完成 %d，跳过 %d，失败 %d", done, skipped, failed))
			case failed > 0:
				m.status.Set(fmt.Sprintf("完成 %d，跳过 %d，失败 %d", done, skipped, failed))
				c.Toast(fmt.Sprintf("有 %d 个文件转换失败", failed))
			default:
				m.status.Set(fmt.Sprintf("完成 %d，跳过 %d", done, skipped))
				c.Toast(fmt.Sprintf("转换完成：%d 个文件", done))
			}
		})
	}()
}

func (m *model) startLabel() string {
	if len(m.files.Get()) == 0 {
		return "开始转换"
	}
	for _, it := range m.files.Get() {
		if it.Format == "?" {
			continue
		}
		switch it.Status.Get() {
		case statusWaiting, statusFailed:
			return "开始转换"
		}
	}
	return "重新转换"
}

func (m *model) cancelRun() {
	if m.cancel != nil {
		m.status.Set("正在取消…")
		m.cancel()
	}
}

func (m *model) onOpenFile(path string) {
	if m.ctx == nil {
		m.pending = append(m.pending, path)
		return
	}
	m.ctx.Post(func() { m.addPaths([]string{path}) })
}

func (m *model) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{Label: "添加 NCM 文件…", Accelerator: "CmdOrCtrl+O", Click: func(*mygo.MenuItem, *mygo.Window) {
				m.chooseFiles()
			}},
			{Label: "开始转换", Accelerator: "CmdOrCtrl+Return", Click: func(*mygo.MenuItem, *mygo.Window) {
				m.start()
			}},
			mygo.Separator(),
			{Label: "清空列表", Click: func(*mygo.MenuItem, *mygo.Window) { m.clear() }},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu, Label: "编辑"},
		{Role: mygo.RoleWindowMenu, Label: "窗口"},
	})
}

func main() {
	m := newModel()
	mygo.App.SetOpenFileExtensions("ncm")
	mygo.App.OnOpenFile(m.onOpenFile)

	mygo.App.WhenReady(func() {
		m.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "NCM 转 MP3",
			Width:     1080,
			Height:    720,
			MinWidth:  960,
			MinHeight: 700,
			StateKey:  "main",
			Content:   ui.View(m.view),
		})
		mygo.App.SetMenu(m.menu())
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
