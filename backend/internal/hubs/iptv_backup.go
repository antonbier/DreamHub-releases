package hubs

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// IPTVBackup is the backup section "iptv": every profile's favourites and
// folders of the IPTV hub on the box of the request (docs/archive/IPTV_PLAN.md; found
// missing from the backup in step I1.1, they are the only thing a person has
// put into the page). Profiles are keyed by name, not id (ids differ between
// boxes). A favourite of a stored provider carries the provider's kind and
// shown address, not its id, so it finds the provider again on a restored
// box; provider settings themselves — which may hold a login — are not in the
// backup, and a favourite whose provider is not there is skipped on restore.
// Restoring only adds: nothing a profile has now is removed or moved.
type IPTVBackup struct {
	Store *store.Store
}

const (
	iptvBackupSectionID = "iptv"
	iptvBackupItem      = "favourites"
	iptvBackupMatching  = "matching"
	iptvBackupLinks     = "links"
	iptvBackupSources   = "sources"
	iptvBackupVersion   = 1
	iptvBackupFieldMax  = 600 // a name, key or address longer than this is not ours
)

type iptvBackupPayload struct {
	Version  int                 `json:"version"`
	Profiles []iptvBackupProfile `json:"profiles"`
	// Splits are the channels a person took out of "the same channel from
	// several sources" on this box (item "matching"); a file from before them
	// has none.
	Splits []iptvBackupSplit `json:"splits,omitempty"`
	// Links are the bouquets folders were made into (item "links"). Which
	// channels were put there is not kept: after a restore the folder reads the
	// bouquet again and offers what differs.
	Links []iptvBackupLink `json:"links,omitempty"`
	// Sources are the place, visibility and audience of each source (item "sources").
	Sources []iptvBackupSource `json:"sources,omitempty"`
}

type iptvBackupSource struct {
	Provider string   `json:"provider"` // as in iptvBackupFavourite
	Position int      `json:"position"`
	Hidden   bool     `json:"hidden,omitempty"`
	Profiles []string `json:"profiles,omitempty"` // by name; empty: every profile
}

type iptvBackupLink struct {
	Profile     string `json:"profile"`
	Folder      string `json:"folder"`
	BouquetRef  string `json:"bouquetRef"`
	BouquetName string `json:"bouquetName"`
	Kind        string `json:"kind"`
}

type iptvBackupSplit struct {
	Provider string `json:"provider"` // as in iptvBackupFavourite
	Channel  string `json:"channel"`
}

type iptvBackupProfile struct {
	Name       string                `json:"name"`
	Folders    []string              `json:"folders"`
	Favourites []iptvBackupFavourite `json:"favourites"`
}

type iptvBackupFavourite struct {
	// Provider is "netcast:<source id>" or "<kind>:<shown address>" of a
	// stored provider.
	Provider string `json:"provider"`
	Channel  string `json:"channel"`
	Name     string `json:"name"`
	Folder   string `json:"folder,omitempty"` // by name; empty is "No folder"
}

func (b *IPTVBackup) ID() string { return iptvBackupSectionID }

