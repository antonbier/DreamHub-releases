package hubs

import (
	"context"
	"errors"
	"path"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// What the Netcast plugin keeps of the sources it has loaded, in
// /data/Netcast/server, is read by internal/iptvprovider (netcast_lists.go),
// where the Netcast provider lives; these are the names the hubs use for it.

var errNetcastUnsupported = iptvprovider.ErrNetcastUnsupported

const (
	netcastVavooID    = iptvprovider.NetcastVavooID
	netcastVavooFile  = iptvprovider.NetcastVavooFile
	netcastVavooProxy = iptvprovider.NetcastVavooProxy
	netcastSamsungID  = iptvprovider.NetcastSamsungID
	netcastPlutoID    = iptvprovider.NetcastPlutoID
	netcastCacheDir   = iptvprovider.NetcastCacheDir
)

var netcastIDPattern = iptvprovider.NetcastIDPattern

func netcastCachedList(ctx context.Context, rd webcontrol.BoxFileReader, id string) (*iptv.Playlist, error) {
	return iptvprovider.NetcastCachedList(ctx, rd, id)
}

func netcastVavooList(ctx context.Context, rd webcontrol.BoxFileReader) (*iptv.Playlist, error) {
	return iptvprovider.NetcastVavooList(ctx, rd)
}

// vavooKeepEvery is how often the plugin's Vavoo list is copied into DreamHub's
// own store while it is there.
const vavooKeepEvery = 6 * time.Hour

// vavooList reads Vavoo's list from the plugin's cache on the box and keeps a
// copy; when the plugin's copy has expired (it makes a new one only when its
// Vavoo screen is opened at the TV) the kept copy is used. DreamHub never asks
// Vavoo itself.
func (h *Channels) vavooList(ctx context.Context, rd webcontrol.BoxFileReader) (*iptv.Playlist, error) {
	raw, err := rd.ReadBoxFileMax(ctx, path.Join(iptvprovider.NetcastCacheDir, iptvprovider.NetcastVavooFile), iptvprovider.MaxList)
	key := box.Key(ctx)
	if err == nil {
		pl, perr := iptvprovider.ParseVavooList(raw)
		if perr == nil && h.Store != nil && h.vavooKeptDue(key) {
			_ = h.Store.KeepList(context.WithoutCancel(ctx), key, netcastVavooID, raw, h.now())
		}
		return pl, perr
	}
	if errors.Is(err, webcontrol.ErrNotFound) && h.Store != nil {
		if kept, _, ok, kerr := h.Store.KeptList(ctx, key, netcastVavooID); kerr == nil && ok {
			return iptvprovider.ParseVavooList(kept)
		}
	}
	return nil, err
}

// vavooKeptDue says whether the copy of this box's list is old enough to be made again.
func (h *Channels) vavooKeptDue(key string) bool {
	h.fetchedMu.Lock()
	defer h.fetchedMu.Unlock()
	if h.vavooKeptAt == nil {
		h.vavooKeptAt = map[string]time.Time{}
	}
	if t, ok := h.vavooKeptAt[key]; ok && h.now().Sub(t) < vavooKeepEvery {
		return false
	}
	h.vavooKeptAt[key] = h.now()
	return true
}

func parseNetcastPlaylist(id string, raw []byte) (*iptv.Playlist, error) {
	return iptvprovider.ParseNetcastPlaylist(id, raw)
}
