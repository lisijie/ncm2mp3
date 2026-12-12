package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Icons are parsed once; ui.Icon draws them in the color of the surrounding
// text, so the same icon works on every background.
func svgIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" ` +
			`stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` +
			body + `</svg>`))
}

var (
	iconPlus     = svgIcon(`<path d="M12 5v14M5 12h14"/>`)
	iconNote     = svgIcon(`<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>`)
	iconDrop     = svgIcon(`<path d="M12 3v12M7 10l5 5 5-5"/><path d="M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>`)
	iconX        = svgIcon(`<path d="M6 6l12 12M18 6L6 18"/>`)
	iconOpen     = svgIcon(`<path d="M14 3h7v7M10 14L21 3M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"/>`)
	iconLock     = svgIcon(`<rect x="4" y="10" width="16" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>`)
	iconPlay     = svgIcon(`<path d="M8 5l11 7-11 7z"/>`)
	iconMusicBox = svgIcon(`<rect x="3" y="3" width="18" height="18" rx="4"/><path d="M9 16V8l6-1v8"/><circle cx="7.5" cy="16" r="1.5"/><circle cx="13.5" cy="15" r="1.5"/>`)
)

var (
	accentWash = s.LightDark(s.RGBA(91, 91, 214, 0.08), s.RGBA(143, 143, 255, 0.12))
	success    = s.LightDark(s.Hex("#0f7b4f"), s.Hex("#58d68d"))
	danger     = s.LightDark(s.Hex("#c0392b"), s.Hex("#ff7b72"))
	flacTint   = s.LightDark(s.RGBA(16, 150, 95, 0.10), s.RGBA(88, 214, 141, 0.14))
	flacText   = s.LightDark(s.Hex("#0b7a4b"), s.Hex("#6ee7b7"))
	brand      = s.LightDark(s.Hex("#6c5ce7"), s.Hex("#8d7cff"))
)

var (
	root = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch),
		s.Background(s.Palette.Background), s.Padding(20), s.Gap(18),
	)
	headerTitle = s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.SingleLine(true))
	subtle      = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	card        = s.Of(
		s.Width(s.Fill), s.Padding(16), s.Gap(12),
		s.Background(s.Palette.Surface), s.Radius(14),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.04)}),
	)
	cardTitle     = s.Of(s.FontSize(13), s.FontWeight(s.Semibold))
	fieldLabel    = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	hint          = s.Of(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	divider       = s.Of(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
	inputStyle    = s.Of(s.Height(32), s.FontSize(12), s.Radius(8))
	buttonPrimary = s.Of(
		s.Height(36), s.PaddingX(14), s.Radius(9), s.FontSize(12),
		s.FontWeight(s.Semibold),
	)
	buttonQuiet = s.Of(
		s.Height(30), s.PaddingX(10), s.Radius(8), s.FontSize(11),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
	iconButton = s.Of(
		s.Width(26), s.Height(26), s.Padding(0), s.Radius(7),
		s.Background(s.Transparent), s.BorderWidth(0),
		s.Hover(s.Background(s.Palette.SurfacePressed)),
	)
	dropStyle = s.Of(
		s.Width(s.Fill), s.Height(88), s.PaddingX(18), s.Gap(14),
		s.Align(s.Center), s.Radius(14),
		s.BorderWidth(1.5), s.BorderStyle(s.Dashed), s.BorderColor(s.Palette.BorderStrong),
		s.Background(s.Palette.Surface), s.Cursor(s.CursorPointer),
	)
	rowStyle = s.Of(
		s.Width(s.Fill), s.Padding(10), s.Gap(12), s.Align(s.Center),
		s.Radius(11), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)
	chipStyle = s.Of(
		s.PaddingX(8), s.PaddingY(3), s.Radius(999),
		s.Background(s.Palette.SurfaceHover), s.FontSize(10),
		s.TextColor(s.Palette.TextMuted),
	)
)

func (m *model) view() {
	m.ctx = ui.Current()
	rootEl := ui.Row().Style(root)
	rootEl.OnFileDragOver(m.dragOver.Set)
	rootEl.OnFileDrop(func(files []string) {
		m.dragOver.Set(false)
		m.addPaths(files)
	})
	rootEl.Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(14)).Children(func() {
			m.header()
			m.dropZone()
			m.listHeader()
			m.list()
		})
		m.sidebar()
	})

	if len(m.pending) > 0 {
		paths := m.pending
		m.pending = nil
		m.ctx.Post(func() { m.addPaths(paths) })
	}
}

