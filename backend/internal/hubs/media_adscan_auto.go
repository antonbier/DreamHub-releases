package hubs

import (
	"context"
	"log/slog"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/adscan"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Ad detection after a recording (docs/ADSCAN_PLAN.md, "After a recording"):
// with Settings → Recordings → "After a recording" on "Find ads", a recording
// whose channel has a learned logo is queued for analysis once it is done,
// and the finding is announced in the notifications. Nothing is written to
// the recording — marking it stays a preview the person confirms. The
// queue already holds jobs while a timer records (recordingBlocker).

const (
	// autoAdsRecent: only recordings made in the last two days — the sweep
	// is for what just ended, not for the whole disk.
	autoAdsRecent = 48 * time.Hour
	// autoAdsSettle: after a recording ends, the box is still writing its
	// last files.
	autoAdsSettle = 90 * time.Second
	// autoAdsEvery: also look now and then, for a recording that ended while
	// DreamHub was not running.
	autoAdsEvery = 30 * time.Minute
	// autoAdsMax: queued per sweep.
	autoAdsMax = 10
)

// WatchAdsAfterRecording runs until ctx is done: it sweeps shortly after a
// recording ends, now and then, and once after start.
func (h *Media) WatchAdsAfterRecording(ctx context.Context, bus *events.Bus, logger *slog.Logger) {
	h.Bus = bus
	ev, cancel := bus.Subscribe()
	defer cancel()
	tick := time.NewTicker(autoAdsEvery)
	defer tick.Stop()
	settle := make(chan struct{}, 1)
	arm := func(d time.Duration) {
		time.AfterFunc(d, func() {
			select {
			case settle <- struct{}{}:
			default:
			}
		})
	}
	arm(2 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-ev:
			if e.Key == events.RecordingFinished {
				arm(autoAdsSettle)
			}
		case <-settle:
			h.autoAdSweep(ctx, logger)
		case <-tick.C:
			h.autoAdSweep(ctx, logger)
		}
	}
}

func (h *Media) autoAdsOn(ctx context.Context) bool {
	if h.Settings == nil {
		return false
	}
	v, err := h.Settings.Values(ctx, store.User{})
	return err == nil && v.String(KeyAutoAds) == AutoAdsSuggest
}

// autoAdSweep queues the recent recordings that were not analysed yet and
// whose channel has a learned logo.
func (h *Media) autoAdSweep(ctx context.Context, logger *slog.Logger) {
	if !h.autoAdsOn(ctx) || h.Jobs == nil || h.AdScan == nil || h.Store == nil {
		return
	}
	roots, err := h.roots(ctx)
	if err != nil || !h.adScanAvailable(ctx, roots) {
		return
	}
	busy, err := h.inUseSet(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	queued := 0
	for _, e := range walkRecordings(h.FS, roots) {
		if queued >= autoAdsMax {
			break
		}
		if e.Time <= 0 || now.Sub(time.Unix(e.Time, 0)) > autoAdsRecent || busy[e.Path] != "" {
			continue
		}
		if h.autoTried(e.Path) {
			continue
		}
		if _, done, err := h.Store.AdScanResult(ctx, e.Path); err != nil || done {
			continue
		}
		sref := h.serviceRef(e.Path)
		if sref == "" {
			continue
		}
		if _, ok, err := h.Store.AdScanLogo(ctx, sref); err != nil || !ok {
			continue // no logo learned for this channel: not automatic
		}
		h.markAutoTried(e.Path)
		if _, _, err := h.Jobs.Enqueue(ctx, JobAdScan, e.Path, 0, adScanParams{Path: e.Path, Auto: true}); err != nil {
			if logger != nil {
				logger.Warn("ads after a recording: could not queue", "path", e.Path, "error", err)
			}
			continue
		}
		queued++
	}
}

func (h *Media) autoTried(p string) bool {
	h.autoMu.Lock()
	defer h.autoMu.Unlock()
	return h.autoSeen[p]
}

// markAutoTried remembers (until a restart) that a recording was queued, so a
// failed analysis is not retried every half hour.
func (h *Media) markAutoTried(p string) {
	h.autoMu.Lock()
	defer h.autoMu.Unlock()
	if h.autoSeen == nil {
		h.autoSeen = map[string]bool{}
	}
	h.autoSeen[p] = true
}

// announceAds tells the notification inbox what an automatic analysis found.
// Nothing found says nothing.
func (h *Media) announceAds(ctx context.Context, p string, res adscan.Result) {
	if h.Bus == nil || len(res.Blocks) == 0 {
		return
	}
	var seconds float64
	for _, b := range res.Blocks {
		seconds += b.End - b.Start
	}
	name := recfs.MetaTitle(h.FS, p)
	if name == "" {
		name = recfs.Base(p)
	}
	_, _ = h.Bus.Publish(context.WithoutCancel(ctx), events.MediaAdsFound, map[string]any{
		"name": name, "count": len(res.Blocks), "minutes": int(seconds/60 + 0.5),
		"folder": recfsFolder(p), "path": p,
	})
}

func recfsFolder(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i+1]
		}
	}
	return "/"
}
