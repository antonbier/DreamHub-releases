package hubs

import (
	"context"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

func TestFeedsBackupRoundTripKeepsTheKey(t *testing.T) {
	ctx := context.Background()
	src := openIPTVBackupStore(t)
	if err := src.SaveBox(ctx, store.Box{ID: "dm920", Name: "DM920", URL: "http://192.168.1.50"}); err != nil {
		t.Fatal(err)
	}
	const key = "KEYKEYKEYKEYKEYKEYKEYK"
	if _, err := src.CreateFeed(ctx, store.Feed{Key: key, Name: "Shield", AddressMode: "own", Address: "tv.example.org", GuideDays: 7, MaxStreams: 2, Enrich: true, StreamVia: "relay",
		Boxes: []store.FeedBox{{Box: "main"}, {Box: "dm920", Bouquets: []string{"1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"a\" ORDER BY bouquet"}}}}); err != nil {
		t.Fatal(err)
	}
	b := &FeedsBackup{Store: src}
	items, err := b.Items(ctx)
	if err != nil || len(items) != 1 || !items[0].DefaultIncluded {
		t.Fatalf("items: %+v %v", items, err)
	}
	raw, err := b.Export(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if none, _ := b.Export(ctx, []string{"other"}); string(none) == string(raw) {
		t.Error("an export without the item still holds the feeds")
	}

	// A fresh DreamHub that does not know the second box.
	dst := openIPTVBackupStore(t)
	nb := &FeedsBackup{Store: dst}
	if items, _ := nb.Items(ctx); len(items) != 0 {
		t.Fatalf("an empty store offers %+v", items)
	}
	for i := 0; i < 2; i++ { // twice: restoring only adds
		if err := nb.Restore(ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := dst.Feeds(ctx)
	if len(list) != 1 || list[0].Key != key || list[0].Name != "Shield" || list[0].GuideDays != 7 || !list[0].Enrich || list[0].StreamVia != "relay" || len(list[0].Boxes) != 1 || list[0].Boxes[0].Box != "main" {
		t.Fatalf("restored: %+v", list)
	}
}

func TestFeedsBackupRestoreSkipsWhatDoesNotFit(t *testing.T) {
	ctx := context.Background()
	st := openIPTVBackupStore(t)
	b := &FeedsBackup{Store: st}
	for name, payload := range map[string]string{
		"not json":         `nope`,
		"other version":    `{"version":9,"feeds":[{"key":"KEYKEYKEYKEYKEYKEYKEYK","name":"x","addressMode":"auto","boxes":[{"box":"main"}],"guideDays":3}]}`,
		"bad key":          `{"version":1,"feeds":[{"key":"short","name":"x","addressMode":"auto","boxes":[{"box":"main"}],"guideDays":3}]}`,
		"only unknown box": `{"version":1,"feeds":[{"key":"KEYKEYKEYKEYKEYKEYKEYK","name":"x","addressMode":"auto","boxes":[{"box":"gone"}],"guideDays":3}]}`,
		"bad days":         `{"version":1,"feeds":[{"key":"KEYKEYKEYKEYKEYKEYKEYK","name":"x","addressMode":"auto","boxes":[{"box":"main"}],"guideDays":5}]}`,
		"bad address":      `{"version":1,"feeds":[{"key":"KEYKEYKEYKEYKEYKEYKEYK","name":"x","addressMode":"own","address":"a/b","boxes":[{"box":"main"}],"guideDays":3}]}`,
	} {
		if err := b.Restore(ctx, []byte(payload)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := st.Feeds(ctx); len(list) != 0 {
		t.Fatalf("something was restored that should have been skipped: %+v", list)
	}
}

// X6: the tuner port goes with a restored feed only when no feed holds it.
func TestFeedsBackupRestoreTunerPort(t *testing.T) {
	ctx := context.Background()
	st := openIPTVBackupStore(t)
	b := &FeedsBackup{Store: st}
	const one = `{"version":1,"feeds":[{"key":"KEYKEYKEYKEYKEYKEYKEY1","name":"a","addressMode":"auto","boxes":[{"box":"main"}],"guideDays":3,"tunerPort":true}]}`
	const two = `{"version":1,"feeds":[{"key":"KEYKEYKEYKEYKEYKEYKEY2","name":"b","addressMode":"auto","boxes":[{"box":"main"}],"guideDays":3,"tunerPort":true}]}`
	for _, p := range []string{one, two} {
		if err := b.Restore(ctx, []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := st.Feeds(ctx)
	if len(list) != 2 || !list[0].TunerPort || list[1].TunerPort {
		t.Fatalf("restored: %+v", list)
	}
}