func (m *model) header() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Box().Style(
			s.Width(40), s.Height(40), s.Radius(12), s.Background(brand),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(iconMusicBox).Style(s.Width(23), s.Height(23), s.TextColor(s.Palette.AccentText))
		})
		ui.Column().Style(s.Gap(1)).Children(func() {
			ui.Text("NCM 转 MP3").Style(headerTitle)
			ui.Text("网易云音乐 NCM 解密 · 无损还原 · 全部在本地完成").Style(subtle)
		})
		ui.Spacer()
		ui.Show(func() bool { return len(m.files.Get()) > 0 }, func() {
			ui.Button("清空列表").Style(buttonQuiet).Disabled(m.busy).OnClick(m.clear)
		})
		ui.PrimaryButton("").Label("添加文件").Style(buttonPrimary).Disabled(m.busy).OnClick(m.chooseFiles).Children(func() {
			ui.Icon(iconPlus).Style(s.Width(15), s.Height(15))
			ui.Text("添加文件")
		})
	})
}

func (m *model) dropZone() {
	ui.Row().Style(dropStyle,
		s.Hover(s.Background(accentWash), s.BorderColor(s.Palette.Accent)),
		s.When(m.dragOver, s.Background(accentWash), s.BorderColor(s.Palette.Accent)),
	).OnClick(m.chooseFiles).Children(func() {
		ui.Box().Style(
			s.Width(38), s.Height(38), s.Radius(19),
			s.Background(accentWash), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(iconDrop).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent))
		})
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(func() string {
				if m.dragOver.Get() {
					return "松开即可添加"
				}
				return "拖入 NCM 文件或文件夹"
			}).Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Text("支持批量拖放，也可以点击这里选择文件").Style(hint)
		})
		ui.Spacer()
		ui.Text("NCM  →  MP3 / FLAC").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	})
}

func (m *model) listHeader() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("文件列表").Style(cardTitle)
		ui.Badge(func() string { return fmt.Sprintf("%d", len(m.files.Get())) })
		ui.Spacer()
		ui.Text(func() string {
			total := len(m.files.Get())
			if total == 0 {
				return "等待添加文件"
			}
			done := 0
			failed := 0
			for _, it := range m.files.Get() {
				switch it.Status.Get() {
				case statusDone:
					done++
				case statusFailed:
					failed++
				}
			}
			if done == 0 && failed == 0 {
				return "等待开始"
			}
			if failed > 0 {
				return fmt.Sprintf("完成 %d · 失败 %d", done, failed)
			}
			return fmt.Sprintf("完成 %d / %d", done, total)
		}).Style(subtle)
	})
}

func (m *model) list() {
	ui.Show(func() bool { return len(m.files.Get()) == 0 }, func() {
		m.emptyState()
	}, func() {
		ui.ScrollView().Style(s.Grow(1), s.Gap(8), s.PaddingRight(4)).Children(func() {
			ui.For(m.files, func(it *fileItem) int { return it.ID }, m.fileRow)
		})
	})
}

