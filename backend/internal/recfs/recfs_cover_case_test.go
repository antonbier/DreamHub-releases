package recfs

import "testing"

// A video of another format with a different case of the extension is another owner of the picture, in the
// single question and in the folder's list alike.
func TestOwnCoverAndCoverFilesAgreeOnMixedCaseVideos(t *testing.T) {
	m := NewMem(map[string]string{
		"/d/Film.ts": "ts", "/d/Film.jpg": "pic", "/d/Film.Mp4": "video",
		"/d/Solo.ts": "ts", "/d/Solo.jpg": "pic",
	})
	for _, name := range []string{"Film", "Solo"} {
		single := OwnCover(m, "/d/"+name+".ts")
		list := CoverFiles(m, "/d")[name]
		if single != list {
			t.Errorf("%s: OwnCover %q, CoverFiles %q", name, single, list)
		}
	}
	if OwnCover(m, "/d/Film.ts") != "" {
		t.Error("Film.Mp4 owns Film.jpg too")
	}
	if OwnCover(m, "/d/Solo.ts") != "/d/Solo.jpg" {
		t.Error("a lone recording keeps its cover")
	}
}
