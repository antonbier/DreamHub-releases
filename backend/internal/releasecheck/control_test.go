package releasecheck

import (
	"regexp"
	"strings"
	"testing"
)

// A user's box had ffmpeg (a binary in /usr/bin that dpkg does not know as a package): `Depends: ffmpeg` made dpkg refuse to
// configure the box package, and DreamHub's own update (dpkg -i, then apt-get -f install) left it half installed. DreamHub looks
// for the ffmpeg binary itself and only needs it for some features, so the box package must not stop at it.

func field(control, name string) string {
	// a Debian control field may go on in the lines that start with a space or a tab
	m := regexp.MustCompile(`(?m)^` + name + `:([^\n]*(?:\n[ \t][^\n]*)*)`).FindStringSubmatch(control)
	if m == nil {
		return ""
	}
	return strings.Join(strings.Fields(m[1]), " ")
}

func TestBoxPackageDoesNotRefuseToInstallWithoutAnffmpegPackage(t *testing.T) {
	c := read(t, "../../../packaging/control.in")
	if strings.Contains(field(c, "Depends")+field(c, "Pre-Depends"), "ffmpeg") {
		t.Fatal("the box package depends on a package called ffmpeg: dpkg stops on a box whose ffmpeg is not a dpkg package")
	}
	if !strings.Contains(field(c, "Recommends"), "ffmpeg") {
		t.Fatal("ffmpeg is still wanted: Recommends makes apt fetch it from the feed")
	}
}

func TestBoxPostinstWarnsWhenThereIsNoFfmpegBinary(t *testing.T) {
	p := read(t, "../../../packaging/postinst")
	i := strings.Index(p, "command -v ffmpeg")
	if i < 0 {
		t.Fatal("postinst does not look for the ffmpeg binary")
	}
	branch := p[i:]
	if j := strings.Index(branch, "\nfi\n"); j > 0 {
		branch = branch[:j]
	}
	if !strings.HasPrefix(strings.TrimSpace(p[strings.LastIndex(p[:i], "\n")+1:]), "if ! command -v ffmpeg") {
		t.Fatal("the warning must be for the case that ffmpeg is NOT found: if ! command -v ffmpeg")
	}
	if !strings.Contains(branch, "echo \"dreamhub: no ffmpeg found") || strings.Contains(branch, "exit ") {
		t.Fatal("the missing-ffmpeg branch must say so and must not stop the install")
	}
}

func TestFieldReadsAFoldedControlField(t *testing.T) {
	c := "Package: x\nDepends: libc6,\n ffmpeg,\n\tca-certificates\nRecommends: y\n"
	if got := field(c, "Depends"); got != "libc6, ffmpeg, ca-certificates" {
		t.Fatalf("%q", got)
	}
}