func (m *model) emptyState() {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(9)).Children(func() {
		ui.Box().Style(
			s.Width(56), s.Height(56), s.Radius(16),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Icon(iconNote).Style(s.Width(26), s.Height(26), s.TextColor(s.Palette.TextMuted))
		})
		ui.Text("还没有文件").Style(s.FontSize(14), s.FontWeight(s.Semibold))
		ui.Text("把 .ncm 拖进窗口，或点击“添加文件”").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(6), s.Justify(s.Center), s.MarginTop(4)).Children(func() {
			for _, label := range []string{"MP3", "FLAC", "批量", "封面"} {
				ui.Text(label).Style(chipStyle)
			}
		})
	})
}

func (m *model) fileRow(it *fileItem) {
	ui.Row().Style(rowStyle, s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
		m.thumbnail(it)
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(it.Title).
				Style(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true)).
				Tooltip(it.Title)
			ui.Text(func() string {
				if it.Status.Get() == statusFailed {
					if msg := it.Message.Get(); msg != "" {
						return msg
					}
				}
				return it.subtitle()
			}).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).
				Tooltip(func() string {
					msg := it.Message.Get()
					if msg == "" {
						return it.Path
					}
					return it.Path + "\n" + msg
				})
		})
		ui.Column().Style(s.Width(130), s.Gap(3), s.Align(s.End)).Children(func() {
			ui.Text(func() string {
				if out := it.OutFormat.Get(); out != "" {
					return strings.ToUpper(out) + "  ·  " + humanSize(it.OutSize.Get())
				}
				if it.Format == "?" {
					return humanSize(it.Size)
				}
				return it.Format + "  ·  " + humanSize(it.Size)
			}).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Text(func() string { return statusLabel(it) }).
				Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(statusColor(it)))
			ui.Show(func() bool { return it.Status.Get() == statusRunning }, func() {
				ui.ProgressBar(it.Progress).Style(s.Width(112), s.Height(3), s.Radius(2))
			})
		})
		ui.Show(func() bool { return it.Status.Get() == statusDone }, func() {
			ui.Button("").Label("在 Finder 中显示").Tooltip("在 Finder 中显示").Style(iconButton).
				OnClick(func() { m.openResult(it.Output.Peek()) }).
				Children(func() {
					ui.Icon(iconOpen).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
				})
		})
		ui.Button("").Label("从列表移除").Tooltip("从列表移除").Style(iconButton).
			Disabled(m.busy).
			OnClick(func() { m.remove(it.ID) }).
			Children(func() {
				ui.Icon(iconX).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
			})
	})
}

func (m *model) thumbnail(it *fileItem) {
	if it.Thumb != nil {
		img := ui.Image(it.Thumb).Fit(ui.Cover).
			Style(s.Width(42), s.Height(42), s.Radius(8)).
			Label(it.Title + " 封面")
		if it.CoverFrom != "" {
			img.Tooltip(it.CoverFrom)
		}
		return
	}
	bg := accentWash
	text := s.Palette.Accent
	if it.Format == "FLAC" {
		bg = flacTint
		text = flacText
	}
	box := ui.Box().Style(
		s.Width(42), s.Height(42), s.Radius(8), s.Background(bg),
		s.Align(s.Center), s.Justify(s.Center),
	)
	if it.CoverFrom != "" {
		box.Tooltip(it.CoverFrom)
	}
	box.Children(func() {
		label := it.Format
		if label == "" || label == "?" {
			label = "NCM"
		}
		ui.Text(label).Style(s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(text))
	})
}

func statusLabel(it *fileItem) string {
	switch it.Status.Get() {
	case statusRunning:
		p := it.Progress.Get()
		if p <= 0 {
			return "转换中…"
		}
		return fmt.Sprintf("转换中 %.0f%%", p*100)
	case statusDone:
		if it.Warn.Get() {
			return "校验失败"
		}
		return "已完成"
	case statusFailed:
		return "失败"
	case statusSkipped:
		return "已跳过"
	default:
		return "等待"
	}
}

