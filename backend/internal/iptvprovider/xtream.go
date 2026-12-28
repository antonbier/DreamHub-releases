package iptvprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
)

// ErrLogin: the server answered but did not accept the user name and password.
var ErrLogin = errors.New("iptvprovider: the login was not accepted")

// xtreamMaxBytes caps one player_api answer; a provider's live list can be
// well beyond the 8 MB of a playlist.
const xtreamMaxBytes = 32 << 20

// Xtream is a provider speaking the Xtream Codes player_api.php interface,
// live TV only (docs/archive/IPTV_PLAN.md, decision 8). The calls used are the
// published ones: player_api.php with username and password (user_info.auth),
// action=get_live_categories and action=get_live_streams; the stream address
// is built as <host>/live/<user>/<password>/<stream_id>.ts.
type Xtream struct {
	f    *iptv.Fetcher
	host string // scheme://host[:port][/path], no trailing slash, no login
	user string
	pass string
}

// NewXtream returns the provider for host with the given login. host is
// taken as is; FromRecord is the checked way in.
func NewXtream(f *iptv.Fetcher, host, user, pass string) *Xtream {
	return &Xtream{f: f, host: strings.TrimRight(host, "/"), user: user, pass: pass}
}

func (x *Xtream) Kind() string { return KindXtream }

func (x *Xtream) Info() Info {
	return Info{Kind: KindXtream, DisplayURL: x.host, WithLogin: true}
}

// api returns the URL of one player_api call; the login is in its query, so
// the address must never be shown or logged.
func (x *Xtream) api(action string, extra ...string) string {
	q := url.Values{}
	q.Set("username", x.user)
	q.Set("password", x.pass)
	if action != "" {
		q.Set("action", action)
	}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return x.host + "/player_api.php?" + q.Encode()
}

// streamURL is the live stream address of one stream id.
func (x *Xtream) streamURL(id string) string {
	return x.host + "/live/" + url.PathEscape(x.user) + "/" + url.PathEscape(x.pass) + "/" + url.PathEscape(id) + ".ts"
}

// Check calls player_api.php without an action: user_info.auth must be 1.
func (x *Xtream) Check(ctx context.Context) error {
	body, err := x.f.FetchLimited(ctx, x.api(""), xtreamMaxBytes)
	if err != nil {
		return err
	}
	var r struct {
		UserInfo struct {
			Auth   flex   `json:"auth"`
			Status string `json:"status"`
		} `json:"user_info"`
	}
	if json.Unmarshal(body, &r) != nil {
		return iptv.ErrNotPlaylist
	}
	if r.UserInfo.Auth != "1" {
		return ErrLogin
	}
	if s := strings.ToLower(r.UserInfo.Status); s != "" && s != "active" {
		return ErrLogin
	}
	return nil
}

func (x *Xtream) Groups(ctx context.Context) ([]Group, error) {
	chs, err := x.Channels(ctx)
	if err != nil {
		return nil, err
	}
	return groupsOf(chs), nil
}

// Channels reads the live categories and the live streams. A stream with no
// stream_id has no identity or address and is left out.
func (x *Xtream) Channels(ctx context.Context) ([]Channel, error) {
	if err := x.Check(ctx); err != nil {
		return nil, err
	}
	var cats []struct {
		ID   flex   `json:"category_id"`
		Name string `json:"category_name"`
	}
	if err := x.list(ctx, x.api("get_live_categories"), &cats); err != nil {
		return nil, err
	}
	names := make(map[string]string, len(cats))
	for _, c := range cats {
		names[string(c.ID)] = strings.TrimSpace(c.Name)
	}
	var streams []struct {
		Name  string `json:"name"`
		ID    flex   `json:"stream_id"`
		Icon  string `json:"stream_icon"`
		Epg   string `json:"epg_channel_id"`
		Cat   flex   `json:"category_id"`
		Kind  string `json:"stream_type"`
		Radio flex   `json:"is_radio"`
	}
	if err := x.list(ctx, x.api("get_live_streams"), &streams); err != nil {
		return nil, err
	}
	out := make([]Channel, 0, len(streams))
	for _, s := range streams {
		if s.ID == "" {
			continue
		}
		out = append(out, Channel{
			ID: "x:" + string(s.ID), Name: iptv.CleanText(s.Name), Group: iptv.CleanText(names[string(s.Cat)]),
			Logo: s.Icon, GuideID: strings.TrimSpace(s.Epg), Radio: s.Radio == "1",
			Streams: []Stream{{URL: x.streamURL(string(s.ID))}},
		})
	}
	return out, nil
}

// list decodes a JSON array answer; some servers answer false or {} for an
// empty list, which is an empty list.
func (x *Xtream) list(ctx context.Context, u string, into any) error {
	body, err := x.f.FetchLimited(ctx, u, xtreamMaxBytes)
	if err != nil {
		return err
	}
	if t := strings.TrimSpace(string(body)); !strings.HasPrefix(t, "[") {
		return nil
	}
	if json.Unmarshal(body, into) != nil {
		return iptv.ErrNotPlaylist
	}
	return nil
}

