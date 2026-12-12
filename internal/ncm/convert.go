package ncm

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultTemplate is the file name template desktop users start with.
const DefaultTemplate = "{artist} - {title}"

var Extensions = map[string]string{
	"mp3": "mp3", "flac": "flac", "m4a": "m4a", "ogg": "ogg",
	"wav": "wav", "aac": "aac", "ape": "ape", "wma": "wma",
}

// Options controls one conversion.
type Options struct {
	OutDir   string
	Format   string // auto, mp3 or flac
	Bitrate  string // e.g. 320k
	Tag      bool
	Cover    bool
	Template string
	OnExists string // skip, rename or overwrite
	Verify   bool
}

// Progress receives a fraction from 0 to 1, or a negative value for activity
// of unknown length.
type Progress func(fraction float64)

// Result describes what happened to one file.
type Result struct {
	Source       string
	Output       string
	Status       string // converted or skipped
	Message      string
	SourceFormat string
	TargetFormat string
	CoverPath    string
	Size         int64
	Elapsed      time.Duration
	Verified     *bool
	Warnings     []string
}

// TargetFormat resolves the requested output format for a source format.
func TargetFormat(source, requested string) (string, error) {
	switch requested {
	case "", "auto":
		if _, ok := Extensions[source]; !ok {
			return "", fmt.Errorf("暂不支持输出 %s 格式", source)
		}
		return source, nil
	case "mp3":
		return "mp3", nil
	case "flac":
		if source != "flac" {
			return "", fmt.Errorf("源音频是 %s，转成 FLAC 没有意义", strings.ToUpper(source))
		}
		return "flac", nil
	}
	return "", fmt.Errorf("未知的目标格式：%s", requested)
}

func formatValues(c *Container) map[string]string {
	fallback := strings.TrimSuffix(filepath.Base(c.Path), filepath.Ext(c.Path))
	title := c.Meta.Title
	if title == "" {
		title = fallback
	}
	return map[string]string{
		"title":    title,
		"artist":   c.Meta.ArtistText(),
		"album":    c.Meta.Album,
		"format":   c.AudioFormat,
		"id":       c.Meta.MusicID,
		"duration": c.Meta.DurationText(),
	}
}

var templateVar = regexp.MustCompile(`\{([a-z]+)\}`)

// RenderName turns the template into a safe file name without extension.
func RenderName(c *Container, template string) (string, error) {
	if template == "" {
		template = DefaultTemplate
	}
	values := formatValues(c)
	if template == DefaultTemplate && values["artist"] == "" {
		template = "{title}"
	}
	var unknown string
	out := templateVar.ReplaceAllStringFunc(template, func(m string) string {
		key := m[1 : len(m)-1]
		if v, ok := values[key]; ok {
			return v
		}
		if unknown == "" {
			unknown = key
		}
		return ""
	})
	if unknown != "" {
		return "", fmt.Errorf("命名模板包含未知变量 {%s}", unknown)
	}
	out = sanitizeName(out)
	return out, nil
}

var invalidName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

var windowsReserved = func() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for _, prefix := range []string{"COM", "LPT"} {
		for i := 1; i <= 9; i++ {
			m[prefix+strconv.Itoa(i)] = true
		}
	}
	return m
}()

func sanitizeName(name string) string {
	name = invalidName.ReplaceAllString(name, "_")
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, " .")
	name = strings.TrimLeft(name, "-_")
	name = strings.TrimSpace(name)
	name = strings.TrimRight(name, "-_")
	if name == "" {
		name = "未命名"
	}
	if utf8.RuneCountInString(name) > 160 {
		runes := []rune(name)
		name = strings.TrimRight(string(runes[:160]), " .")
	}
	if windowsReserved[strings.ToUpper(name)] {
		name = "_" + name
	}
	return name
}

func uniqueDestination(path string) string {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
}

func resolveDestination(desired, onExists string) (string, bool) {
	if _, err := os.Stat(desired); errors.Is(err, os.ErrNotExist) {
		return desired, false
	}
	switch onExists {
	case "skip":
		return "", true
	case "overwrite":
		return desired, false
	default:
		return uniqueDestination(desired), false
	}
}

