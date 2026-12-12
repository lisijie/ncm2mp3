package ncm

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAESFIPS197(t *testing.T) {
	key := mustHex(t, "000102030405060708090a0b0c0d0e0f")
	plain := mustHex(t, "00112233445566778899aabbccddeeff")
	want := mustHex(t, "69c4e0d86a7b0430d8cdb78070b4c55a")
	got, err := aesECBEncrypt(key, plain)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("encrypt = %x, want %x", got, want)
	}
	back, err := aesECBDecrypt(key, want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(back, plain) {
		t.Fatalf("decrypt = %x, want %x", back, plain)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const testKey = "0123456789abcdef"

func testMetadata() map[string]any {
	return map[string]any{
		"musicId":   123456,
		"musicName": "晴天",
		"artist":    [][]any{{"周杰伦", 6452}},
		"album":     "叶惠美",
		"bitrate":   320000,
		"duration":  269000,
		"format":    "mp3",
	}
}

func fakeMP3(size int) []byte {
	tagBody := make([]byte, 64)
	out := []byte("ID3\x03\x00\x00")
	out = append(out, synchsafe(len(tagBody))...)
	out = append(out, tagBody...)
	out = append(out, 0xff, 0xfb, 0x90, 0x64)
	for len(out) < size {
		out = append(out, byte(len(out)*37+11))
	}
	return out
}

func fakeFLAC(size int) []byte {
	out := []byte("fLaC")
	for len(out) < size {
		out = append(out, byte(len(out)*53+7))
	}
	return out
}

type buildOptions struct {
	meta        map[string]any
	cover       []byte
	key         string
	legacyKey   bool
	legacyCover bool
	padding     int
	noMeta      bool
}

func buildTestNCM(t *testing.T, audio []byte, opts buildOptions) []byte {
	t.Helper()
	if opts.key == "" {
		opts.key = testKey
	}
	if opts.cover == nil {
		opts.cover = []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x00, 0xff, 0xd9}
	}
	keyPlain := []byte(keyPrefix + opts.key)
	var keyField []byte
	if opts.legacyKey {
		keyField = xorBytes(keyPlain, keyXOR)
	} else {
		enc, err := aesECBEncrypt(coreKey, pkcs7Pad(keyPlain, 16))
		if err != nil {
			t.Fatal(err)
		}
		keyField = xorBytes(enc, keyXOR)
	}

	var metaField []byte
	if !opts.noMeta {
		meta := opts.meta
		if meta == nil {
			meta = testMetadata()
		}
		raw, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		enc, err := aesECBEncrypt(metaKey, pkcs7Pad(append([]byte("music:"), raw...), 16))
		if err != nil {
			t.Fatal(err)
		}
		b64 := base64.StdEncoding.EncodeToString(enc)
		metaField = xorBytes(append([]byte(metaPrefix), b64...), metaXOR)
	}

	var out bytes.Buffer
	out.WriteString(magic)
	out.Write([]byte{0x01, 0x70})
	writeU32(&out, uint32(len(keyField)))
	out.Write(keyField)
	writeU32(&out, uint32(len(metaField)))
	out.Write(metaField)
	out.Write([]byte{0xde, 0xad, 0xbe, 0xef, 0x01})
	if opts.legacyCover {
		writeU32(&out, uint32(len(opts.cover)))
		out.Write(opts.cover)
	} else {
		writeU32(&out, uint32(len(opts.cover)+opts.padding))
		writeU32(&out, uint32(len(opts.cover)))
		out.Write(opts.cover)
		out.Write(make([]byte, opts.padding))
	}
	encAudio := make([]byte, len(audio))
	newStreamCipher([]byte(opts.key)).xor(encAudio, audio, 0)
	out.Write(encAudio)
	return out.Bytes()
}

func writeU32(w *bytes.Buffer, n uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], n)
	w.Write(b[:])
}

func writeTemp(t *testing.T, data []byte, name string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseAndDecrypt(t *testing.T) {
	audio := fakeMP3(200000)
	path := writeTemp(t, buildTestNCM(t, audio, buildOptions{}), "song.ncm")
	c, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.AudioFormat != "mp3" {
		t.Fatalf("format = %s", c.AudioFormat)
	}
	if c.Meta.Title != "晴天" || c.Meta.ArtistText() != "周杰伦" || c.Meta.Album != "叶惠美" {
		t.Fatalf("metadata = %+v", c.Meta)
	}
	if c.KeyMode != "aes" {
		t.Fatalf("key mode = %s", c.KeyMode)
	}
	var out bytes.Buffer
	if _, err := c.Decrypt(&out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), audio) {
		t.Fatalf("decrypted audio differs (%d vs %d bytes)", out.Len(), len(audio))
	}
}