func (b *IPTVBackup) payload(ctx context.Context) (iptvBackupPayload, error) {
	out := iptvBackupPayload{Version: iptvBackupVersion, Profiles: []iptvBackupProfile{}}
	users, err := b.Store.Users(ctx)
	if err != nil {
		return out, err
	}
	providers, err := b.Store.IPTVProviders(ctx)
	if err != nil {
		return out, err
	}
	byRef := map[string]string{}
	for _, p := range providers {
		byRef["p:"+strconv.FormatInt(p.ID, 10)] = p.Kind + ":" + p.DisplayURL
	}
	for _, u := range users {
		folders, err := b.Store.IPTVFolders(ctx, u.ID)
		if err != nil {
			return out, err
		}
		favs, err := b.Store.IPTVFavourites(ctx, u.ID)
		if err != nil {
			return out, err
		}
		if len(folders) == 0 && len(favs) == 0 {
			continue
		}
		links, err := b.Store.IPTVFolderLinks(ctx, u.ID)
		if err != nil {
			return out, err
		}
		for _, f := range folders {
			if l, ok := links[f.ID]; ok {
				out.Links = append(out.Links, iptvBackupLink{Profile: u.Name, Folder: f.Name, BouquetRef: l.BouquetRef, BouquetName: l.BouquetName, Kind: l.Kind})
			}
		}
		pr := iptvBackupProfile{Name: u.Name, Folders: []string{}, Favourites: []iptvBackupFavourite{}}
		name := map[int64]string{}
		for _, f := range folders {
			pr.Folders = append(pr.Folders, f.Name)
			name[f.ID] = f.Name
		}
		for _, f := range favs {
			prov := f.Provider
			if strings.HasPrefix(prov, "p:") {
				key, ok := byRef[prov]
				if !ok {
					continue // its provider is gone; nothing to find it by
				}
				prov = key
			}
			pr.Favourites = append(pr.Favourites, iptvBackupFavourite{Provider: prov, Channel: f.Channel, Name: f.Name, Folder: name[f.FolderID]})
		}
		out.Profiles = append(out.Profiles, pr)
	}
	splits, err := b.Store.IPTVSplits(ctx)
	if err != nil {
		return out, err
	}
	for _, x := range splits {
		prov := x.Provider
		if strings.HasPrefix(prov, "p:") {
			key, ok := byRef[prov]
			if !ok {
				continue
			}
			prov = key
		}
		out.Splits = append(out.Splits, iptvBackupSplit{Provider: prov, Channel: x.Channel})
	}
	settings, err := b.Store.IPTVSourceSettings(ctx)
	if err != nil {
		return out, err
	}
	name := map[int64]string{}
	for _, u := range users {
		name[u.ID] = u.Name
	}
	refs := make([]string, 0, len(settings))
	for ref := range settings {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for _, ref := range refs {
		c := settings[ref]
		prov := ref
		if strings.HasPrefix(ref, "p:") {
			key, ok := byRef[ref]
			if !ok {
				continue
			}
			prov = key
		}
		src := iptvBackupSource{Provider: prov, Position: c.Position, Hidden: c.Hidden}
		for _, id := range c.Profiles {
			if n, ok := name[id]; ok {
				src.Profiles = append(src.Profiles, n)
			}
		}
		out.Sources = append(out.Sources, src)
	}
	return out, nil
}

func (b *IPTVBackup) Items(ctx context.Context) ([]BackupItem, error) {
	p, err := b.payload(ctx)
	if err != nil {
		return nil, err
	}
	items := []BackupItem{}
	if len(p.Profiles) > 0 {
		raw, _ := json.Marshal(iptvBackupPayload{Version: p.Version, Profiles: p.Profiles})
		items = append(items, BackupItem{ID: iptvBackupItem, Name: "IPTV favourites and folders", SizeBytes: int64(len(raw)), DefaultIncluded: true})
	}
	if len(p.Splits) > 0 {
		raw, _ := json.Marshal(p.Splits)
		items = append(items, BackupItem{ID: iptvBackupMatching, Name: "IPTV channels told apart by hand", SizeBytes: int64(len(raw)), DefaultIncluded: true})
	}
	if len(p.Links) > 0 {
		raw, _ := json.Marshal(p.Links)
		items = append(items, BackupItem{ID: iptvBackupLinks, Name: "IPTV folders linked to their bouquets", SizeBytes: int64(len(raw)), DefaultIncluded: true})
	}
	if len(p.Sources) > 0 {
		raw, _ := json.Marshal(p.Sources)
		items = append(items, BackupItem{ID: iptvBackupSources, Name: "IPTV sources: order, hidden, who sees them", SizeBytes: int64(len(raw)), DefaultIncluded: true})
	}
	return items, nil // nothing starred or split yet: nothing to offer
}

func (b *IPTVBackup) Export(ctx context.Context, itemIDs []string) (json.RawMessage, error) {
	p, err := b.payload(ctx)
	if err != nil {
		return nil, err
	}
	if itemIDs != nil {
		favs, match, links, sources := false, false, false, false
		for _, id := range itemIDs {
			sources = sources || id == iptvBackupSources
			favs = favs || id == iptvBackupItem
			match = match || id == iptvBackupMatching
			links = links || id == iptvBackupLinks
		}
		if !links {
			p.Links = nil
		}
		if !favs {
			p.Profiles = []iptvBackupProfile{}
		}
		if !match {
			p.Splits = nil
		}
		if !sources {
			p.Sources = nil
		}
	}
	return json.Marshal(p)
}

// Restore adds the favourites and folders of the profiles that exist by name
// on this DreamHub. What a file holds that does not fit (an unknown profile, a
// provider this box does not have, an over-long field) is skipped, never an error.
func (b *IPTVBackup) Restore(ctx context.Context, data json.RawMessage) error {
	var in iptvBackupPayload
	if err := json.Unmarshal(data, &in); err != nil || in.Version != iptvBackupVersion {
		return nil // a payload from another format is not ours to restore
	}
	providers, err := b.Store.IPTVProviders(ctx)
	if err != nil {
		return err
	}
	byKey := map[string]string{}
	for _, p := range providers {
		byKey[p.Kind+":"+p.DisplayURL] = "p:" + strconv.FormatInt(p.ID, 10)
	}
	ok := func(s string) bool { return s != "" && len(s) <= iptvBackupFieldMax }
	for _, x := range in.Splits {
		if !ok(x.Provider) || !ok(x.Channel) {
			continue
		}
		prov := x.Provider
		if !strings.HasPrefix(prov, "netcast:") {
			mapped, found := byKey[prov]
			if !found {
				continue
			}
			prov = mapped
		}
		if err := b.Store.SetIPTVSplit(ctx, prov, x.Channel, true); err != nil {
			return err
		}
	}
	for _, pr := range in.Profiles {
		u, err := b.Store.UserByName(ctx, pr.Name)
		if err != nil {
			continue
		}
		folderID := map[string]int64{}
		existing, err := b.Store.IPTVFolders(ctx, u.ID)
		if err != nil {
			return err
		}
		for _, f := range existing {
			folderID[f.Name] = f.ID
		}
		ensure := func(name string) (int64, bool) {
			if id, ok := folderID[name]; ok {
				return id, true
			}
			f, err := b.Store.CreateIPTVFolder(ctx, u.ID, name)
			if err != nil {
				return 0, false
			}
			folderID[name] = f.ID
			return f.ID, true
		}
		for _, name := range pr.Folders {
			if ok(name) {
				ensure(name)
			}
		}
		for _, f := range pr.Favourites {
			if !ok(f.Provider) || !ok(f.Channel) || len(f.Name) > iptvBackupFieldMax || len(f.Folder) > iptvBackupFieldMax {
				continue
			}
			prov := f.Provider
			if !strings.HasPrefix(prov, "netcast:") {
				mapped, found := byKey[prov]
				if !found {
					continue
				}
				prov = mapped
			}
			var folder int64
			if f.Folder != "" {
				if id, ok := ensure(f.Folder); ok {
					folder = id
				}
			}
			if err := b.Store.AddIPTVFavourite(ctx, u.ID, store.IPTVFavourite{Provider: prov, Channel: f.Channel, Name: f.Name, FolderID: folder}); err != nil {
				return err
			}
		}
	}
	if len(in.Sources) > 0 {
		have, err := b.Store.IPTVSourceSettings(ctx)
		if err != nil {
			return err
		}
		var put []store.IPTVSourceSetting
		for _, x := range in.Sources {
			if !ok(x.Provider) || len(x.Profiles) > 200 {
				continue
			}
			ref := x.Provider
			if !strings.HasPrefix(ref, "netcast:") {
				mapped, found := byKey[ref]
				if !found {
					continue
				}
				ref = mapped
			}
			if _, there := have[ref]; there {
				continue // what the box has now stays
			}
			c := store.IPTVSourceSetting{Ref: ref, Position: x.Position, Hidden: x.Hidden}
			for _, n := range x.Profiles {
				if u, err := b.Store.UserByName(ctx, n); err == nil {
					c.Profiles = append(c.Profiles, u.ID)
				}
			}
			if len(x.Profiles) > 0 && len(c.Profiles) == 0 {
				continue // meant for profiles this DreamHub does not have: not for everyone
			}
			put = append(put, c)
		}
		if len(put) > 0 {
			if err := b.Store.PutIPTVSourceSettings(ctx, put); err != nil {
				return err
			}
		}
	}
	for _, l := range in.Links {
		if !ok(l.Profile) || !ok(l.Folder) || !ok(l.BouquetRef) || len(l.BouquetName) > iptvBackupFieldMax || (l.Kind != "tv" && l.Kind != "radio") {
			continue
		}
		u, err := b.Store.UserByName(ctx, l.Profile)
		if err != nil {
			continue
		}
		folders, err := b.Store.IPTVFolders(ctx, u.ID)
		if err != nil {
			return err
		}
		for _, f := range folders {
			if f.Name != l.Folder {
				continue
			}
			if _, err := b.Store.IPTVFolderLink(ctx, u.ID, f.ID); err == nil {
				break // what the profile has now stays
			}
			link := store.IPTVFolderLink{BouquetRef: l.BouquetRef, BouquetName: l.BouquetName, Kind: l.Kind}
			if err := b.Store.SaveIPTVFolderLink(ctx, u.ID, f.ID, f.Name, link, nil, nil); err != nil {
				return err
			}
			break
		}
	}
	return nil
}
