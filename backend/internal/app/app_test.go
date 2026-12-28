package app

import (
	"os"
	"path/filepath"
	"testing"
)

// The old hubs' picture directories go at the first start; the library's own
// cache and the other caches stay.
func TestOldPictureCachesAreRemoved(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"plex", "jellyfin", "library", "tmdb"} {
		if err := os.MkdirAll(filepath.Join(dir, "cache", d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cache", d, "x.img"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	removeOldPictureCaches(dir)
	for d, want := range map[string]bool{"plex": false, "jellyfin": false, "library": true, "tmdb": true} {
		_, err := os.Stat(filepath.Join(dir, "cache", d))
		if (err == nil) != want {
			t.Errorf("cache/%s present=%v, want %v", d, err == nil, want)
		}
	}
	removeOldPictureCaches(t.TempDir()) // nothing there: nothing happens
}
