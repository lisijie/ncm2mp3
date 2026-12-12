// Package ncm parses and decrypts NetEase Cloud Music .ncm files.
package ncm

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	magic      = "CTENFDAM"
	keyPrefix  = "neteasecloudmusic"
	metaPrefix = "163 key(Don't modify):"
	metaPlain  = "music:"

	keyXOR  = 0x64
	metaXOR = 0x63

	maxKeyLen       = 8 * 1024
	maxMetaLen      = 256 * 1024
	maxCoverLen     = 64 * 1024 * 1024
	maxMetaCoverLen = 16 * 1024 * 1024
)

var ErrNotNCM = errors.New("不是 NCM 文件（文件头应为 CTENFDAM）")

// Metadata is the song information carried by the container.
type Metadata struct {
	Title      string
	Artists    []string
	Album      string
	AlbumID    string
	MusicID    string
	DurationMS int64
	Bitrate    int64
	Format     string
	Alias      []string
	CoverURL   string
	DocID      string // mp3DocId, the MD5 of the original audio when present
}

func (m Metadata) ArtistText() string { return strings.Join(m.Artists, ", ") }

func (m Metadata) DurationText() string {
	if m.DurationMS <= 0 {
		return ""
	}
	seconds := (m.DurationMS + 500) / 1000
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// Container is a parsed NCM file; AudioOffset points at the encrypted audio.
type Container struct {
	Path      string
	FileSize  int64
	Key       []byte
	KeyMode   string
	Meta      Metadata
	Cover     []byte
	CoverMIME string
	CoverExt  string
	// CoverSource is "meta" when the cover came from NetEase's
	// meta/track-<musicId>.jpg next to the download, "embedded" when it came
	// from the NCM container itself, and "" when there is no cover.
	CoverSource string
	CoverPath   string
	AudioOffset int64
	AudioSize   int64
	AudioFormat string
	Gap         [2]byte
	Warnings    []string
}

func readU32(r io.Reader) (uint32, error) {
	var b [4]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b[:]), nil
}

func readExact(r io.Reader, n int64, what string) ([]byte, error) {
	if n < 0 {
		return nil, fmt.Errorf("%s 长度非法", what)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, fmt.Errorf("%s 数据不完整", what)
	}
	return b, nil
}

func xorBytes(data []byte, mask byte) []byte {
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ mask
	}
	return out
}

func decodeKeyBlob(blob []byte) ([]byte, string, error) {
	if len(blob) == 0 {
		return nil, "", errors.New("密钥块为空")
	}
	xored := xorBytes(blob, keyXOR)
	if plain, err := aesECBDecrypt(coreKey, xored); err == nil {
		if unpadded, err := pkcs7Unpad(plain, 16); err == nil {
			if bytes.HasPrefix(unpadded, []byte(keyPrefix)) && len(unpadded) > len(keyPrefix) {
				return unpadded[len(keyPrefix):], "aes", nil
			}
		}
	}
	// Early clients stored "neteasecloudmusic" + key without AES.
	if bytes.HasPrefix(xored, []byte(keyPrefix)) && len(xored) > len(keyPrefix) {
		return xored[len(keyPrefix):], "legacy", nil
	}
	return nil, "", errors.New("无法解出音频密钥：不是有效的 NCM，或属于未知的新版加密格式")
}

func decodeBase64(data []byte) ([]byte, error) {
	s := strings.TrimSpace(string(data))
	if out, err := base64.StdEncoding.DecodeString(s); err == nil {
		return out, nil
	}
	s += strings.Repeat("=", (4-len(s)%4)%4)
	return base64.StdEncoding.DecodeString(s)
}