func makeReadable(path string) { _ = os.Chmod(path, 0o644) }

func tempPath(dir, pattern string) (*os.File, error) {
	return os.CreateTemp(dir, pattern)
}

type countingWriter struct {
	w        io.Writer
	total    int64
	done     int64
	last     time.Time
	progress Progress
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	w.done += int64(n)
	if w.progress != nil && w.total > 0 {
		now := time.Now()
		if now.Sub(w.last) > 80*time.Millisecond || w.done == w.total {
			w.last = now
			w.progress(float64(w.done) / float64(w.total))
		}
	}
	return n, err
}

func copyDecrypted(ctx context.Context, c *Container, dst io.Writer, skip int64, progress Progress) error {
	audio, err := c.OpenAudio()
	if err != nil {
		return err
	}
	defer audio.Close()
	if skip > 0 {
		if err := audio.Skip(skip); err != nil {
			return err
		}
	}
	writer := &countingWriter{w: dst, total: c.AudioSize, done: skip, progress: progress}
	buf := make([]byte, 256*1024)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		n, err := audio.Read(buf)
		if n > 0 {
			if _, werr := writer.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func writeMP3(ctx context.Context, c *Container, dst string, opts Options, progress Progress) (bool, error) {
	var tag []byte
	if opts.Tag {
		tag = BuildID3(c.Meta, c.Cover, c.CoverMIME)
	}
	if len(tag) == 0 {
		f, err := os.Create(dst)
		if err != nil {
			return false, err
		}
		if err := copyDecrypted(ctx, c, f, 0, progress); err != nil {
			f.Close()
			return false, err
		}
		return false, f.Close()
	}

	audio, err := c.OpenAudio()
	if err != nil {
		return false, err
	}
	defer audio.Close()
	header := make([]byte, 10)
	n, _ := io.ReadFull(audio, header)
	tagSize := id3v2Size(header[:n], c.AudioSize)

	f, err := os.Create(dst)
	if err != nil {
		return false, err
	}
	if _, err := f.Write(tag); err != nil {
		f.Close()
		return false, err
	}
	if tagSize > 10 {
		if err := audio.Skip(tagSize - 10); err != nil {
			f.Close()
			return false, err
		}
	} else {
		if _, err := f.Write(header[:n]); err != nil {
			f.Close()
			return false, err
		}
		tagSize = int64(n)
	}
	done := tagSize
	writer := &countingWriter{w: f, total: c.AudioSize, done: done, progress: progress}
	buf := make([]byte, 256*1024)
	for {
		select {
		case <-ctx.Done():
			f.Close()
			return false, ctx.Err()
		default:
		}
		n, err := audio.Read(buf)
		if n > 0 {
			if _, werr := writer.Write(buf[:n]); werr != nil {
				f.Close()
				return false, werr
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			f.Close()
			return false, err
		}
	}
	return true, f.Close()
}

func ffmpegPath() string {
	if env := os.Getenv("NCM2MP3_FFMPEG"); env != "" {
		if st, err := os.Stat(env); err == nil && !st.IsDir() {
			return env
		}
	}
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path
	}
	// Apps started from Finder get a minimal PATH, so look where Homebrew and
	// common installers put ffmpeg.
	for _, path := range []string{
		"/opt/homebrew/bin/ffmpeg",
		"/usr/local/bin/ffmpeg",
		"/opt/local/bin/ffmpeg",
	} {
		if st, err := os.Stat(path); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return path
		}
	}
	return ""
}

func transcodeMP3(ctx context.Context, c *Container, rawPath, outPath, bitrate string, durationMS int64, progress Progress) error {
	ffmpeg := ffmpegPath()
	if ffmpeg == "" {
		return errors.New("未找到 ffmpeg，请先安装（brew install ffmpeg），或改用“自动”保留 FLAC")
	}
	if bitrate == "" {
		bitrate = "320k"
	}
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", rawPath,
		"-map", "0:a:0",
		"-c:a", "libmp3lame",
		"-b:a", bitrate,
		"-id3v2_version", "3",
		"-map_metadata", "-1",
		"-progress", "pipe:1",
		"-nostats",
		outPath,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 ffmpeg：%w", err)
	}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		var micros int64
		switch key {
		case "out_time_us":
			micros, _ = strconv.ParseInt(value, 10, 64)
		case "out_time_ms": // ffmpeg has historically used microseconds here
			micros, _ = strconv.ParseInt(value, 10, 64)
		default:
			continue
		}
		if progress != nil && durationMS > 0 {
			frac := float64(micros) / float64(durationMS*1000)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			progress(0.35 + 0.6*frac)
		}
	}
	if err := cmd.Wait(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if i := strings.LastIndexByte(detail, '\n'); i >= 0 {
			detail = detail[i+1:]
		}
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("ffmpeg 转码失败：%s", detail)
	}
	return nil
}

