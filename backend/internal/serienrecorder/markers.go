package serienrecorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Marker writes. Facts: ARCHITECTURE.md, "SerienRecorder marker write
// routes" (read from the plugin source, API 2.12). In short:
//
//   - changemarkerstatus (GET, fsid) *toggles* the marker's active bit and
//     answers true even for an unknown fsid, so SetActive reads the markers
//     first, calls only when the state differs and reads again to verify;
//   - createmarker / deletemarker (POST, JSON) have no dry run and no undo;
//   - every answer is HTTP 200 {status, payload}; a failure is status false.
//
// Only API version SupportedAPI is known, so a write on any other version is
// refused (ErrUnsupportedAPI) rather than guessed.

// SupportedAPI is the one plugin API version the writes were read from.
const SupportedAPI = "2.12"

var (
	// ErrUnsupportedAPI: the plugin's API version is not one the writes were
	// checked against.
	ErrUnsupportedAPI = errors.New("serienrecorder: marker writes are only known for API " + SupportedAPI)
	// ErrRefused: the plugin answered status false (for example, the marker
	// exists already).
	ErrRefused = errors.New("serienrecorder: the plugin refused the change")
	// ErrNotVerified: the plugin said done, but the markers did not change.
	ErrNotVerified = errors.New("serienrecorder: the plugin said done, but the marker did not change")
	// ErrUnknownMarker: no marker with that fsid.
	ErrUnknownMarker = errors.New("serienrecorder: no such marker")
)

// NewMarker is what createmarker takes. The plugin does nothing without FSID.
type NewMarker struct {
	WLID string `json:"wlid"`
	Name string `json:"name"`
	Info string `json:"info"`
	FSID string `json:"fsid"`
}

// SeriesHit is one result of searchseries (ARCHITECTURE.md, "searchseries"):
// exactly what createmarker takes, plus the marker flag.
type SeriesHit struct {
	Name     string `json:"name"`
	Info     string `json:"info"`
	Subtitle string `json:"subtitle,omitempty"`
	WLID     string `json:"wlid"`
	FSID     string `json:"fsid"`
	// Marker: 0 none, 1 a marker active on this box, 2 a paused one.
	Marker int `json:"marker"`
}

// SeriesSearch is a page of results; Next is the start of the next page, 0
// when nothing follows.
type SeriesSearch struct {
	Hits []SeriesHit `json:"hits"`
	Next int         `json:"next"`
}

// SearchSeries is GET searchseries?searchTerm=&start=. The plugin answers an
// empty list for a failure of its own server too, so an empty list does not
// prove "nothing found".
func (c *HTTPClient) SearchSeries(ctx context.Context, term string, start int) (SeriesSearch, error) {
	var env struct {
		Status  bool `json:"status"`
		Payload struct {
			NextOffset    int `json:"nextOffset"`
			SearchResults []struct {
				Name     string `json:"name"`
				Info     string `json:"info"`
				Subtitle string `json:"subtitle"`
				WLID     any    `json:"wlid"`
				FSID     string `json:"fsid"`
				Flag     int    `json:"flag"`
			} `json:"searchResults"`
		} `json:"payload"`
	}
	q := url.Values{"searchTerm": {term}, "start": {strconv.Itoa(start)}}
	if err := c.getJSON(ctx, "/serienrecorderapi/searchseries?"+q.Encode(), &env); err != nil {
		return SeriesSearch{}, err
	}
	if !env.Status {
		return SeriesSearch{}, ErrRefused
	}
	out := SeriesSearch{Next: env.Payload.NextOffset, Hits: []SeriesHit{}}
	for _, r := range env.Payload.SearchResults {
		if r.FSID == "" {
			continue // createmarker does nothing without it
		}
		out.Hits = append(out.Hits, SeriesHit{Name: r.Name, Info: r.Info, Subtitle: r.Subtitle, WLID: fmt.Sprint(r.WLID), FSID: r.FSID, Marker: r.Flag})
	}
	return out, nil
}

// DeleteMarker is what deletemarker takes; RemoveTimer also removes the
// marker's timers.
type DeleteMarker struct {
	FSID        string `json:"fsid"`
	Name        string `json:"name"`
	Info        string `json:"info"`
	RemoveTimer bool   `json:"removeTimer"`
}

