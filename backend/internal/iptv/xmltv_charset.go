package iptv

import (
	"io"
	"strings"
	"unicode/utf8"
)

// KindCharset is the FetchError kind of a guide file whose declared encoding
// DreamHub cannot read.
const KindCharset = "charset"

// guideCharset is the xml decoder's CharsetReader for guide files: the XML
// declaration may name another encoding than UTF-8, and the decoder then asks
// for the bytes in UTF-8. The common single-byte encodings of XMLTV files are
// converted; any other name is reported, not read as if it were UTF-8 (review
// finding F-051).
func guideCharset(label string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return in, nil
	case "iso-8859-1", "iso8859-1", "iso_8859-1", "latin1", "latin-1", "l1":
		return &singleByte{r: in}, nil
	case "windows-1252", "cp1252", "x-cp1252":
		return &singleByte{r: in, cp1252: true}, nil
	}
	return nil, &FetchError{Kind: KindCharset}
}

// singleByte turns ISO-8859-1 (or windows-1252) bytes into UTF-8.
type singleByte struct {
	r      io.Reader
	cp1252 bool
	buf    []byte // converted bytes not yet handed out
}

func (s *singleByte) Read(p []byte) (int, error) {
	for len(s.buf) == 0 {
		in := make([]byte, 4096)
		n, err := s.r.Read(in)
		for _, b := range in[:n] {
			r := rune(b)
			if s.cp1252 && b >= 0x80 && b < 0xA0 {
				if c := cp1252High[b-0x80]; c != 0 {
					r = c
				}
			}
			s.buf = utf8.AppendRune(s.buf, r)
		}
		if len(s.buf) == 0 {
			if err != nil {
				return 0, err
			}
			continue
		}
		break
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

// cp1252High is windows-1252 for 0x80..0x9F (0 where the byte is unassigned
// and stays the control character of the same number).
var cp1252High = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}
