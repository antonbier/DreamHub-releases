package mediainfo

import (
	"os/exec"
	"testing"
)

const ffprobeJSON = `{"streams":[
 {"index":0,"codec_name":"h264","codec_type":"video","width":1280,"height":720,"disposition":{"default":1}},
 {"index":1,"codec_name":"aac","codec_type":"audio","channels":2,"tags":{"language":"ger"},"disposition":{"default":1}},
 {"index":2,"codec_name":"ac3","codec_type":"audio","channels":6,"tags":{"language":"und"},"disposition":{"default":0}},
 {"index":3,"codec_name":"subrip","codec_type":"subtitle","tags":{"language":"eng"},"disposition":{"default":0}},
 {"index":4,"codec_name":"bin_data","codec_type":"data"}],
 "format":{"format_name":"matroska,webm","duration":"5421.504000","bit_rate":"3912000"}}`

func TestParseFFprobe(t *testing.T) {
	in, err := ParseFFprobe([]byte(ffprobeJSON))
	if err != nil {
		t.Fatal(err)
	}
	if in.Container != "matroska,webm" || in.Duration != 5421.504 || in.BitRate != 3912000 || len(in.Streams) != 5 {
		t.Fatalf("%+v", in)
	}
	v, a1, a2, sub, d := in.Streams[0], in.Streams[1], in.Streams[2], in.Streams[3], in.Streams[4]
	if v.Kind != "video" || v.Width != 1280 || v.Height != 720 || !v.Default {
		t.Errorf("video %+v", v)
	}
	if a1.Language != "ger" || a1.Channels != 2 || a2.Language != "" || a2.Channels != 6 || a2.Default {
		t.Errorf("audio %+v %+v", a1, a2)
	}
	if sub.Kind != "subtitle" || sub.Language != "eng" || d.Kind != "data" {
		t.Errorf("sub %+v data %+v", sub, d)
	}
	if _, err := ParseFFprobe([]byte("not json")); err == nil {
		t.Error("bad json must be an error")
	}
}

// What ffmpeg 4.1 prints for `ffmpeg -i x.mp4`.
const ffmpegText = `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from '/media/hdd/movie/x.mp4':
  Metadata:
    major_brand     : isom
  Duration: 01:30:21.50, start: 0.000000, bitrate: 3912 kb/s
    Stream #0:0(und): Video: h264 (High) (avc1 / 0x31637661), yuv420p, 1280x720 [SAR 1:1 DAR 16:9], 3700 kb/s, 25 fps, 25 tbr, 12800 tbn, 50 tbc (default)
    Stream #0:1(ger): Audio: aac (LC) (mp4a / 0x6134706D), 48000 Hz, stereo, fltp, 192 kb/s (default)
    Stream #0:2(eng): Audio: ac3 (ac-3 / 0x332D6361), 48000 Hz, 5.1(side), fltp, 384 kb/s
    Stream #0:3(eng): Subtitle: mov_text (tx3g / 0x67337874), 0 kb/s
At least one output file must be specified
`

func TestParseFFmpegText(t *testing.T) {
	in, err := ParseFFmpegText(ffmpegText)
	if err != nil {
		t.Fatal(err)
	}
	if in.Container != "mov,mp4,m4a,3gp,3g2,mj2" || in.Duration != 5421.5 || in.BitRate != 3912000 || len(in.Streams) != 4 {
		t.Fatalf("%+v", in)
	}
	v, a1, a2, s := in.Streams[0], in.Streams[1], in.Streams[2], in.Streams[3]
	if v.Kind != "video" || v.Codec != "h264" || v.Width != 1280 || v.Height != 720 || !v.Default || v.Language != "" {
		t.Errorf("video %+v", v)
	}
	if a1.Language != "ger" || a1.Channels != 2 || !a1.Default || a2.Channels != 6 || a2.Codec != "ac3" {
		t.Errorf("audio %+v %+v", a1, a2)
	}
	if s.Kind != "subtitle" || s.Language != "eng" {
		t.Errorf("subtitle %+v", s)
	}
	if _, err := ParseFFmpegText("x.mp4: No such file or directory"); err == nil {
		t.Error("nothing readable must be an error")
	}
	if _, err := ParseFFmpegText("  Duration: 00:01:00.00, start: 0.0, bitrate: 1 kb/s\n    Stream #0:0: Video: h264, 640x360\n"); err == nil {
		t.Error("text without the Input line is no input report")
	}
	// A transport stream with a PID in the stream line.
	ts := "Input #0, mpegts, from 'a.ts':\n  Duration: 00:57:10.20, start: 1.4, bitrate: 9000 kb/s\n    Stream #0:0[0x1ff]: Video: h264 (High) ([27][0][0][0] / 0x001B), yuv420p(tv), 1920x1080 [SAR 1:1 DAR 16:9], 25 fps, 50 tbr, 90k tbn, 50 tbc\n    Stream #0:1[0x100](deu): Audio: mp2 ([3][0][0][0] / 0x0003), 48000 Hz, stereo, s16p, 192 kb/s\n"
	in, err = ParseFFmpegText(ts)
	if err != nil || len(in.Streams) != 2 || in.Streams[0].Height != 1080 || in.Streams[1].Language != "deu" || in.Container != "mpegts" {
		t.Errorf("ts: %+v %v", in, err)
	}
}

func TestLimitedBufferKeepsTheFirstMegabyte(t *testing.T) {
	var b limitedBuffer
	chunk := make([]byte, 700<<10)
	for i := 0; i < 3; i++ {
		if n, err := b.Write(chunk); n != len(chunk) || err != nil {
			t.Fatalf("write %d: %d %v", i, n, err)
		}
	}
	if b.Len() != maxOutput {
		t.Errorf("kept %d bytes", b.Len())
	}
}

// Through exec's own copy, which would use bytes.Buffer.ReadFrom if the type embedded it.
func TestLimitedBufferThroughAProcess(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	var b limitedBuffer
	cmd := exec.Command(sh, "-c", "head -c 3000000 /dev/zero")
	cmd.Stdout = &b
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if b.Len() != maxOutput {
		t.Errorf("kept %d bytes of 3000000", b.Len())
	}
}
