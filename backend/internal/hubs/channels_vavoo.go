package hubs

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// The Vavoo proxy, way A (docs/PLAN_CHANNEL_LIST.md, section 3): DreamHub
// keeps the addon's proxy up with its own service, but only while a bouquet
// holds an entry that needs it, so a box without Vavoo pays nothing.

// KeyVavooProxy is the switch in the settings.
const KeyVavooProxy = "channels.vavooProxy"

const (
	// vavooProxyMB is what the proxy holds (40 MB resident, measured on the
	// One, 2026-11-28; MemAvailable fell by 32 MB).
	vavooProxyMB = 40
	// vavooMinFreeMB: below this much available memory the proxy is not
	// started by itself (the One has no swap; ARCHITECTURE.md).
	vavooMinFreeMB = 150
	// vavooProxyEvery: how often the watcher looks.
	vavooProxyEvery = time.Minute
)

// VavooProxy is what ChannelHub needs of internal/vavooproxy.
type VavooProxy interface {
	Ensure(ctx context.Context) error
	Running() bool
	Installed() bool
}

// VavooStatus is the status line in the channel list.
type VavooStatus struct {
	// State: "running", "stopped" (needed, switched on, not running yet),
	// "off" (switched off in the settings), "notNeeded" (no Vavoo entry in a
	// bouquet), "lowMemory" (too little free memory to start it by itself),
	// "unavailable" (the addon is not on this machine).
	State   string `json:"state"`
	Enabled bool   `json:"enabled"`
	// Entries is how many bouquet entries need the proxy.
	Entries int `json:"entries"`
	// MemoryMB is what the proxy holds while it runs.
	MemoryMB int `json:"memoryMB"`
}

// VavooSettingsField is the switch; ChannelsSettingsSection adds it.
func vavooSettingsField() settings.Field {
	return settings.Field{Key: KeyVavooProxy, Type: settings.TypeBool, Scope: settings.ScopeGlobal, Label: "settings.channels.vavooProxy", Default: true}
}

func (h *Channels) vavooHere(ctx context.Context) bool {
	return h.Vavoo != nil && (h.VavooHere == nil || h.VavooHere(ctx)) && h.Vavoo.Installed()
}

func (h *Channels) vavooEnabled(ctx context.Context) bool {
	if h.Settings == nil {
		return true
	}
	v, err := h.Settings.Values(ctx, h.User)
	if err != nil {
		return true
	}
	return v.Bool(KeyVavooProxy)
}

// vavooEntries counts the bouquet entries that play through the proxy.
func (h *Channels) vavooEntries(ctx context.Context) int {
	list, err := h.allBouquets(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, b := range list {
		services, err := h.WC.Services(ctx, b.Ref)
		if err != nil {
			continue
		}
		for _, s := range services {
			if iptv.ViaVavoo(s.ServiceReference) {
				n++
			}
		}
	}
	return n
}

func (h *Channels) memAvailableMB() int {
	if h.MemAvailable != nil {
		return h.MemAvailable()
	}
	return readMemAvailableMB()
}

// readMemAvailableMB reads MemAvailable from /proc/meminfo; -1 when unknown
// (then nothing is held back).
func readMemAvailableMB() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return -1
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), "MemAvailable:"); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				if kb, err := strconv.Atoi(fields[0]); err == nil {
					return kb / 1024
				}
			}
		}
	}
	return -1
}

func (h *Channels) vavooStatus(ctx context.Context) VavooStatus {
	st := VavooStatus{Enabled: h.vavooEnabled(ctx), MemoryMB: vavooProxyMB}
	if !h.vavooHere(ctx) {
		st.State = "unavailable"
		return st
	}
	st.Entries = h.vavooEntries(ctx)
	switch {
	case h.Vavoo.Running():
		st.State = "running"
	case !st.Enabled:
		st.State = "off"
	case st.Entries == 0:
		st.State = "notNeeded"
	case h.lowMemory():
		st.State = "lowMemory"
	default:
		st.State = "stopped"
	}
	return st
}

func (h *Channels) lowMemory() bool {
	mb := h.memAvailableMB()
	return mb >= 0 && mb < vavooMinFreeMB
}

// keepVavoo starts the proxy when it is switched on, a bouquet needs it, it is
// not running and there is memory for it. It reports whether it tried.
func (h *Channels) keepVavoo(ctx context.Context, logger *slog.Logger) bool {
	if !h.vavooHere(ctx) || !h.vavooEnabled(ctx) || h.Vavoo.Running() || h.lowMemory() || h.vavooEntries(ctx) == 0 {
		return false
	}
	if err := h.Vavoo.Ensure(ctx); err != nil && logger != nil {
		logger.Warn("vavoo proxy did not start", "error", err)
	}
	return true
}

// WatchVavoo keeps the proxy up while it is needed; it runs until ctx ends.
func (h *Channels) WatchVavoo(ctx context.Context, logger *slog.Logger) {
	if h.Vavoo == nil {
		return
	}
	t := time.NewTicker(vavooProxyEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ids := []string{""}
			if h.Boxes != nil {
				ids = h.Boxes()
			}
			for _, id := range ids {
				bctx := ctx
				if id != "" {
					bctx = box.With(ctx, id)
				}
				h.keepVavoo(bctx, logger)
			}
		}
	}
}

func (h *Channels) vavooProxyStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.vavooStatus(r.Context()))
}

// startVavooProxy is "Start now": it starts the proxy once, whatever the
// switch says, unless the memory is short. Nothing of the box's data changes.
func (h *Channels) startVavooProxy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.vavooHere(ctx) {
		httpx.WriteError(w, r, http.StatusConflict, "vavoo_unavailable", "the Vavoo addon is not on this machine")
		return
	}
	if h.lowMemory() {
		httpx.WriteError(w, r, http.StatusConflict, "vavoo_low_memory", "not enough free memory to start the proxy")
		return
	}
	if err := h.Vavoo.Ensure(ctx); err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "vavoo_not_started", "the proxy did not start")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.vavooStatus(ctx))
}
