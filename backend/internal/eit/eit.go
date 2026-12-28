// Package eit reads the programme data Enigma2 keeps next to a recording
// (<name>.eit): the first event of a DVB EIT section, without the section
// header — event ID, start (modified Julian date and BCD time, UTC) and
// duration (BCD). Seen on a real box (all files
// start that way). DreamHub uses it to compare what a recording was
// scheduled to be with what was recorded (MediaHub, "cut short").
package eit

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Event is the programme a recording was made of, as the broadcaster
// announced it.
type Event struct {
	ID       uint16
	Start    time.Time
	Duration time.Duration
}

// ErrShort: not enough bytes for an event.
var ErrShort = errors.New("eit: too short")

// ErrInvalid: the bytes aren't a plausible event.
var ErrInvalid = errors.New("eit: not an event")

// Parse reads the first event of an .eit file.
func Parse(b []byte) (Event, error) {
	if len(b) < 10 {
		return Event{}, ErrShort
	}
	mjd := int(b[2])<<8 | int(b[3])
	h, okH := bcd(b[4])
	m, okM := bcd(b[5])
	s, okS := bcd(b[6])
	dh, okDH := bcd(b[7])
	dm, okDM := bcd(b[8])
	ds, okDS := bcd(b[9])
	if !(okH && okM && okS && okDH && okDM && okDS) || h > 23 || m > 59 || s > 59 || dm > 59 || ds > 59 {
		return Event{}, ErrInvalid
	}
	// Modified Julian date → day (EN 300 468, annex C).
	day := time.Date(1858, time.November, 17, 0, 0, 0, 0, time.UTC).AddDate(0, 0, mjd)
	return Event{
		ID:       uint16(b[0])<<8 | uint16(b[1]),
		Start:    day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second),
		Duration: time.Duration(dh)*time.Hour + time.Duration(dm)*time.Minute + time.Duration(ds)*time.Second,
	}, nil
}

func bcd(b byte) (int, bool) {
	hi, lo := int(b>>4), int(b&15)
	return hi*10 + lo, hi <= 9 && lo <= 9
}

// Text is the guide text of the programme: its name, the short text and the
// extended text. The extended text keeps the broadcaster's line breaks as
// U+008A, the way the box's own movie list shows them.
type Text struct {
	Name     string
	Short    string
	Extended string
}

// ParseText reads the descriptors of the first event: the short event
// descriptor (0x4D) and the extended event descriptors (0x4E), whose parts
// are joined in order. Seen on a real box (Mias Mantel:
// five 0x4E parts of up to 249 bytes, each starting with the character-set
// byte 0x15 = UTF-8).
func ParseText(b []byte) (Text, error) {
	if len(b) < 12 {
		return Text{}, ErrShort
	}
	loop := int(b[10]&0x0f)<<8 | int(b[11])
	end := min(12+loop, len(b))
	var t Text
	var ext []byte
	for i := 12; i+2 <= end; {
		tag, n := b[i], int(b[i+1])
		if i+2+n > end {
			break
		}
		d := b[i+2 : i+2+n]
		switch tag {
		case 0x4d: // language(3), name_length, name, text_length, text
			if len(d) >= 4 {
				nl := int(d[3])
				if 4+nl < len(d) {
					t.Name = dvbText(d[4 : 4+nl])
					tl := int(d[4+nl])
					if 5+nl+tl <= len(d) {
						t.Short = dvbText(d[5+nl : 5+nl+tl])
					}
				}
			}
		case 0x4e: // number(1), language(3), items_loop_length, items, text_length, text
			if len(d) >= 5 {
				il := int(d[4])
				if 5+il < len(d) {
					tl := int(d[5+il])
					if 6+il+tl <= len(d) {
						ext = append(ext, stripCharset(d[6+il:6+il+tl])...)
					}
				}
			}
		}
		i += 2 + n
	}
	// Joined as bytes first: a channel may split the text inside a UTF-8
	// character (ZDF does, "…erf\xc3|\xbcnden"), so a single part is not valid text.
	t.Extended = dvbText(ext)
	return t, nil
}

// dvbText decodes a DVB text. Each part may start with a character-set byte
// (0x15 is UTF-8; others below 0x20 are skipped and the rest is read as UTF-8
// when it is valid, else as ISO 8859-1, which covers the German text the
// channels send without a prefix). Control codes 0x86/0x87 (emphasis) go.
func dvbText(b []byte) string {
	b = stripCharset(b)
	if utf8.Valid(b) {
		return strings.Map(dropEmphasis, string(b))
	}
	r := make([]rune, 0, len(b))
	for _, c := range b {
		r = append(r, rune(c))
	}
	return strings.Map(dropEmphasis, string(r))
}

func dropEmphasis(r rune) rune {
	if r == 0x86 || r == 0x87 {
		return -1
	}
	return r
}

// stripCharset drops the character-set bytes at the start of a text part.
func stripCharset(b []byte) []byte {
	for len(b) > 0 && b[0] < 0x20 {
		b = b[1:]
	}
	return b
}