func parseMetadata(blob []byte) (Metadata, error) {
	xored := xorBytes(blob, metaXOR)
	if !bytes.HasPrefix(xored, []byte(metaPrefix)) {
		return Metadata{}, errors.New("元数据前缀不匹配")
	}
	cipherText, err := decodeBase64(xored[len(metaPrefix):])
	if err != nil {
		return Metadata{}, fmt.Errorf("元数据 Base64 解码失败：%w", err)
	}
	plain, err := aesECBDecrypt(metaKey, cipherText)
	if err != nil {
		return Metadata{}, fmt.Errorf("元数据 AES 解密失败：%w", err)
	}
	plain, err = pkcs7Unpad(plain, 16)
	if err != nil {
		return Metadata{}, fmt.Errorf("元数据填充非法：%w", err)
	}
	if !bytes.HasPrefix(plain, []byte(metaPlain)) {
		return Metadata{}, errors.New("元数据明文前缀不匹配")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(plain[len(metaPlain):], &raw); err != nil {
		return Metadata{}, fmt.Errorf("元数据 JSON 解析失败：%w", err)
	}
	return metadataFromRaw(raw), nil
}

func jsonString(raw map[string]json.RawMessage, key string) string {
	v, ok := raw[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}
	var n json.Number
	if err := json.Unmarshal(v, &n); err == nil {
		return n.String()
	}
	return ""
}

func jsonInt(raw map[string]json.RawMessage, key string) int64 {
	v, ok := raw[key]
	if !ok {
		return 0
	}
	var n int64
	if err := json.Unmarshal(v, &n); err == nil {
		return n
	}
	var f float64
	if err := json.Unmarshal(v, &f); err == nil {
		return int64(f)
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		n, _ = strconv.ParseInt(s, 10, 64)
		return n
	}
	return 0
}

func jsonStrings(raw map[string]json.RawMessage, key string) []string {
	v, ok := raw[key]
	if !ok {
		return nil
	}
	var list []string
	if err := json.Unmarshal(v, &list); err == nil {
		return list
	}
	var one string
	if err := json.Unmarshal(v, &one); err == nil && one != "" {
		return []string{one}
	}
	return nil
}

func metadataFromRaw(raw map[string]json.RawMessage) Metadata {
	m := Metadata{
		Title:      strings.TrimSpace(jsonString(raw, "musicName")),
		Album:      strings.TrimSpace(jsonString(raw, "album")),
		AlbumID:    jsonString(raw, "albumId"),
		MusicID:    jsonString(raw, "musicId"),
		DurationMS: jsonInt(raw, "duration"),
		Bitrate:    jsonInt(raw, "bitrate"),
		Format:     strings.ToLower(strings.TrimSpace(jsonString(raw, "format"))),
		Alias:      jsonStrings(raw, "alias"),
		CoverURL:   jsonString(raw, "albumPic"),
		DocID:      strings.ToLower(jsonString(raw, "mp3DocId")),
	}
	if artistRaw, ok := raw["artist"]; ok {
		var items []json.RawMessage
		if json.Unmarshal(artistRaw, &items) == nil {
			for _, item := range items {
				var pair []json.RawMessage
				if json.Unmarshal(item, &pair) == nil && len(pair) > 0 {
					var name string
					if json.Unmarshal(pair[0], &name) == nil && name != "" {
						m.Artists = append(m.Artists, name)
					}
					continue
				}
				var name string
				if json.Unmarshal(item, &name) == nil && name != "" {
					m.Artists = append(m.Artists, name)
				}
			}
		}
	}
	return m
}

func coverMIME(data []byte) (mime, ext string) {
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg", "jpg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png", "png"
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif", "gif"
	case bytes.HasPrefix(data, []byte("BM")):
		return "image/bmp", "bmp"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp", "webp"
	}
	return "application/octet-stream", "bin"
}

// SniffFormat looks at the decrypted audio header.
func SniffFormat(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "flac"
	case bytes.HasPrefix(head, []byte("ID3")):
		return "mp3"
	case bytes.HasPrefix(head, []byte("OggS")):
		return "ogg"
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		return "m4a"
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		return "wav"
	case len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0:
		return "mp3"
	}
	return ""
}

