package ncm

import (
	"fmt"
	"io"
	"os"
)

// AudioReader streams decrypted audio. Offset is the position within the
// decrypted audio stream, which the cipher needs.
type AudioReader struct {
	container *Container
	f         *os.File
	cipher    *streamCipher
	offset    int64
	remaining int64
}

// OpenAudio opens the encrypted audio for reading.
func (c *Container) OpenAudio() (*AudioReader, error) {
	f, err := os.Open(c.Path)
	if err != nil {
		return nil, fmt.Errorf("无法打开音频数据：%w", err)
	}
	if _, err := f.Seek(c.AudioOffset, io.SeekStart); err != nil {
		f.Close()
		return nil, fmt.Errorf("无法定位音频数据：%w", err)
	}
	return &AudioReader{
		container: c,
		f:         f,
		cipher:    newStreamCipher(c.Key),
		remaining: c.AudioSize,
	}, nil
}

func (r *AudioReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.f.Read(p)
	if n > 0 {
		r.cipher.xor(p[:n], p[:n], r.offset)
		r.offset += int64(n)
		r.remaining -= int64(n)
	}
	if err == io.EOF && r.remaining > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Skip jumps ahead in the decrypted stream without decrypting the bytes. It
// is used to drop an existing ID3v2 tag before prepending a new one.
func (r *AudioReader) Skip(n int64) error {
	if n < 0 || n > r.remaining {
		return fmt.Errorf("跳过长度非法：%d", n)
	}
	next := r.offset + n
	if _, err := r.f.Seek(r.container.AudioOffset+next, io.SeekStart); err != nil {
		return err
	}
	r.offset = next
	r.remaining -= n
	return nil
}

// Offset is the current position in the decrypted audio stream.
func (r *AudioReader) Offset() int64 { return r.offset }

func (r *AudioReader) Close() error { return r.f.Close() }

// Decrypt copies the whole decrypted audio to w.
func (c *Container) Decrypt(w io.Writer) (int64, error) {
	r, err := c.OpenAudio()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return io.Copy(w, r)
}
