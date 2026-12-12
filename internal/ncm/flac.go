package ncm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
)

// FlacTagError means the source is not a FLAC stream this package can tag
// safely; callers should copy it untouched.
type FlacTagError struct{ msg string }

func (e *FlacTagError) Error() string { return e.msg }

func flacErr(format string, args ...any) error {
	return &FlacTagError{msg: fmt.Sprintf(format, args...)}
}

type flacBlock struct {
	typ  byte
	data []byte
}

const (
	flacStreamInfo = 0
	flacVorbis     = 4
	flacPicture    = 6
)

func readFlacMetadata(f *os.File) ([]flacBlock, int64, error) {
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return nil, 0, flacErr("不是 FLAC 数据")
	}
	var blocks []flacBlock
	for {
		var header [4]byte
		if _, err := io.ReadFull(f, header[:]); err != nil {
			return nil, 0, flacErr("FLAC 元数据块头被截断")
		}
		last := header[0]&0x80 != 0
		typ := header[0] & 0x7f
		length := int(header[1])<<16 | int(header[2])<<8 | int(header[3])
		data := make([]byte, length)
		if _, err := io.ReadFull(f, data); err != nil {
			return nil, 0, flacErr("FLAC 元数据块被截断")
		}
		blocks = append(blocks, flacBlock{typ: typ, data: data})
		if last {
			break
		}
	}
	if len(blocks) == 0 || blocks[0].typ != flacStreamInfo {
		return nil, 0, flacErr("FLAC 缺少 STREAMINFO")
	}
	pos, err := f.Seek(0, io.SeekCurrent)
	return blocks, pos, err
}

func parseVorbis(data []byte) (vendor []byte, comments []string, err error) {
	pos := 0
	u32 := func() (int, error) {
		if pos+4 > len(data) {
			return 0, flacErr("Vorbis Comment 被截断")
		}
		n := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		pos += 4
		return n, nil
	}
	n, err := u32()
	if err != nil {
		return nil, nil, err
	}
	if pos+n > len(data) {
		return nil, nil, flacErr("Vorbis Comment vendor 被截断")
	}
	vendor = data[pos : pos+n]
	pos += n
	count, err := u32()
	if err != nil {
		return nil, nil, err
	}
	for i := 0; i < count; i++ {
		n, err := u32()
		if err != nil {
			return nil, nil, err
		}
		if pos+n > len(data) {
			return nil, nil, flacErr("Vorbis Comment 条目被截断")
		}
		comments = append(comments, string(data[pos:pos+n]))
		pos += n
	}
	return vendor, comments, nil
}

func buildVorbis(vendor []byte, comments []string) []byte {
	if len(vendor) == 0 {
		vendor = []byte("ncm2mp3")
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, uint32(len(vendor)))
	out.Write(vendor)
	binary.Write(&out, binary.LittleEndian, uint32(len(comments)))
	for _, comment := range comments {
		binary.Write(&out, binary.LittleEndian, uint32(len(comment)))
		out.WriteString(comment)
	}
	return out.Bytes()
}

func buildFlacPicture(cover []byte, mime string) []byte {
	if mime == "" {
		mime = "image/jpeg"
	}
	var out bytes.Buffer
	binary.Write(&out, binary.BigEndian, uint32(3)) // front cover
	binary.Write(&out, binary.BigEndian, uint32(len(mime)))
	out.WriteString(mime)
	binary.Write(&out, binary.BigEndian, uint32(0)) // description
	for i := 0; i < 4; i++ {                        // width, height, depth, colors
		binary.Write(&out, binary.BigEndian, uint32(0))
	}
	binary.Write(&out, binary.BigEndian, uint32(len(cover)))
	out.Write(cover)
	return out.Bytes()
}

func flacHeader(typ byte, length int, last bool) ([]byte, error) {
	if length > 0xffffff {
		return nil, flacErr("单个 FLAC 元数据块过大")
	}
	h := []byte{typ, byte(length >> 16), byte(length >> 8), byte(length)}
	if last {
		h[0] |= 0x80
	}
	return h, nil
}

func hasTagContent(meta Metadata, cover []byte) bool {
	return meta.Title != "" || meta.ArtistText() != "" || meta.Album != "" || len(cover) > 0
}

// WriteFlacWithTags copies src to dst, merging title/artist/album and the
// cover into FLAC's Vorbis Comment and PICTURE blocks. Audio frames are
// copied unchanged. It returns false when there was nothing to write.
func WriteFlacWithTags(src, dst string, meta Metadata, cover []byte, coverMIME string) (bool, error) {
	if !hasTagContent(meta, cover) {
		return false, copyFile(src, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	blocks, audioOffset, err := readFlacMetadata(in)
	in.Close()
	if err != nil {
		return false, err
	}

	var vendor []byte
	var existing []string
	var kept []flacBlock
	for _, b := range blocks {
		switch b.typ {
		case flacVorbis:
			v, comments, err := parseVorbis(b.data)
			if err != nil {
				return false, err
			}
			if len(v) > 0 {
				vendor = v
			}
			existing = append(existing, comments...)
		case flacPicture:
			if len(cover) > 0 && len(b.data) >= 4 && binary.BigEndian.Uint32(b.data[:4]) == 3 {
				continue
			}
			kept = append(kept, b)
		default:
			kept = append(kept, b)
		}
	}

	var comments []string
	if meta.Title != "" {
		comments = append(comments, "TITLE="+meta.Title)
	}
	for _, artist := range meta.Artists {
		if artist != "" {
			comments = append(comments, "ARTIST="+artist)
		}
	}
	if meta.Album != "" {
		comments = append(comments, "ALBUM="+meta.Album)
	}
	for _, comment := range existing {
		key := comment
		if i := strings.IndexByte(key, '='); i >= 0 {
			key = key[:i]
		}
		switch strings.ToUpper(strings.TrimSpace(key)) {
		case "TITLE", "ARTIST", "ALBUM":
			continue
		}
		comments = append(comments, comment)
	}
	kept = append(kept, flacBlock{typ: flacVorbis, data: buildVorbis(vendor, comments)})
	if len(cover) > 0 {
		kept = append(kept, flacBlock{typ: flacPicture, data: buildFlacPicture(cover, coverMIME)})
	}

	out, err := os.Create(dst)
	if err != nil {
		return false, err
	}
	ok := false
	defer func() {
		if !ok {
			out.Close()
		}
	}()
	if _, err := out.Write([]byte("fLaC")); err != nil {
		return false, err
	}
	for i, b := range kept {
		header, err := flacHeader(b.typ, len(b.data), i == len(kept)-1)
		if err != nil {
			return false, err
		}
		if _, err := out.Write(header); err != nil {
			return false, err
		}
		if _, err := out.Write(b.data); err != nil {
			return false, err
		}
	}
	in, err = os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	if _, err := in.Seek(audioOffset, io.SeekStart); err != nil {
		return false, err
	}
	if _, err := io.Copy(out, in); err != nil {
		return false, fmt.Errorf("复制 FLAC 音频失败：%w", err)
	}
	if err := out.Close(); err != nil {
		return false, err
	}
	ok = true
	return true, nil
}