func statusColor(it *fileItem) s.Color {
	switch it.Status.Get() {
	case statusRunning:
		return s.Palette.Accent
	case statusDone:
		if it.Warn.Get() {
			return s.Palette.Warning
		}
		return success
	case statusFailed:
		return danger
	case statusSkipped:
		return s.Palette.TextMuted
	default:
		return s.Palette.TextMuted
	}
}

func (m *model) sidebar() {
	ui.Column().Style(s.Width(312), s.Gap(12)).Children(func() {
		m.settingsCard()
		m.taskCard()
		ui.Spacer()
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconLock).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
			ui.Text("全部在本地完成，不会上传任何文件").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func section(title string, body func()) {
	ui.Column().Style(card).Children(func() {
		ui.Text(title).Style(cardTitle)
		body()
	})
}

func (m *model) settingsCard() {
	section("输出设置", func() {
		ui.Text("输出格式").Style(fieldLabel)
		ui.Segmented(m.format, "自动", "MP3", "FLAC").FillEqually().Label("输出格式")
		ui.Show(func() bool { return m.format.Get() != 2 }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text("MP3 比特率").Style(s.FontSize(11), s.Grow(1))
				ui.Select(m.bitrate, []string{"128 kbps", "192 kbps", "256 kbps", "320 kbps"}).
					Style(s.Width(118)).Label("MP3 比特率")
			})
		})
		ui.Text("自动：MP3 保持 MP3，FLAC 保持无损。").Style(hint)
		ui.Box().Style(divider)
		ui.Text("输出位置").Style(fieldLabel)
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.TextInput(m.outDir).
				Placeholder("与源文件同目录").
				Style(inputStyle, s.Grow(1)).
				Label("输出文件夹")
			ui.Button("选择…").Style(buttonQuiet).OnClick(m.chooseOutDir)
		})
		ui.Text("留空时，每个文件输出到它自己的文件夹。").Style(hint)
		ui.Box().Style(divider)
		m.switchRow("写入歌曲标签", "标题、歌手、专辑与内嵌封面", m.tag)
		m.switchRow("同时导出封面", "优先使用 meta 里的高清封面", m.cover)
		ui.Text("自动匹配 meta/track-<musicId>.jpg 高清封面").Style(hint)
		ui.Box().Style(divider)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text("同名文件").Style(s.FontSize(11), s.Grow(1))
			ui.Select(m.onExists, []string{"自动重命名", "跳过", "覆盖"}).
				Style(s.Width(118)).Label("同名文件处理")
		})
	})
}

func (m *model) switchRow(label, description string, value *ui.Signal[bool]) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			ui.Text(label).Style(s.FontSize(12))
			ui.Text(description).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Switch(value, "").Label(label)
	})
}

func (m *model) taskCard() {
	section("任务进度", func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				total := len(m.files.Get())
				if total == 0 {
					return "尚未开始"
				}
				done, failed := 0, 0
				for _, it := range m.files.Get() {
					switch it.Status.Get() {
					case statusDone:
						done++
					case statusFailed:
						failed++
					}
				}
				if failed > 0 {
					return fmt.Sprintf("完成 %d · 失败 %d", done, failed)
				}
				return fmt.Sprintf("完成 %d / %d", done, total)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", m.progress.Get()*100) }).
				Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
		})
		ui.ProgressBar(m.progress).Style(s.Height(6), s.Radius(3))
		ui.Show(m.busy, func() {
			ui.Button("取消转换").Style(s.Height(38), s.Radius(9), s.FontSize(12), s.TextColor(s.Palette.Danger)).
				OnClick(m.cancelRun)
		}, func() {
			ui.PrimaryButton("").Label("开始转换").Style(s.Height(38), s.Radius(9), s.FontSize(13), s.FontWeight(s.Semibold)).
				Disabled(func() bool { return len(m.files.Get()) == 0 }).
				OnClick(m.start).
				Children(func() {
					ui.Icon(iconPlay).Style(s.Width(14), s.Height(14))
					ui.Text(func() string { return m.startLabel() })
				})
		})
		ui.Text(m.status).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}
