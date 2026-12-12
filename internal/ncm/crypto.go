package ncm

import (
	"crypto/aes"
	"errors"
)

var (
	coreKey = []byte("hzHRAmso5kInbaxW")
	metaKey = []byte("#14ljk_!\\]&0U<'(")
)

// aesECBDecrypt decrypts data in place-free 16-byte blocks. The NCM key and
// metadata blobs are tiny, so a straightforward block loop is plenty.
func aesECBDecrypt(key, data []byte) ([]byte, error) {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("AES 密文长度不是 16 的倍数")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += aes.BlockSize {
		block.Decrypt(out[i:i+aes.BlockSize], data[i:i+aes.BlockSize])
	}
	return out, nil
}

func aesECBEncrypt(key, data []byte) ([]byte, error) {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("AES 明文长度不是 16 的倍数")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], data[i:i+aes.BlockSize])
	}
	return out, nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	n := blockSize - len(data)%blockSize
	out := make([]byte, len(data)+n)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(n)
	}
	return out
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("PKCS#7 数据长度非法")
	}
	n := int(data[len(data)-1])
	if n < 1 || n > blockSize || n > len(data) {
		return nil, errors.New("PKCS#7 填充非法")
	}
	for _, b := range data[len(data)-n:] {
		if int(b) != n {
			return nil, errors.New("PKCS#7 填充非法")
		}
	}
	return data[:len(data)-n], nil
}

// streamCipher is NCM's RC4-like cipher. Its key stream has a period of 256
// bytes and depends only on the position within the encrypted audio.
type streamCipher struct {
	ks [256]byte
}

func newStreamCipher(key []byte) *streamCipher {
	if len(key) == 0 {
		return nil
	}
	var s [256]byte
	for i := range s {
		s[i] = byte(i)
	}
	j := 0
	for i := 0; i < 256; i++ {
		j = (j + int(s[i]) + int(key[i%len(key)])) & 0xff
		s[i], s[j] = s[j], s[i]
	}
	c := &streamCipher{}
	for p := 0; p < 256; p++ {
		i := (p + 1) & 0xff
		j := (int(s[i]) + i) & 0xff
		c.ks[p] = s[(int(s[i])+int(s[j]))&0xff]
	}
	return c
}

func (c *streamCipher) xor(dst, src []byte, offset int64) {
	if c == nil {
		copy(dst, src)
		return
	}
	pos := int(offset & 0xff)
	for i := range src {
		dst[i] = src[i] ^ c.ks[pos]
		pos++
		if pos == 256 {
			pos = 0
		}
	}
}
