// Package immich is a small read-only client of an Immich photo server
// (docs/PLAN_TV.md, stage 7): the albums, the pictures of one album and the
// resized picture of an asset, for the TV's slideshow. Nothing is written to
// Immich. The API key travels in the `x-api-key` header, never in a URL, so
// it cannot end up in a log line or an error text.
//
// Immich is optional and often not always on (CLAUDE.md): callers cache what
// they read and degrade to the cache when the server does not answer.
package immich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// Conn is one server: its base URL and the API key.
type Conn struct {
	URL    string
	APIKey string
	// HTTP is the client to use (a default with a timeout when nil).
	HTTP *http.Client
}

// Errors the callers tell apart.
var (
	ErrNotConfigured = errors.New("immich: not set up")
	ErrUnauthorized  = errors.New("immich: the key was refused")
	ErrUnreachable   = errors.New("immich: the server does not answer")
	ErrNotFound      = errors.New("immich: not found")
)

// Limits: a single answer is read only up to these many bytes.
const (
	maxJSON  = 8 << 20
	maxImage = 12 << 20
)

// Configured says whether the server and the key are both there.
func (c Conn) Configured() bool { return c.base() != "" && strings.TrimSpace(c.APIKey) != "" }

// base is the server's API root without a trailing slash ("" when the
// address is not an http(s) one).
func (c Conn) base() string {
	u, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return strings.TrimRight(u.String(), "/")
}

func (c Conn) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// Album is one album of the server.
type Album struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	// Cover is the asset id of the album's picture ("" when it has none).
	Cover string `json:"cover,omitempty"`
	// Start and End are the first and last day of the pictures, Unix seconds
	// (0 when the server says none).
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

// Asset is one picture of an album (videos are left out).
type Asset struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Taken is when the picture was taken, Unix seconds (0 unknown).
	Taken int64 `json:"taken,omitempty"`
}

// ValidID says whether s may be an asset or album id: Immich uses UUIDs.
// Anything else never reaches a URL path.
var idRe = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// ValidID reports whether s is shaped like an Immich id.
func ValidID(s string) bool { return idRe.MatchString(s) }

func (c Conn) get(ctx context.Context, path string, limit int64) ([]byte, http.Header, error) {
	return c.do(ctx, http.MethodGet, path, nil, limit)
}

// post sends a JSON body; it is used only by the search that lists an album's
// pictures (a read, nothing is written to Immich).
func (c Conn) post(ctx context.Context, path string, body []byte, limit int64) ([]byte, http.Header, error) {
	return c.do(ctx, http.MethodPost, path, body, limit)
}