type statusEnvelope struct {
	Status bool `json:"status"`
}

func (e statusEnvelope) err() error {
	if !e.Status {
		return ErrRefused
	}
	return nil
}

func (c *HTTPClient) ToggleMarker(ctx context.Context, fsid string) error {
	if fsid == "" {
		return ErrUnknownMarker
	}
	var env statusEnvelope
	if err := c.getJSON(ctx, "/serienrecorderapi/changemarkerstatus?"+url.Values{"fsid": {fsid}}.Encode(), &env); err != nil {
		return err
	}
	return env.err()
}

func (c *HTTPClient) CreateMarker(ctx context.Context, m NewMarker) error {
	if m.FSID == "" {
		return fmt.Errorf("serienrecorder: a marker needs an fsid")
	}
	body, _ := json.Marshal(m)
	var env statusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/serienrecorderapi/createmarker", body, &env); err != nil {
		return err
	}
	return env.err()
}

func (c *HTTPClient) DeleteMarker(ctx context.Context, m DeleteMarker) error {
	if m.FSID == "" {
		return ErrUnknownMarker
	}
	body, _ := json.Marshal(m)
	var env statusEnvelope
	if err := c.doJSON(ctx, http.MethodPost, "/serienrecorderapi/deletemarker", body, &env); err != nil {
		return err
	}
	return env.err()
}

// CheckWritable returns ErrUnsupportedAPI unless the plugin reports the API
// version the writes are known for.
func CheckWritable(ctx context.Context, c Client) error {
	info, err := c.Info(ctx)
	if err != nil {
		return err
	}
	if info.APIVersion != SupportedAPI {
		return ErrUnsupportedAPI
	}
	return nil
}

// FindMarker returns the marker with this fsid.
func FindMarker(ms []Marker, fsid string) (Marker, bool) {
	for _, m := range ms {
		if m.FSID == fsid {
			return m, true
		}
	}
	return Marker{}, false
}

// SetActive makes the marker active or paused and verifies it. It toggles
// only when the state differs (the route has no "set" form), and reads the
// markers again afterwards. changed is false when nothing had to be done.
func SetActive(ctx context.Context, c Client, fsid string, active bool) (changed bool, err error) {
	if err := CheckWritable(ctx, c); err != nil {
		return false, err
	}
	ms, err := c.Markers(ctx)
	if err != nil {
		return false, err
	}
	m, ok := FindMarker(ms, fsid)
	if !ok {
		return false, ErrUnknownMarker // the route would say "true" and do nothing
	}
	if m.Active == active {
		return false, nil
	}
	if err := c.ToggleMarker(ctx, fsid); err != nil {
		return false, err
	}
	after, err := c.Markers(ctx)
	if err != nil {
		return true, err
	}
	if m, ok := FindMarker(after, fsid); !ok || m.Active != active {
		return true, ErrNotVerified
	}
	return true, nil
}

// Create adds a marker and verifies that it is there afterwards.
func Create(ctx context.Context, c Client, m NewMarker) error {
	if err := CheckWritable(ctx, c); err != nil {
		return err
	}
	ms, err := c.Markers(ctx)
	if err != nil {
		return err
	}
	if _, ok := FindMarker(ms, m.FSID); ok {
		return ErrRefused // exists already; the plugin would say status false
	}
	if err := c.CreateMarker(ctx, m); err != nil {
		return err
	}
	after, err := c.Markers(ctx)
	if err != nil {
		return err
	}
	if _, ok := FindMarker(after, m.FSID); !ok {
		return ErrNotVerified
	}
	return nil
}

// Remove deletes the marker and verifies that it is gone.
func Remove(ctx context.Context, c Client, m DeleteMarker) error {
	if err := CheckWritable(ctx, c); err != nil {
		return err
	}
	ms, err := c.Markers(ctx)
	if err != nil {
		return err
	}
	if _, ok := FindMarker(ms, m.FSID); !ok {
		return ErrUnknownMarker // the route says true for anything
	}
	if err := c.DeleteMarker(ctx, m); err != nil {
		return err
	}
	after, err := c.Markers(ctx)
	if err != nil {
		return err
	}
	if _, ok := FindMarker(after, m.FSID); ok {
		return ErrNotVerified
	}
	return nil
}