func expectedMD5(c *Container) string {
	value := strings.ToLower(strings.TrimSpace(c.Meta.DocID))
	if len(value) != 32 {
		return ""
	}
	if _, err := hex.DecodeString(value); err != nil {
		return ""
	}
	return value
}

func verifyMD5(c *Container) (string, error) {
	audio, err := c.OpenAudio()
	if err != nil {
		return "", err
	}
	defer audio.Close()
	h := md5.New()
	if _, err := io.Copy(h, audio); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func saveCover(c *Container, destAudio, onExists string) (string, error) {
	if len(c.Cover) == 0 {
		return "", nil
	}
	ext := c.CoverExt
	if ext == "" {
		ext = "jpg"
	}
	stem := strings.TrimSuffix(destAudio, filepath.Ext(destAudio))
	path := stem + "." + ext
	if _, err := os.Stat(path); err == nil {
		switch onExists {
		case "skip":
			return "", nil
		case "rename":
			for i := 1; ; i++ {
				candidate := fmt.Sprintf("%s-cover (%d).%s", stem, i, ext)
				if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
					path = candidate
					break
				}
			}
		}
	}
	if err := os.WriteFile(path, c.Cover, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// Convert parses one NCM file and writes its audio.
func Convert(ctx context.Context, path string, opts Options, progress Progress) (*Result, error) {
	started := time.Now()
	c, err := Parse(path)
	if err != nil {
		return nil, err
	}
	target, err := TargetFormat(c.AudioFormat, opts.Format)
	if err != nil {
		return nil, err
	}
	base, err := RenderName(c, opts.Template)
	if err != nil {
		return nil, err
	}
	outDir := opts.OutDir
	if outDir == "" {
		outDir = filepath.Dir(path)
	}
	if outDir == "~" || strings.HasPrefix(outDir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			outDir = filepath.Join(home, strings.TrimPrefix(outDir, "~/"))
		}
	}
	outDir, _ = filepath.Abs(outDir)
	ext := Extensions[target]
	desired := filepath.Join(outDir, base+"."+ext)

	result := &Result{
		Source:       path,
		SourceFormat: c.AudioFormat,
		TargetFormat: target,
		Warnings:     append([]string(nil), c.Warnings...),
	}
	dest, skipped := resolveDestination(desired, opts.OnExists)
	if skipped {
		result.Status = "skipped"
		result.Output = desired
		result.Message = "目标文件已存在，跳过"
		result.Elapsed = time.Since(started)
		return result, nil
	}
	result.Output = dest

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建输出目录：%w", err)
	}

	tmp, err := tempPath(outDir, ".ncm2mp3-*."+ext)
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	rawPath := ""
	tagged := false
	hasTags := hasTagContent(c.Meta, c.Cover)

	if target == "mp3" && c.AudioFormat != "mp3" {
		raw, err := tempPath(outDir, ".ncm2mp3-*."+Extensions[c.AudioFormat])
		if err != nil {
			return nil, err
		}
		rawPath = raw.Name()
		raw.Close()
		defer os.Remove(rawPath)
		rawFile, err := os.Create(rawPath)
		if err != nil {
			return nil, err
		}
		if err := copyDecrypted(ctx, c, rawFile, 0, func(f float64) {
			if progress != nil {
				progress(0.35 * f)
			}
		}); err != nil {
			rawFile.Close()
			return nil, err
		}
		if err := rawFile.Close(); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(0.35)
		}

		mp3Tmp, err := tempPath(outDir, ".ncm2mp3-*.mp3")
		if err != nil {
			return nil, err
		}
		mp3TmpPath := mp3Tmp.Name()
		mp3Tmp.Close()
		defer os.Remove(mp3TmpPath)
		if err := transcodeMP3(ctx, c, rawPath, mp3TmpPath, opts.Bitrate, c.Meta.DurationMS, progress); err != nil {
			return nil, err
		}
		if opts.Tag && hasTags {
			if err := WriteMP3WithTags(mp3TmpPath, tmpPath, c.Meta, c.Cover, c.CoverMIME); err != nil {
				return nil, err
			}
			tagged = true
		} else {
			_ = os.Remove(tmpPath)
			if err := os.Rename(mp3TmpPath, tmpPath); err != nil {
				return nil, err
			}
		}
	} else if target == "flac" && opts.Tag && hasTags {
		raw, err := tempPath(outDir, ".ncm2mp3-*.flac")
		if err != nil {
			return nil, err
		}
		rawPath = raw.Name()
		raw.Close()
		defer os.Remove(rawPath)
		rawFile, err := os.Create(rawPath)
		if err != nil {
			return nil, err
		}
		if err := copyDecrypted(ctx, c, rawFile, 0, progress); err != nil {
			rawFile.Close()
			return nil, err
		}
		if err := rawFile.Close(); err != nil {
			return nil, err
		}
		ok, err := WriteFlacWithTags(rawPath, tmpPath, c.Meta, c.Cover, c.CoverMIME)
		if err != nil {
			var fe *FlacTagError
			if errors.As(err, &fe) {
				if err := copyFile(rawPath, tmpPath); err != nil {
					return nil, err
				}
				result.Warnings = append(result.Warnings, "FLAC 标签写入失败，已保留原始音频："+err.Error())
			} else {
				return nil, err
			}
		} else {
			tagged = ok
		}
	} else if target == "mp3" {
		ok, err := writeMP3(ctx, c, tmpPath, opts, progress)
		if err != nil {
			return nil, err
		}
		tagged = ok
	} else {
		f, err := os.Create(tmpPath)
		if err != nil {
			return nil, err
		}
		if err := copyDecrypted(ctx, c, f, 0, progress); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}

	makeReadable(tmpPath)
	if err := os.Rename(tmpPath, dest); err != nil {
		return nil, err
	}
	if st, err := os.Stat(dest); err == nil {
		result.Size = st.Size()
	}
	result.Status = "converted"
	if target != c.AudioFormat {
		result.Message = fmt.Sprintf("%s → %s", strings.ToUpper(c.AudioFormat), strings.ToUpper(target))
	} else if tagged {
		result.Message = "已写入标题、歌手、专辑和封面"
	}

	if opts.Cover {
		coverPath, err := saveCover(c, dest, opts.OnExists)
		if err != nil {
			result.Warnings = append(result.Warnings, "封面导出失败："+err.Error())
		} else {
			result.CoverPath = coverPath
		}
	}

	if opts.Verify {
		expected := expectedMD5(c)
		if expected == "" {
			result.Warnings = append(result.Warnings, "元数据中没有可用的 mp3DocId，未执行 MD5 校验")
		} else {
			actual, err := verifyMD5(c)
			if err != nil {
				result.Warnings = append(result.Warnings, "MD5 校验失败："+err.Error())
			} else {
				ok := actual == expected
				result.Verified = &ok
				if !ok {
					result.Warnings = append(result.Warnings, fmt.Sprintf("MD5 校验不一致（期望 %s，实际 %s）", expected, actual))
				}
			}
		}
	}
	result.Elapsed = time.Since(started)
	return result, nil
}