// Streams: the address is built from the login, nothing is resolved.
func (x *Xtream) Streams(_ context.Context, ch Channel) ([]Stream, error) {
	return ch.Streams, nil
}

// Guide asks for one channel's programme on demand (action=get_simple_data_table
// with the stream id; the titles come Base64-encoded, the times as Unix
// seconds in start_timestamp / stop_timestamp). Nothing is held for the whole
// account. A channel the server has no listing for is ErrNoGuide.
func (x *Xtream) Guide(ctx context.Context, ch Channel, from, to time.Time) ([]Programme, error) {
	id := strings.TrimPrefix(ch.ID, "x:")
	if id == "" || id == ch.ID {
		return nil, ErrNoGuide
	}
	body, err := x.f.FetchLimited(ctx, x.api("get_simple_data_table", "stream_id", id), xtreamMaxBytes)
	if err != nil {
		return nil, err
	}
	var r struct {
		Listings []struct {
			Title string `json:"title"`
			Start flex   `json:"start_timestamp"`
			Stop  flex   `json:"stop_timestamp"`
		} `json:"epg_listings"`
	}
	if t := strings.TrimSpace(string(body)); !strings.HasPrefix(t, "{") {
		return nil, ErrNoGuide
	}
	if json.Unmarshal(body, &r) != nil {
		return nil, iptv.ErrNotPlaylist
	}
	var out []Programme
	for _, l := range r.Listings {
		s, e := unixOf(l.Start), unixOf(l.Stop)
		if s.IsZero() || e.IsZero() || !e.After(s) || e.Before(from) || s.After(to) {
			continue
		}
		out = append(out, Programme{Title: xtreamTitle(l.Title), Start: s, End: e})
	}
	if len(out) == 0 {
		return nil, ErrNoGuide
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func unixOf(f flex) time.Time {
	n, err := strconv.ParseInt(string(f), 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

// xtreamTitle decodes a Base64 title; a title that is not Base64 is taken as
// it came.
func xtreamTitle(s string) string {
	s = strings.TrimSpace(s)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && utf8.Valid(b) && len(b) > 0 {
		return strings.TrimSpace(string(b))
	}
	return s
}

// XMLTVURL is the address of the account's whole-guide file (xmltv.php). It
// carries the login, so it stays on the server: the page knows the file only
// by the opaque handle of a guide source.
func (x *Xtream) XMLTVURL() string {
	q := url.Values{}
	q.Set("username", x.user)
	q.Set("password", x.pass)
	return x.host + "/xmltv.php?" + q.Encode()
}

// flex reads a JSON string or number (Xtream servers use both for ids and
// flags) as text; null, false and anything else become "".
type flex string

func (f *flex) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	switch {
	case s == "null" || s == "false" || s == "":
		*f = ""
	case s == "true":
		*f = "1"
	case s[0] == '"':
		var v string
		if json.Unmarshal(b, &v) != nil {
			return nil
		}
		*f = flex(strings.TrimSpace(v))
	default:
		var n json.Number
		if json.Unmarshal(b, &n) != nil {
			return nil
		}
		if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			*f = flex(strconv.FormatInt(i, 10))
		}
	}
	return nil
}

// XtreamConfig is what a stored Xtream provider keeps. It holds the login and
// is never returned, shown or logged. XMLTV: the account's xmltv.php is also
// offered as a guide file (off until a person turns it on).
type XtreamConfig struct {
	Host     string `json:"host"`
	Username string `json:"username"`
	Password string `json:"password"`
	XMLTV    bool   `json:"xmltv,omitempty"`
}

// ParseXtreamConfig reads and checks a stored config: an http(s) host with no
// login in it, and a user name and password of their own. Host comes back
// normalised.
func ParseXtreamConfig(config string) (XtreamConfig, error) {
	var c XtreamConfig
	if err := json.Unmarshal([]byte(config), &c); err != nil {
		return c, errors.New("iptvprovider: unreadable xtream config")
	}
	host, ok := NormalizeXtreamHost(c.Host)
	if !ok || c.Username == "" || c.Password == "" {
		return c, errors.New("iptvprovider: xtream needs a host, a user name and a password")
	}
	c.Host = host
	return c, nil
}

func (c XtreamConfig) JSON() string {
	b, _ := json.Marshal(c)
	return string(b)
}

func xtreamFromConfig(f *iptv.Fetcher, config string) (Provider, error) {
	c, err := ParseXtreamConfig(config)
	if err != nil {
		return nil, err
	}
	return NewXtream(f, c.Host, c.Username, c.Password), nil
}

// NormalizeXtreamHost returns the host as scheme://host[:port][/path] with no
// trailing slash; a bare host:port is read as http. It refuses anything but
// http(s), and an address that carries a login, query or fragment (the login
// has its own fields).
func NormalizeXtreamHost(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		if strings.HasPrefix(raw, "/") || strings.Contains(raw, ":") && !strings.Contains(strings.SplitN(raw, "/", 2)[0], ":") {
			return "", false // "//h", "javascript:alert(1)"
		}
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host + strings.TrimRight(u.Path, "/"), true
}
