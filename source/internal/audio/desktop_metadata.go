//go:build windows || (linux && !android)

package audio

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// DesktopMetadata reads only bounded headers and text. ReadAt keeps the
// caller's file position unchanged, even when a tag contains large artwork.
func DesktopMetadata(f *os.File, size int64) (title, artist string, durationMS int64) {
	var h [10]byte
	if f == nil || size < int64(len(h)) || size > MaxTrackBytes {
		return
	}
	if _, err := f.ReadAt(h[:], 0); err != nil {
		return
	}
	if string(h[:4]) == "fLaC" {
		return flacTags(f, size)
	}
	var start int64
	if string(h[:3]) == "ID3" {
		n := syncSafe(h[6:])
		if n < 0 || n > size-10 {
			return
		}
		start = 10 + n
		if h[3] == 4 && h[5]&0x10 != 0 {
			start += 10
		}
		title, artist = id3Tags(f, h[3], h[5], 10+n)
	}
	if size-start >= 128 {
		if _, err := f.ReadAt(h[:3], size-128); err == nil && string(h[:3]) == "TAG" {
			size -= 128
		}
	}
	durationMS = mp3Duration(f, start, size-start)
	if durationMS == 0 {
		return "", "", 0
	}
	return
}

const maxTagText = 1024
const maxTagFields = 96

func syncSafe(b []byte) int64 {
	if (b[0]|b[1]|b[2]|b[3])&0x80 != 0 {
		return -1
	}
	return int64(b[0])<<21 | int64(b[1])<<14 | int64(b[2])<<7 | int64(b[3])
}

func id3Tags(f *os.File, version, flags byte, end int64) (title, artist string) {
	if version < 2 || version > 4 || flags&0x80 != 0 {
		return
	}
	var h [10]byte
	var text [maxTagText]byte
	pos, header := int64(10), int64(10)
	if version == 2 {
		header = 6
	}
	if flags&0x40 != 0 {
		if version == 2 || end-pos < 4 {
			return
		}
		if _, err := f.ReadAt(h[:4], pos); err != nil {
			return
		}
		n := 4 + int64(binary.BigEndian.Uint32(h[:4]))
		if version == 4 {
			n = syncSafe(h[:4])
		}
		if n < 4 {
			return
		}
		pos += n
	}
	for i := 0; i < maxTagFields && end-pos >= header && (title == "" || artist == ""); i++ {
		if _, err := f.ReadAt(h[:header], pos); err != nil || h[0] == 0 {
			break
		}
		pos += header
		id := string(h[:4])
		n := int64(binary.BigEndian.Uint32(h[4:8]))
		switch version {
		case 2:
			id = string(h[:3])
			n = int64(binary.BigEndian.Uint32(h[2:6]) & 0xffffff)
		case 4:
			n = syncSafe(h[4:8])
		}
		if n <= 0 || n > end-pos {
			break
		}
		wantTitle := (id == "TIT2" || id == "TT2") && title == ""
		wantArtist := (id == "TPE1" || id == "TP1") && artist == ""
		if (wantTitle || wantArtist) && n <= maxTagText && h[9] == 0 {
			if _, err := f.ReadAt(text[:n], pos); err != nil {
				break
			}
			if wantTitle {
				title = id3Text(text[:n])
			} else {
				artist = id3Text(text[:n])
			}
		}
		pos += n
	}
	return
}

func id3Text(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	data := b[1:]
	switch b[0] {
	case 0, 3: // ISO-8859-1 or UTF-8
		if i := bytes.IndexByte(data, 0); i >= 0 {
			data = data[:i]
		}
		if b[0] == 3 {
			if !utf8.Valid(data) {
				return ""
			}
			return strings.TrimSpace(string(data))
		}
		runes := make([]rune, len(data))
		for i, c := range data {
			runes[i] = rune(c)
		}
		return strings.TrimSpace(string(runes))
	case 1, 2: // UTF-16 with BOM or UTF-16BE
		if len(data)%2 != 0 {
			return ""
		}
		var order binary.ByteOrder = binary.BigEndian
		if b[0] == 1 {
			switch binary.BigEndian.Uint16(data) {
			case 0xfffe:
				order = binary.LittleEndian
			case 0xfeff:
			default:
				return ""
			}
			data = data[2:]
		}
		words := make([]uint16, 0, len(data)/2)
		for len(data) > 0 {
			v := order.Uint16(data)
			if v == 0 {
				break
			}
			words = append(words, v)
			data = data[2:]
		}
		return strings.TrimSpace(string(utf16.Decode(words)))
	}
	return ""
}