func parseCover(f *os.File, fileSize int64, warnings *[]string) (cover []byte, mime, ext string, audioOffset int64, err error) {
	if _, err = f.Seek(5, io.SeekCurrent); err != nil { // crc32 + version
		return
	}
	pos, _ := f.Seek(0, io.SeekCurrent)
	if pos+8 > fileSize {
		err = errors.New("封面长度字段缺失（文件被截断）")
		return
	}
	var frameLen, imageLen uint32
	if frameLen, err = readU32(f); err != nil {
		return
	}
	if imageLen, err = readU32(f); err != nil {
		return
	}
	remaining := fileSize - mustTell(f)

	modern := int64(frameLen) <= maxCoverLen && int64(imageLen) <= maxCoverLen &&
		int64(imageLen) <= remaining && frameLen >= imageLen && int64(frameLen) <= remaining
	imageOK := int64(imageLen) <= maxCoverLen && int64(imageLen) <= remaining
	frameOK := int64(frameLen) <= maxCoverLen && int64(frameLen) <= remaining
	legacy := false
	switch {
	case modern:
	case imageOK && imageLen > 0 && (!frameOK || imageLen > frameLen):
		// The frame length is broken (0, past EOF, or shorter than the image):
		// the image is not padded.
		*warnings = append(*warnings, "封面帧长度异常，已按无填充处理")
		frameLen = imageLen
	default:
		if _, err = f.Seek(pos, io.SeekStart); err != nil {
			return
		}
		if imageLen, err = readU32(f); err != nil {
			return
		}
		remaining = fileSize - mustTell(f)
		if int64(imageLen) > maxCoverLen || int64(imageLen) > remaining {
			err = errors.New("封面长度非法，无法定位音频数据")
			return
		}
		frameLen = imageLen
		legacy = true
	}

	if imageLen > 0 {
		if cover, err = readExact(f, int64(imageLen), "封面图片"); err != nil {
			return
		}
	}
	padding := int64(frameLen) - int64(imageLen)
	if padding > 0 {
		if padding > fileSize-mustTell(f) {
			err = errors.New("封面填充长度越界")
			return
		}
		if _, err = f.Seek(padding, io.SeekCurrent); err != nil {
			return
		}
	}
	if legacy {
		*warnings = append(*warnings, "检测到旧版封面布局（无填充字段），已按兼容模式解析")
	}
	if len(cover) > 0 {
		mime, ext = coverMIME(cover)
	}
	audioOffset = mustTell(f)
	if audioOffset >= fileSize {
		err = errors.New("文件没有音频数据")
	}
	return
}

func mustTell(f *os.File) int64 {
	pos, _ := f.Seek(0, io.SeekCurrent)
	return pos
}

