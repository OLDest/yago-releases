//go:build windows || (linux && !android)

package audio

import (
	"encoding/binary"
	"io"
	"os"
	"testing"
)

func metadataFile(t *testing.T, size int64, parts map[int64][]byte) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "headers")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	for pos, data := range parts {
		if _, err := f.WriteAt(data, pos); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestDesktopMetadataMP3SkipsArtAndFooter(t *testing.T) {
	// ID3v2.4: sparse 8 MiB APIC body, UTF-8 title, UTF-16LE artist, footer.
	const art = 8 << 20
	const start = 10 + 10 + art + 10 + 5 + 10 + 7 + 10
	const size = start + 16000 + 128
	f := metadataFile(t, size, map[int64][]byte{
		0:          []byte("ID3\x04\x00\x10\x04\x00\x00\x2aAPIC\x04\x00\x00\x00\x00\x00"),
		20 + art:   []byte("TIT2\x00\x00\x00\x05\x00\x00\x03ТяTPE1\x00\x00\x00\x07\x00\x00\x01\xff\xfeA\x00B\x00"),
		start - 10: []byte("3DI\x04\x00\x10\x04\x00\x00\x2a"),
		start:      {0xff, 0xfb, 0x90, 0},
		size - 128: []byte("TAG"),
	})
	title, artist, ms := DesktopMetadata(f, size)
	if title != "Тя" || artist != "AB" || ms != 1000 {
		t.Fatal(title, artist, ms)
	}
	if pos, err := f.Seek(0, io.SeekCurrent); err != nil || pos != 0 {
		t.Fatal("moved input cursor", pos, err)
	}
}

func TestDesktopMetadataID3v23(t *testing.T) {
	// Extended header, Latin-1 title and big endian UTF-16 artist.
	tag := []byte("ID3\x03\x00\x40\x00\x00\x00\x26\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00" +
		"TIT2\x00\x00\x00\x05\x00\x00\x00Caf\xe9TPE1\x00\x00\x00\x03\x00\x00\x02\x04\x2f")
	size := int64(len(tag) + 24000)
	f := metadataFile(t, size, map[int64][]byte{0: tag, int64(len(tag)): {0xff, 0xfb, 0xb0, 0}})
	title, artist, ms := DesktopMetadata(f, size)
	if title != "Café" || artist != "Я" || ms != 1000 {
		t.Fatal(title, artist, ms)
	}
}

func TestDesktopMetadataXing(t *testing.T) {
	for _, tt := range []struct {
		header []byte
		pos    int64
		ms     int64
	}{
		{[]byte{0xff, 0xfb, 0x90, 0}, 36, 2612},    // 100 frames at 44.1 kHz
		{[]byte{0xff, 0xf3, 0x84, 0xc0}, 13, 2400}, // MPEG-2 mono, 24 kHz
		{[]byte{0xff, 0xfa, 0x90, 0}, 38, 2612},    // CRC
	} {
		f := metadataFile(t, 64000, map[int64][]byte{0: tt.header, tt.pos: []byte("Xing\x00\x00\x00\x01\x00\x00\x00\x64")})
		if _, _, ms := DesktopMetadata(f, 64000); ms != tt.ms {
			t.Fatal(ms, tt.ms)
		}
	}
}

func TestDesktopMetadataFLAC(t *testing.T) {
	const picture = 4 << 20
	const offset = 42 + 4 + picture
	h := make([]byte, 46)
	copy(h, "fLaC")
	h[7] = 34
	h[8], h[10] = 0x10, 0x10
	binary.BigEndian.PutUint64(h[18:], 48000<<44|1<<41|15<<36|120000)
	binary.BigEndian.PutUint32(h[42:], 6<<24|picture)
	comments := binary.LittleEndian.AppendUint32(nil, 0)
	comments = binary.LittleEndian.AppendUint32(comments, 3)
	for _, value := range []string{"YEAR=2000", "artist=Имя", "TiTLe=Песня"} {
		comments = binary.LittleEndian.AppendUint32(comments, uint32(len(value)))
		comments = append(comments, value...)
	}
	block := binary.BigEndian.AppendUint32(nil, 0x84000000|uint32(len(comments)))
	block = append(block, comments...)
	size := int64(offset + len(block))
	f := metadataFile(t, size, map[int64][]byte{0: h, offset: block})
	title, artist, ms := DesktopMetadata(f, size)
	if title != "Песня" || artist != "Имя" || ms != 2500 {
		t.Fatal(title, artist, ms)
	}
	if _, err := f.WriteAt([]byte{255, 255, 255, 255}, offset+4); err != nil {
		t.Fatal(err)
	}
	if title, artist, ms = DesktopMetadata(f, size); title != "" || artist != "" || ms != 2500 {
		t.Fatal("bad comments affected STREAMINFO", title, artist, ms)
	}
}

func TestDesktopMetadataMalformed(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("ID3\x04\x00\x00\x80\x00\x00\x00"), []byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7f"), []byte("fLaC\x80\x00\x00\x22"), {0xff, 0xfb, 0xfc, 0}, {0xff, 0xeb, 0x90, 0}} {
		f := metadataFile(t, 512, map[int64][]byte{0: data})
		if title, artist, ms := DesktopMetadata(f, 512); title != "" || artist != "" || ms != 0 {
			t.Fatal(data, title, artist, ms)
		}
	}
}