func mp3Duration(f *os.File, start, size int64) int64 {
	var h [50]byte
	if size < 4 {
		return 0
	}
	if _, err := f.ReadAt(h[:min(size, 50)], start); err != nil {
		return 0
	}
	version, rate := h[1]>>3&3, h[2]>>2&3
	if h[0] != 0xff || h[1]&0xe6 != 0xe2 || version == 1 || rate == 3 || h[3]&3 == 2 {
		return 0
	}
	hz := [...]int64{44100, 48000, 32000}[rate]
	kbps := [16]int64{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[h[2]>>4]
	samples, side, monoSide := int64(1152), 32, 17
	if version != 3 {
		kbps = [16]int64{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[h[2]>>4]
		samples, side, monoSide = 576, 17, 9
		hz /= 2
		if version == 0 {
			hz /= 2
		}
	}
	if h[3]>>6 == 3 {
		side = monoSide
	}
	frameSize := samples*125*kbps/hz + int64(h[2]>>1&1)
	if kbps == 0 || size < frameSize {
		return 0
	}
	// Xing/Info follows the side information. Some encoders count the CRC.
	pos := 4 + side
	if h[1]&1 == 0 && h[pos] != 'X' && h[pos] != 'I' {
		pos += 2
	}
	if int64(pos+12) <= frameSize && (string(h[pos:pos+4]) == "Xing" || string(h[pos:pos+4]) == "Info") && h[pos+7]&1 != 0 {
		frames := int64(binary.BigEndian.Uint32(h[pos+8:]))
		if frames == 0 || frames > size/24 {
			return 0
		}
		return frames * samples * 1000 / hz
	}
	return size * 8 / kbps
}

func flacTags(f *os.File, size int64) (title, artist string, durationMS int64) {
	// FLAC's mandatory STREAMINFO packs a 20-bit rate and 36-bit sample count.
	var h [38]byte
	if size < 42 {
		return
	}
	if _, err := f.ReadAt(h[:], 4); err != nil || binary.BigEndian.Uint32(h[:4])&0x7fffffff != 34 {
		return
	}
	info := binary.BigEndian.Uint64(h[14:22])
	rate := info >> 44
	if rate == 0 || rate > 655350 {
		return
	}
	durationMS = int64((info & 0xfffffffff) * 1000 / rate)
	pos := int64(42)
	for i := 0; i < maxTagFields && h[0]&0x80 == 0 && size-pos >= 4; i++ {
		if _, err := f.ReadAt(h[:4], pos); err != nil {
			break
		}
		pos += 4
		n := int64(binary.BigEndian.Uint32(h[:4]) & 0xffffff)
		if n > size-pos {
			break
		}
		if h[0]&0x7f == 4 {
			title, artist = vorbisTags(f, pos, pos+n)
			break
		}
		pos += n
	}
	return
}

func vorbisTags(f *os.File, pos, end int64) (title, artist string) {
	var text [maxTagText]byte
	next := func() int64 {
		if end-pos < 4 {
			return -1
		}
		if _, err := f.ReadAt(text[:4], pos); err != nil {
			return -1
		}
		pos += 4
		return int64(binary.LittleEndian.Uint32(text[:4]))
	}
	vendor := next()
	if vendor < 0 || vendor > end-pos {
		return
	}
	pos += vendor
	for left := min(next(), maxTagFields); left > 0 && (title == "" || artist == ""); left-- {
		n := next()
		if n < 0 || n > end-pos {
			break
		}
		if n <= maxTagText {
			if _, err := f.ReadAt(text[:n], pos); err != nil {
				break
			}
			key, value, ok := bytes.Cut(text[:n], []byte("="))
			if ok && utf8.Valid(value) && bytes.IndexByte(value, 0) < 0 {
				if title == "" && bytes.EqualFold(key, []byte("title")) {
					title = strings.TrimSpace(string(value))
				}
				if artist == "" && bytes.EqualFold(key, []byte("artist")) {
					artist = strings.TrimSpace(string(value))
				}
			}
		}
		pos += n
	}
	return
}