func TestCoverPaddingAndLegacyLayout(t *testing.T) {
	audio := fakeMP3(50000)
	for _, opts := range []buildOptions{{padding: 4096}, {legacyCover: true}, {legacyKey: true}} {
		path := writeTemp(t, buildTestNCM(t, audio, opts), "x.ncm")
		c, err := Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if _, err := c.Decrypt(&out); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out.Bytes(), audio) {
			t.Fatalf("audio differs for %+v", opts)
		}
	}
}

func TestEmptyAndPaddedCover(t *testing.T) {
	audio := fakeMP3(1000)
	for _, padding := range []int{0, 1024} {
		path := writeTemp(t, buildTestNCM(t, audio, buildOptions{cover: []byte{}, padding: padding}), "x.ncm")
		c, err := Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		if c.Cover != nil {
			t.Fatalf("cover should be empty, got %d bytes", len(c.Cover))
		}
	}
}

func TestMetaCoverPreferred(t *testing.T) {
	dir := t.TempDir()
	metaDir := filepath.Join(dir, "meta")
	if err := os.MkdirAll(metaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	metaCover := []byte{0xff, 0xd8, 0xff, 0xe0, 'm', 'e', 't', 'a', 0xff, 0xd9}
	if err := os.WriteFile(filepath.Join(metaDir, "track-123456.jpg"), metaCover, 0o644); err != nil {
		t.Fatal(err)
	}
	embedded := []byte{0xff, 0xd8, 0xff, 0xe0, 'i', 'n', 0xff, 0xd9}
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, fakeMP3(1000), buildOptions{cover: embedded}), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if c.CoverSource != "meta" || !bytes.Equal(c.Cover, metaCover) {
		t.Fatalf("cover source=%q equal=%v", c.CoverSource, bytes.Equal(c.Cover, metaCover))
	}
	if c.CoverPath != filepath.Join(metaDir, "track-123456.jpg") {
		t.Fatalf("cover path = %q", c.CoverPath)
	}
}

func TestMetaCoverInParent(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "some", "playlist")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "meta"), 0o755); err != nil {
		t.Fatal(err)
	}
	metaCover := []byte{0xff, 0xd8, 0xff, 0xe0, 'p', 'a', 'r', 'e', 'n', 't', 0xff, 0xd9}
	if err := os.WriteFile(filepath.Join(root, "meta", "track-123456.jpg"), metaCover, 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(sub, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, fakeMP3(1000), buildOptions{cover: []byte{}}), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if c.CoverSource != "meta" || !bytes.Equal(c.Cover, metaCover) {
		t.Fatalf("cover source=%q equal=%v", c.CoverSource, bytes.Equal(c.Cover, metaCover))
	}
}

func TestMetaCoverUnsafeIDIgnored(t *testing.T) {
	dir := t.TempDir()
	meta := testMetadata()
	meta["musicId"] = "../evil"
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, fakeMP3(1000), buildOptions{meta: meta}), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if c.CoverSource != "embedded" {
		t.Fatalf("cover source = %q, want embedded", c.CoverSource)
	}
}

func TestBrokenMetadataStillDecrypts(t *testing.T) {
	audio := fakeMP3(10000)
	data := buildTestNCM(t, audio, buildOptions{})
	// Corrupt one base64 byte in the metadata region.
	keyLen := binary.LittleEndian.Uint32(data[10:14])
	metaLenPos := 14 + int(keyLen)
	metaStart := metaLenPos + 4
	metaLen := binary.LittleEndian.Uint32(data[metaLenPos : metaLenPos+4])
	data[metaStart+22+int(metaLen)/2] ^= 0xff
	path := writeTemp(t, data, "x.ncm")
	c, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Meta.Title != "" || len(c.Warnings) == 0 {
		t.Fatalf("expected a metadata warning, got %+v", c.Meta)
	}
	var out bytes.Buffer
	if _, err := c.Decrypt(&out); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), audio) {
		t.Fatal("audio should still decrypt")
	}
}

func TestNotNCM(t *testing.T) {
	path := writeTemp(t, []byte("not an ncm file at all"), "x.ncm")
	if _, err := Parse(path); err == nil {
		t.Fatal("expected an error")
	}
}

func TestBuildID3(t *testing.T) {
	meta := Metadata{Title: "晴天", Artists: []string{"周杰伦"}, Album: "叶惠美"}
	tag := BuildID3(meta, nil, "")
	if !bytes.HasPrefix(tag, []byte("ID3\x03")) {
		t.Fatal("missing ID3 header")
	}
	body := tag[10 : 10+unsynchsafe(tag[6:10])]
	if !bytes.Contains(body, []byte("TIT2")) || !bytes.Contains(body, []byte("TPE1")) || !bytes.Contains(body, []byte("TALB")) {
		t.Fatalf("frames missing: %x", body)
	}
}

