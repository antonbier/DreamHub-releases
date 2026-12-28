// Package mediainfo reads what is inside a media file — container, duration,
// the streams with their codecs — for the details of a recording or a video
// file (docs/PLAN_RC113_FEEDBACK.md, M3c). It runs ffprobe when the box has
// it, else reads what `ffmpeg -i` prints; it is asked for one file when a
// person opens its details, never for a list.
package mediainfo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Info is what is inside one file.
type Info struct {
	// Container is ffprobe's format name ("mov,mp4,m4a,3gp,3g2,mj2", "matroska,webm",
	// "mpegts"); empty when unknown.
	Container string `json:"container,omitempty"`
	// Duration in seconds; 0 when the file does not say.
	Duration float64 `json:"duration,omitempty"`
	// BitRate in bits per second; 0 when unknown.
	BitRate int64    `json:"bitRate,omitempty"`
	Streams []Stream `json:"streams"`
}

// Stream is one track.
type Stream struct {
	Kind     string `json:"kind"` // video, audio, subtitle, data
	Codec    string `json:"codec,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Language string `json:"language,omitempty"` // ISO 639-2 as the file names it
	Channels int    `json:"channels,omitempty"`
	Default  bool   `json:"default,omitempty"`
}

// ErrUnavailable: neither ffprobe nor ffmpeg is there.
var ErrUnavailable = errors.New("mediainfo: no ffprobe or ffmpeg")

// Prober reads the info of the file at path.
type Prober interface {
	Probe(ctx context.Context, path string) (Info, error)
}

// maxOutput bounds what a probe may print: a broken file must not fill memory.
const maxOutput = 1 << 20

// limitedBuffer keeps the first maxOutput bytes and drops the rest. It does
// not embed bytes.Buffer: exec's copy would use the embedded ReadFrom and go
// around the cap.
type limitedBuffer struct{ b bytes.Buffer }

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxOutput - l.b.Len(); room > 0 {
		if len(p) > room {
			l.b.Write(p[:room])
		} else {
			l.b.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedBuffer) Len() int       { return l.b.Len() }
func (l *limitedBuffer) Bytes() []byte  { return l.b.Bytes() }
func (l *limitedBuffer) String() string { return l.b.String() }

// Timeout bounds one probe: a file on a share that does not answer must not
// hold the box.
const Timeout = 15 * time.Second

// FFprobe runs ffprobe with JSON output.
type FFprobe struct {
	Path   string
	Prefix []string // nice / ionice
}

// Probe implements Prober.
func (f FFprobe) Probe(ctx context.Context, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	args := append(append([]string{}, f.Prefix...), f.Path, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "--", path)
	var out limitedBuffer
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return Info{}, err
	}
	return ParseFFprobe(out.Bytes())
}

// ParseFFprobe reads ffprobe's -print_format json answer.
func ParseFFprobe(data []byte) (Info, error) {
	var raw struct {
		Format struct {
			Name     string `json:"format_name"`
			Duration string `json:"duration"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			Type        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Width       int    `json:"width"`
			Height      int    `json:"height"`
			Channels    int    `json:"channels"`
			Tags        map[string]string
			Disposition struct {
				Default int `json:"default"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Info{}, err
	}
	info := Info{Container: raw.Format.Name, Streams: []Stream{}}
	info.Duration, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	info.BitRate, _ = strconv.ParseInt(raw.Format.BitRate, 10, 64)
	for _, s := range raw.Streams {
		lang := s.Tags["language"]
		if lang == "und" {
			lang = ""
		}
		info.Streams = append(info.Streams, Stream{Kind: kind(s.Type), Codec: s.Codec, Width: s.Width, Height: s.Height, Language: lang, Channels: s.Channels, Default: s.Disposition.Default == 1})
	}
	return info, nil
}

func kind(t string) string {
	switch t {
	case "video", "audio", "subtitle":
		return t
	}
	return "data"
}

// FFmpegText reads what `ffmpeg -i file` prints to stderr, for a box that has
// ffmpeg but no ffprobe (the exit status is 1: no output file is given).
type FFmpegText struct {
	Path   string
	Prefix []string
}

// Probe implements Prober.
func (f FFmpegText) Probe(ctx context.Context, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	args := append(append([]string{}, f.Prefix...), f.Path, "-hide_banner", "-i", path)
	var stderr limitedBuffer
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return Info{}, ctx.Err()
	}
	// ffmpeg -i without an output file ends with status 1 ("At least one output
	// file must be specified"); any other end (a signal, a crash, not found) is
	// no answer, whatever it printed before.
	var exit *exec.ExitError
	if err == nil || !errors.As(err, &exit) || exit.ExitCode() != 1 {
		if err == nil {
			err = errors.New("mediainfo: ffmpeg ended without the expected status")
		}
		return Info{}, err
	}
	return ParseFFmpegText(stderr.String())
}

var (
	inputRe    = regexp.MustCompile(`(?m)^Input #0, ([^,]+(?:,[^,]+)*?), from `)
	durationRe = regexp.MustCompile(`Duration: (\d+):(\d+):(\d+(?:\.\d+)?)(?:, start: [-\d.]+)?(?:, bitrate: (\d+) kb/s)?`)
	streamRe   = regexp.MustCompile(`(?m)^\s*Stream #0:\d+(?:\[0x[0-9a-f]+\])?(?:\(([a-z]{2,3})\))?: (Video|Audio|Subtitle|Data|Attachment): ([^\s,(]+)(.*)$`)
	sizeRe     = regexp.MustCompile(`\b(\d{2,5})x(\d{2,5})\b`)
	chanRe     = regexp.MustCompile(`\b(mono|stereo|5\.1(?:\(side\))?|7\.1|2\.1|(\d)\s+channels)\b`)
)

// ParseFFmpegText reads the text `ffmpeg -i` prints. It is a fallback: what
// it cannot read it leaves out.
func ParseFFmpegText(text string) (Info, error) {
	info := Info{Streams: []Stream{}}
	if m := inputRe.FindStringSubmatch(text); m != nil {
		info.Container = m[1]
	}
	if m := durationRe.FindStringSubmatch(text); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		sec, _ := strconv.ParseFloat(m[3], 64)
		info.Duration = float64(h*3600+mi*60) + sec
		if m[4] != "" {
			kb, _ := strconv.ParseInt(m[4], 10, 64)
			info.BitRate = kb * 1000
		}
	}
	for _, m := range streamRe.FindAllStringSubmatch(text, -1) {
		s := Stream{Kind: strings.ToLower(m[2]), Codec: m[3], Language: m[1]}
		if s.Language == "und" {
			s.Language = ""
		}
		if s.Kind == "attachment" {
			s.Kind = "data"
		}
		rest := m[4]
		if s.Kind == "video" {
			// skip the hex "0x31637661" tag of the codec's fourcc: take the last WxH
			if all := sizeRe.FindAllStringSubmatch(rest, -1); len(all) > 0 {
				w, _ := strconv.Atoi(all[len(all)-1][1])
				h, _ := strconv.Atoi(all[len(all)-1][2])
				s.Width, s.Height = w, h
			}
		}
		if s.Kind == "audio" {
			if c := chanRe.FindStringSubmatch(rest); c != nil {
				switch {
				case c[1] == "mono":
					s.Channels = 1
				case c[1] == "stereo":
					s.Channels = 2
				case strings.HasPrefix(c[1], "5.1"):
					s.Channels = 6
				case c[1] == "7.1":
					s.Channels = 8
				case c[1] == "2.1":
					s.Channels = 3
				default:
					s.Channels, _ = strconv.Atoi(c[2])
				}
			}
		}
		s.Default = strings.Contains(rest, "(default)")
		info.Streams = append(info.Streams, s)
	}
	if info.Container == "" || (info.Duration == 0 && len(info.Streams) == 0) {
		return Info{}, errors.New("mediainfo: no readable input report")
	}
	return info, nil
}

// Mock is the prober of mock mode: the mock box's files hold no video.
type Mock struct{}

// Probe implements Prober.
func (Mock) Probe(context.Context, string) (Info, error) {
	return Info{Container: "matroska,webm", Duration: 5400, BitRate: 4_000_000, Streams: []Stream{
		{Kind: "video", Codec: "h264", Width: 1920, Height: 1080, Default: true},
		{Kind: "audio", Codec: "aac", Language: "ger", Channels: 2, Default: true},
		{Kind: "audio", Codec: "ac3", Language: "eng", Channels: 6},
		{Kind: "subtitle", Codec: "subrip", Language: "ger"},
	}}, nil
}
