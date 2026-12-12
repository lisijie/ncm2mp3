package ncm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"unicode/utf16"
)

func synchsafe(n int) []byte {
	return []byte{
		byte((n >> 21) & 0x7f),
		byte((n >> 14) & 0x7f),
		byte((n >> 7) & 0x7f),
		byte(n & 0x7f),
	}
}

func unsynchsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

func id3Frame(id, payload []byte) []byte {
	out := make([]byte, 0, 10+len(payload))
	out = append(out, id...)
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(payload)))
	out = append(out, size[:]...)
	out = append(out, 0, 0)
	out = append(out, payload...)
	return out
}

func id3TextFrame(id, text string) []byte {
	payload := []byte{1, 0xff, 0xfe} // UTF-16 with BOM
	for _, unit := range utf16.Encode([]rune(text)) {
		payload = append(payload, byte(unit), byte(unit>>8))
	}
	payload = append(payload, 0, 0)
	return id3Frame([]byte(id), payload)
}

func id3APICFrame(cover []byte, mime string) []byte {
	if mime == "" {
		mime = "image/jpeg"
	}
	payload := make([]byte, 0, 4+len(mime)+len(cover))
	payload = append(payload, 0) // ISO-8859-1
	payload = append(payload, mime...)
	payload = append(payload, 0, 3, 0) // terminator, front cover, empty description
	payload = append(payload, cover...)
	return id3Frame([]byte("APIC"), payload)
}

// BuildID3 builds an ID3v2.3 tag, or nil when there is nothing to write.
func BuildID3(meta Metadata, cover []byte, coverMIME string) []byte {
	var frames [][]byte
	if meta.Title != "" {
		frames = append(frames, id3TextFrame("TIT2", meta.Title))
	}
	if artists := meta.ArtistText(); artists != "" {
		frames = append(frames, id3TextFrame("TPE1", artists))
	}
	if meta.Album != "" {
		frames = append(frames, id3TextFrame("TALB", meta.Album))
	}
	if len(cover) > 0 {
		frames = append(frames, id3APICFrame(cover, coverMIME))
	}
	if len(frames) == 0 {
		return nil
	}
	body := bytes.Join(frames, nil)
	out := []byte("ID3\x03\x00\x00")
	out = append(out, synchsafe(len(body))...)
	out = append(out, body...)
	return out
}

func id3v2Size(header []byte, fileSize int64) int64 {
	if len(header) < 10 || string(header[:3]) != "ID3" || header[3] == 0xff || header[4] == 0xff {
		return 0
	}
	for _, b := range header[6:10] {
		if b&0x80 != 0 {
			return 0
		}
	}
	total := int64(10 + unsynchsafe(header[6:10]))
	if header[5]&0x10 != 0 { // v2.4 footer
		total += 10
	}
	if total <= 10 || total > fileSize {
		return 0
	}
	return total
}

func leadingTagSize(f *os.File, fileSize int64) (int64, error) {
	var skip int64
	for {
		if _, err := f.Seek(skip, io.SeekStart); err != nil {
			return 0, err
		}
		var header [10]byte
		n, err := io.ReadFull(f, header[:])
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return 0, err
		}
		if n < 10 {
			return skip, nil
		}
		size := id3v2Size(header[:], fileSize-skip)
		if size == 0 {
			return skip, nil
		}
		skip += size
	}
}

// WriteMP3WithTags copies src to dst, replacing any leading ID3v2 tag with a
// tag made from meta and cover.
func WriteMP3WithTags(src, dst string, meta Metadata, cover []byte, coverMIME string) error {
	tag := BuildID3(meta, cover, coverMIME)
	if len(tag) == 0 {
		return copyFile(src, dst)
	}
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	skip, err := leadingTagSize(in, st.Size())
	if err != nil {
		return err
	}
	if _, err := in.Seek(skip, io.SeekStart); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := out.Write(tag); err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("写入 MP3 失败：%w", err)
	}
	return out.Close()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