func TestFlacTagging(t *testing.T) {
	// A minimal FLAC: STREAMINFO + one dummy audio byte.
	streamInfo := make([]byte, 34)
	var flac bytes.Buffer
	flac.WriteString("fLaC")
	flac.Write([]byte{0x80, 0x00, 0x00, 0x22})
	flac.Write(streamInfo)
	flac.WriteByte(0xff)
	src := writeTemp(t, flac.Bytes(), "in.flac")
	dst := filepath.Join(t.TempDir(), "out.flac")
	meta := Metadata{Title: "无损", Artists: []string{"歌手"}, Album: "专辑"}
	ok, err := WriteFlacWithTags(src, dst, meta, []byte{0xff, 0xd8, 0xff, 0xd9}, "image/jpeg")
	if err != nil || !ok {
		t.Fatalf("tag flac: ok=%v err=%v", ok, err)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	blocks, _, err := readFlacMetadata(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	var sawComment, sawPicture bool
	for _, b := range blocks {
		switch b.typ {
		case flacVorbis:
			_, comments, err := parseVorbis(b.data)
			if err != nil {
				t.Fatal(err)
			}
			joined := strings.Join(comments, "\n")
			if !strings.Contains(joined, "TITLE=无损") || !strings.Contains(joined, "ARTIST=歌手") {
				t.Fatalf("comments = %v", comments)
			}
			sawComment = true
		case flacPicture:
			sawPicture = true
		}
	}
	if !sawComment || !sawPicture {
		t.Fatalf("missing blocks: comment=%v picture=%v", sawComment, sawPicture)
	}
}

func TestConvertWithoutTagsIsExact(t *testing.T) {
	audio := fakeMP3(30000)
	dir := t.TempDir()
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, audio, buildOptions{}), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	res, err := Convert(t.Context(), src, Options{OutDir: outDir, Tag: false, OnExists: "overwrite"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(res.Output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, audio) {
		t.Fatalf("output differs (%d vs %d)", len(got), len(audio))
	}
	if res.Status != "converted" {
		t.Fatalf("status = %s", res.Status)
	}
}

func TestConvertWithTagsAndVerify(t *testing.T) {
	audio := fakeMP3(30000)
	meta := testMetadata()
	sum := md5.Sum(audio)
	meta["mp3DocId"] = hex.EncodeToString(sum[:])
	dir := t.TempDir()
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, audio, buildOptions{meta: meta}), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Convert(t.Context(), src, Options{OutDir: dir, Tag: true, OnExists: "overwrite", Verify: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(res.Output)
	if err != nil {
		t.Fatal(err)
	}
	tagSize := int(id3v2Size(got, int64(len(got))))
	if tagSize == 0 || !bytes.HasPrefix(got, []byte("ID3")) {
		t.Fatal("missing new ID3 tag")
	}
	origTag := int(id3v2Size(audio, int64(len(audio))))
	if !bytes.Equal(got[tagSize:], audio[origTag:]) {
		t.Fatal("audio payload after the tag differs")
	}
	if res.Verified == nil || !*res.Verified {
		t.Fatalf("verification = %v", res.Verified)
	}
	if !strings.Contains(res.Output, "周杰伦 - 晴天.mp3") {
		t.Fatalf("output name = %s", res.Output)
	}
}

func TestCoverExport(t *testing.T) {
	dir := t.TempDir()
	cover := []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3, 0xff, 0xd9}
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, fakeMP3(1000), buildOptions{cover: cover}), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Convert(t.Context(), src, Options{OutDir: dir, Cover: true, OnExists: "overwrite"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.CoverPath == "" {
		t.Fatal("no cover path")
	}
	got, err := os.ReadFile(res.CoverPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, cover) {
		t.Fatal("exported cover differs")
	}
}

func TestTranscodeWithFFmpeg(t *testing.T) {
	ffmpeg := ffmpegPath()
	if ffmpeg == "" {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	raw := filepath.Join(dir, "in.flac")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:a", "flac", raw)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg could not make a FLAC: %v %s", err, out)
	}
	audio, err := os.ReadFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	meta := testMetadata()
	meta["format"] = "flac"
	meta["duration"] = 1000
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, audio, buildOptions{meta: meta}), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Convert(t.Context(), src, Options{OutDir: dir, Format: "mp3", Bitrate: "128k", Tag: true, OnExists: "overwrite"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(res.Output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, []byte("ID3")) {
		t.Fatalf("transcoded MP3 has no ID3 tag: %x", got[:16])
	}
	probe := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=codec_name", "-of", "csv=p=0", res.Output)
	out, err := probe.Output()
	if err != nil {
		t.Skipf("ffprobe unavailable: %v", err)
	}
	if strings.TrimSpace(string(out)) != "mp3" {
		t.Fatalf("codec = %q", out)
	}
}

func TestSkippedDestination(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "song.ncm")
	if err := os.WriteFile(src, buildTestNCM(t, fakeMP3(1000), buildOptions{}), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Convert(t.Context(), src, Options{OutDir: dir, OnExists: "skip"}, nil); err != nil {
		t.Fatal(err)
	}
	res, err := Convert(t.Context(), src, Options{OutDir: dir, OnExists: "skip"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "skipped" {
		t.Fatalf("status = %s", res.Status)
	}
}