// findMetaCover looks for the cover NetEase downloads beside the song:
// <music dir>/meta/track-<musicId>.jpg. The musicId is globally unique, so
// looking a few parent directories up is safe and handles downloads grouped
// into folders under one library root.
func findMetaCover(ncmPath, musicID string) (cover []byte, mime, ext, path string, ok bool) {
	if !isNumericID(musicID) {
		return nil, "", "", "", false
	}
	dir := filepath.Dir(ncmPath)
	for depth := 0; depth < 4; depth++ {
		for _, metaName := range []string{"meta", "Meta"} {
			base := filepath.Join(dir, metaName)
			for _, suffix := range []string{".jpg", ".jpeg", ".png", ".webp"} {
				candidate := filepath.Join(base, "track-"+musicID+suffix)
				st, err := os.Stat(candidate)
				if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxMetaCoverLen {
					continue
				}
				data, err := os.ReadFile(candidate)
				if err != nil {
					continue
				}
				m, e := coverMIME(data)
				if m == "application/octet-stream" {
					continue
				}
				return data, m, e, candidate, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return nil, "", "", "", false
}

func isNumericID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Parse reads the container header, metadata and cover without decrypting the
// whole audio.
func Parse(path string) (*Container, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取文件：%w", err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("无法读取文件信息：%w", err)
	}
	fileSize := st.Size()
	if fileSize < 10 {
		return nil, ErrNotNCM
	}

	var magicBuf [8]byte
	if _, err := io.ReadFull(f, magicBuf[:]); err != nil {
		return nil, fmt.Errorf("读取文件头失败：%w", err)
	}
	if string(magicBuf[:]) != magic {
		return nil, ErrNotNCM
	}
	var gap [2]byte
	if _, err := io.ReadFull(f, gap[:]); err != nil {
		return nil, fmt.Errorf("读取文件头失败：%w", err)
	}

	keyLen, err := readU32(f)
	if err != nil {
		return nil, fmt.Errorf("密钥长度缺失：%w", err)
	}
	if keyLen == 0 || int64(keyLen) > maxKeyLen {
		return nil, fmt.Errorf("密钥长度非法：%d", keyLen)
	}
	keyBlob, err := readExact(f, int64(keyLen), "密钥块")
	if err != nil {
		return nil, err
	}
	key, mode, err := decodeKeyBlob(keyBlob)
	if err != nil {
		return nil, err
	}

	metaLen, err := readU32(f)
	if err != nil {
		return nil, fmt.Errorf("元数据长度缺失：%w", err)
	}
	if int64(metaLen) > maxMetaLen {
		return nil, fmt.Errorf("元数据长度非法：%d", metaLen)
	}
	if int64(metaLen) > 0 && mustTell(f)+int64(metaLen) > fileSize {
		return nil, errors.New("元数据被截断")
	}

	var meta Metadata
	var warnings []string
	var metaCoverPath string
	if metaLen > 0 {
		metaBlob, err := readExact(f, int64(metaLen), "元数据")
		if err != nil {
			return nil, err
		}
		parsed, err := parseMetadata(metaBlob)
		if err != nil {
			warnings = append(warnings, "元数据无法解析，将使用文件名："+err.Error())
		} else {
			meta = parsed
		}
	}

	cover, coverM, coverE, audioOffset, err := parseCover(f, fileSize, &warnings)
	if err != nil {
		return nil, err
	}
	coverSource := ""
	if len(cover) > 0 {
		coverSource = "embedded"
	}
	if meta.MusicID != "" {
		if mc, mm, me, mp, ok := findMetaCover(path, meta.MusicID); ok {
			cover, coverM, coverE = mc, mm, me
			coverSource = "meta"
			metaCoverPath = mp
		}
	}
	audioSize := fileSize - audioOffset
	if audioSize <= 0 {
		return nil, errors.New("音频数据为空")
	}

	c := &Container{
		Path:        path,
		FileSize:    fileSize,
		Key:         key,
		KeyMode:     mode,
		Meta:        meta,
		Cover:       cover,
		CoverMIME:   coverM,
		CoverExt:    coverE,
		CoverSource: coverSource,
		CoverPath:   metaCoverPath,
		AudioOffset: audioOffset,
		AudioSize:   audioSize,
		Gap:         gap,
		Warnings:    warnings,
	}

	r, err := c.OpenAudio()
	if err != nil {
		return nil, err
	}
	head := make([]byte, 64)
	n, _ := io.ReadFull(r, head)
	r.Close()
	c.AudioFormat = SniffFormat(head[:n])
	if c.AudioFormat == "" && meta.Format != "" {
		c.AudioFormat = meta.Format
		warnings = append(warnings, fmt.Sprintf("音频头无法识别，按元数据声明的 %s 处理", meta.Format))
		c.Warnings = warnings
	}
	if c.AudioFormat == "" {
		return nil, errors.New("无法识别音频格式（文件可能损坏）")
	}
	if meta.Format != "" && meta.Format != c.AudioFormat {
		c.Warnings = append(c.Warnings, fmt.Sprintf("元数据声明 %s，实际音频头为 %s，以实际为准", meta.Format, c.AudioFormat))
	}
	return c, nil
}