func (c Conn) do(ctx context.Context, method, path string, body []byte, limit int64) ([]byte, http.Header, error) {
	base := c.base()
	if base == "" || strings.TrimSpace(c.APIKey) == "" {
		return nil, nil, ErrNotConfigured
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return nil, nil, ErrNotConfigured
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("x-api-key", strings.TrimSpace(c.APIKey))
	req.Header.Set("Accept", "application/json, image/*")
	resp, err := c.client().Do(req)
	if err != nil {
		// err can carry the URL; the key is not in it, but keep the text out.
		return nil, nil, ErrUnreachable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, nil, ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return nil, nil, ErrNotFound
	case resp.StatusCode/100 != 2:
		return nil, nil, fmt.Errorf("%w: status %d", ErrUnreachable, resp.StatusCode)
	}
	b, err := io.ReadAll(httpx.CapReader(resp.Body, limit))
	if err != nil {
		return nil, nil, ErrUnreachable
	}
	return b, resp.Header, nil
}

// Ping checks the server and the key (one cheap authenticated call).
func (c Conn) Ping(ctx context.Context) error {
	_, _, err := c.get(ctx, "/api/albums?shared=false", maxJSON)
	return err
}

type rawAlbum struct {
	ID        string `json:"id"`
	Name      string `json:"albumName"`
	Count     int    `json:"assetCount"`
	Thumbnail string `json:"albumThumbnailAssetId"`
	Start     string `json:"startDate"`
	End       string `json:"endDate"`
}

func unix(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// Albums lists the albums, own and shared, newest picture first.
func (c Conn) Albums(ctx context.Context) ([]Album, error) {
	var out []Album
	seen := map[string]bool{}
	for _, q := range []string{"", "?shared=true"} {
		b, _, err := c.get(ctx, "/api/albums"+q, maxJSON)
		if err != nil {
			if q != "" && !errors.Is(err, ErrUnauthorized) {
				break // the own albums are enough
			}
			return nil, err
		}
		var raw []rawAlbum
		if json.Unmarshal(b, &raw) != nil {
			return nil, ErrUnreachable
		}
		for _, a := range raw {
			if !ValidID(a.ID) || seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			cover := a.Thumbnail
			if !ValidID(cover) {
				cover = ""
			}
			out = append(out, Album{ID: a.ID, Name: a.Name, Count: a.Count, Cover: cover, Start: unix(a.Start), End: unix(a.End)})
		}
	}
	// Newest first (a stable insertion sort: albums are few).
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].End > out[j-1].End; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// Album reads one album: its name and its pictures in the order the server
// gives them (videos left out).
func (c Conn) Album(ctx context.Context, id string) (Album, []Asset, error) {
	if !ValidID(id) {
		return Album{}, nil, ErrNotFound
	}
	b, _, err := c.get(ctx, "/api/albums/"+id+"?withoutAssets=false", 4*maxJSON)
	if err != nil {
		return Album{}, nil, err
	}
	var raw struct {
		rawAlbum
		Assets []struct {
			ID       string `json:"id"`
			Type     string `json:"type"`
			File     string `json:"originalFileName"`
			Created  string `json:"fileCreatedAt"`
			Archived bool   `json:"isArchived"`
			Trashed  bool   `json:"isTrashed"`
			Exif     *struct {
				Description string `json:"description"`
			} `json:"exifInfo"`
		} `json:"assets"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return Album{}, nil, ErrUnreachable
	}
	al := Album{ID: raw.ID, Name: raw.Name, Count: raw.Count, Start: unix(raw.Start), End: unix(raw.End)}
	var out []Asset
	for _, a := range raw.Assets {
		if !ValidID(a.ID) || !strings.EqualFold(a.Type, "IMAGE") || a.Trashed {
			continue
		}
		title := ""
		if a.Exif != nil {
			title = strings.TrimSpace(a.Exif.Description)
		}
		out = append(out, Asset{ID: a.ID, Title: title, Taken: unix(a.Created)})
	}
	if len(out) == 0 && raw.Count > 0 {
		// Immich 2 no longer lists an album's pictures in the album itself: the search does.
		if found, err := c.albumSearch(ctx, id); err == nil {
			out = found
		}
	}
	al.Count = len(out)
	return al, out, nil
}

// albumSearch lists the pictures of an album through POST /api/search/metadata,
// page by page (at most searchMax pictures).
func (c Conn) albumSearch(ctx context.Context, id string) ([]Asset, error) {
	const searchMax = 1000
	var out []Asset
	page := 1
	for page > 0 && len(out) < searchMax {
		body, _ := json.Marshal(map[string]any{"albumIds": []string{id}, "type": "IMAGE", "size": 250, "page": page, "withDeleted": false, "order": "asc"})
		b, _, err := c.post(ctx, "/api/search/metadata", body, 4*maxJSON)
		if err != nil {
			return out, err
		}
		var res struct {
			Assets struct {
				Items []struct {
					ID      string `json:"id"`
					Type    string `json:"type"`
					Created string `json:"fileCreatedAt"`
					Trashed bool   `json:"isTrashed"`
					Exif    *struct {
						Description string `json:"description"`
					} `json:"exifInfo"`
				} `json:"items"`
				NextPage *string `json:"nextPage"`
			} `json:"assets"`
		}
		if json.Unmarshal(b, &res) != nil {
			return out, ErrUnreachable
		}
		for _, a := range res.Assets.Items {
			if !ValidID(a.ID) || !strings.EqualFold(a.Type, "IMAGE") || a.Trashed {
				continue
			}
			title := ""
			if a.Exif != nil {
				title = strings.TrimSpace(a.Exif.Description)
			}
			out = append(out, Asset{ID: a.ID, Title: title, Taken: unix(a.Created)})
		}
		page = 0
		if res.Assets.NextPage != nil && *res.Assets.NextPage != "" {
			if n, err := strconv.Atoi(*res.Assets.NextPage); err == nil && n > page {
				page = n
			}
		}
	}
	return out, nil
}

// Timeline reads one page of single pictures, newest first, by the day they were taken: the whole library
// (albumIDs nil) or only the pictures of the albums named (an empty non-nil list is no picture). `before` is the
// cursor (Unix seconds, 0 = from the newest): only pictures taken at or before it. `next` is the cursor of the
// following page, 0 when this was the last one; a picture on the cut can come again on the next page (callers
// drop an id they already have).
//
// Several albums are asked one by one and merged: Immich's `albumIds` filter wants a picture in *all* the
// albums named, so one request for every album answers nothing (rc101: the Photos timeline stayed empty).
func (c Conn) Timeline(ctx context.Context, albumIDs []string, before int64, size int) (out []Asset, next int64, err error) {
	if albumIDs != nil && len(albumIDs) == 0 {
		return nil, 0, nil
	}
	sources := albumIDs
	if sources == nil {
		sources = []string{""}
	}
	type part struct {
		assets []Asset
		full   bool
		err    error
	}
	parts := make([]part, len(sources))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, id := range sources {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			parts[i].assets, parts[i].full, parts[i].err = c.timelineOne(ctx, id, before, size)
		}(i, id)
	}
	wg.Wait()
	var firstErr error
	answered, anyFull := 0, false
	seen := map[string]bool{}
	for _, p := range parts {
		if p.err != nil {
			if firstErr == nil {
				firstErr = p.err
			}
			continue
		}
		answered++
		anyFull = anyFull || p.full
		for _, a := range p.assets {
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
	}
	if answered == 0 && firstErr != nil {
		return nil, 0, firstErr
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Taken != out[j].Taken {
			return out[i].Taken > out[j].Taken
		}
		return out[i].ID < out[j].ID
	})
	more := anyFull
	if len(out) > size {
		out, more = out[:size], true
	}
	if more && len(out) > 0 {
		if last := out[len(out)-1].Taken; last > 0 {
			next = last
			if before > 0 && next >= before { // a whole page taken in one second: step past it
				next = before - 1
			}
		}
	}
	return out, next, nil
}

// timelineOne reads the newest pictures of one album (id "" = the whole library) taken at or before `before`.
// full says the answer was a whole page, so older pictures may follow.
func (c Conn) timelineOne(ctx context.Context, id string, before int64, size int) (out []Asset, full bool, err error) {
	req := map[string]any{"type": "IMAGE", "size": size, "page": 1, "withDeleted": false, "order": "desc"}
	if id != "" {
		req["albumIds"] = []string{id}
	}
	if before > 0 {
		req["takenBefore"] = time.Unix(before, 0).UTC().Format("2006-01-02T15:04:05.000Z")
	}
	body, _ := json.Marshal(req)
	b, _, err := c.post(ctx, "/api/search/metadata", body, 4*maxJSON)
	if err != nil {
		return nil, false, err
	}
	var res struct {
		Assets struct {
			Items []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Created  string `json:"fileCreatedAt"`
				Trashed  bool   `json:"isTrashed"`
				Archived bool   `json:"isArchived"`
				Exif     *struct {
					Description string `json:"description"`
				} `json:"exifInfo"`
			} `json:"items"`
			NextPage *string `json:"nextPage"`
		} `json:"assets"`
	}
	if json.Unmarshal(b, &res) != nil {
		return nil, false, ErrUnreachable
	}
	for _, a := range res.Assets.Items {
		if !ValidID(a.ID) || !strings.EqualFold(a.Type, "IMAGE") || a.Trashed || a.Archived {
			continue
		}
		title := ""
		if a.Exif != nil {
			title = strings.TrimSpace(a.Exif.Description)
		}
		out = append(out, Asset{ID: a.ID, Title: title, Taken: unix(a.Created)})
	}
	full = len(res.Assets.Items) >= size || (res.Assets.NextPage != nil && *res.Assets.NextPage != "")
	return out, full, nil
}

// Picture sizes Image serves.
const (
	SizePreview   = "preview"   // about 1440 px, fits a TV
	SizeThumbnail = "thumbnail" // small
)

// Image reads the resized picture of an asset (never the original: it can be
// many megabytes). Returns the bytes and their content type.
func (c Conn) Image(ctx context.Context, id, size string) ([]byte, string, error) {
	if !ValidID(id) {
		return nil, "", ErrNotFound
	}
	if size != SizeThumbnail {
		size = SizePreview
	}
	b, h, err := c.get(ctx, "/api/assets/"+id+"/thumbnail?size="+size, maxImage)
	if err != nil {
		return nil, "", err
	}
	ct := h.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		ct = "image/jpeg"
	}
	return b, ct, nil
}
