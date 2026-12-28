package extdecl

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// The ICS source (docs/PLAN_TV.md, stage 6): a source with `"format": "ics"`
// reads an iCalendar feed and keeps the events inside a window around now as
// one field, `events`. Only what a calendar page needs is read: the start,
// the end, whole-day or not, and the title. Recurrences are expanded for the
// plain cases (DAILY, WEEKLY with BYDAY, MONTHLY, YEARLY with INTERVAL, COUNT,
// UNTIL, EXDATE); anything fancier shows its first occurrence only. The feed
// is data: nothing in it is run, every text is shown as plain text.

// ICS limits.
const (
	MaxICSEvents   = 400 // events kept per source
	MaxICSTitle    = 120 // runes of a title
	icsDaysBefore  = 31
	icsDaysAfter   = 120
	icsMaxSteps    = 2000 // iterations of one recurrence
	icsDefaultSpan = time.Hour
)

// ICSEvent is one occurrence inside the window, in Unix seconds (UTC).
type ICSEvent struct {
	Start  int64
	End    int64
	AllDay bool
	Title  string
}

// Fields is the event as a source field value.
func (e ICSEvent) Fields() map[string]any {
	return map[string]any{"start": e.Start, "end": e.End, "allDay": e.AllDay, "title": e.Title}
}

type icsProp struct {
	name   string
	params map[string]string
	value  string
}

// ParseICS reads a calendar and returns the occurrences that touch the window
// [now - 31 days, now + 120 days), oldest first, at most MaxICSEvents. loc is
// the zone of floating times and whole days. Unreadable events are skipped.
func ParseICS(body string, now time.Time, loc *time.Location) []ICSEvent {
	if loc == nil {
		loc = time.UTC
	}
	from := now.AddDate(0, 0, -icsDaysBefore)
	to := now.AddDate(0, 0, icsDaysAfter)
	var out []ICSEvent
	var cur []icsProp
	in := false
	for _, line := range unfold(body) {
		p, ok := parseProp(line)
		if !ok {
			continue
		}
		switch {
		case p.name == "BEGIN" && strings.EqualFold(p.value, "VEVENT"):
			in, cur = true, nil
		case p.name == "END" && strings.EqualFold(p.value, "VEVENT"):
			if in {
				out = append(out, expand(cur, from, to, loc)...)
			}
			in = false
		case in:
			cur = append(cur, p)
		}
		if len(out) > 4*MaxICSEvents { // a hostile feed: stop reading
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	if len(out) > MaxICSEvents {
		out = out[:MaxICSEvents]
	}
	return out
}

// unfold joins continuation lines (a line starting with a space or tab).
func unfold(body string) []string {
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if l == "" {
			continue
		}
		if (l[0] == ' ' || l[0] == '\t') && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		out = append(out, l)
	}
	return out
}

// parseProp splits "NAME;P=V;Q=W:value". A ':' inside a quoted parameter
// value does not end the name part.
func parseProp(line string) (icsProp, bool) {
	inQ, colon := false, -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQ = !inQ
		case ':':
			if !inQ {
				colon = i
			}
		}
		if colon >= 0 {
			break
		}
	}
	if colon < 1 {
		return icsProp{}, false
	}
	head, val := line[:colon], line[colon+1:]
	parts := strings.Split(head, ";")
	p := icsProp{name: strings.ToUpper(parts[0]), params: map[string]string{}, value: val}
	for _, kv := range parts[1:] {
		if k, v, ok := strings.Cut(kv, "="); ok {
			p.params[strings.ToUpper(k)] = strings.Trim(v, `"`)
		}
	}
	return p, true
}

func unescapeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n', 'N':
				b.WriteByte(' ')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// icsTime reads a DATE or DATE-TIME value. allDay is true for a DATE.
func icsTime(p icsProp, loc *time.Location) (t time.Time, allDay, ok bool) {
	v := strings.TrimSpace(p.value)
	if z := p.params["TZID"]; z != "" {
		if l, err := time.LoadLocation(z); err == nil {
			loc = l
		}
	}
	switch {
	case len(v) == 8 || p.params["VALUE"] == "DATE":
		t, err := time.ParseInLocation("20060102", v[:minInt(8, len(v))], loc)
		return t, true, err == nil
	case strings.HasSuffix(v, "Z"):
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err == nil
	default:
		t, err := time.ParseInLocation("20060102T150405", v, loc)
		return t, false, err == nil
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// expand turns one VEVENT into the occurrences inside [from, to).
func expand(props []icsProp, from, to time.Time, loc *time.Location) []ICSEvent {
	var (
		start, end time.Time
		allDay     bool
		haveStart  bool
		haveEnd    bool
		span       time.Duration
		title      string
		rrule      map[string]string
		exdates    = map[int64]bool{}
	)
	for _, p := range props {
		switch p.name {
		case "DTSTART":
			start, allDay, haveStart = icsTime(p, loc)
		case "DTEND":
			end, _, haveEnd = icsTime(p, loc)
		case "DURATION":
			span = parseDuration(p.value)
		case "SUMMARY":
			title = strings.TrimSpace(unescapeText(p.value))
		case "STATUS":
			if strings.EqualFold(strings.TrimSpace(p.value), "CANCELLED") {
				return nil
			}
		case "RRULE":
			rrule = map[string]string{}
			for _, kv := range strings.Split(p.value, ";") {
				if k, v, ok := strings.Cut(kv, "="); ok {
					rrule[strings.ToUpper(k)] = strings.ToUpper(v)
				}
			}
		case "EXDATE":
			for _, one := range strings.Split(p.value, ",") {
				if t, _, ok := icsTime(icsProp{params: p.params, value: one}, loc); ok {
					exdates[t.Unix()] = true
				}
			}
		}
	}
	if !haveStart {
		return nil
	}
	if haveEnd && end.After(start) {
		span = end.Sub(start)
	} else if span <= 0 {
		span = icsDefaultSpan
		if allDay {
			span = 24 * time.Hour
		}
	}
	if r := []rune(title); len(r) > MaxICSTitle {
		title = string(r[:MaxICSTitle])
	}
	add := func(t time.Time, list *[]ICSEvent) {
		e := t.Add(span)
		if allDay { // whole days are counted in days, not hours (summer time)
			e = t.AddDate(0, 0, int((span+12*time.Hour)/(24*time.Hour)))
		}
		if !e.After(from) || !t.Before(to) || exdates[t.Unix()] {
			return
		}
		*list = append(*list, ICSEvent{Start: t.Unix(), End: e.Unix(), AllDay: allDay, Title: title})
	}
	var out []ICSEvent
	if rrule == nil {
		add(start, &out)
		return out
	}
	for _, t := range occurrences(start, rrule, to, loc) {
		add(t, &out)
	}
	return out
}

// parseDuration reads the common forms: P1D, PT1H30M, P1W.
func parseDuration(s string) time.Duration {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	if !strings.HasPrefix(s, "P") {
		return 0
	}
	var d time.Duration
	num, inTime := "", false
	for _, c := range s[1:] {
		switch {
		case c >= '0' && c <= '9':
			num += string(c)
		case c == 'T':
			inTime = true
		default:
			n, _ := strconv.Atoi(num)
			num = ""
			switch {
			case c == 'W':
				d += time.Duration(n) * 7 * 24 * time.Hour
			case c == 'D':
				d += time.Duration(n) * 24 * time.Hour
			case c == 'H' && inTime:
				d += time.Duration(n) * time.Hour
			case c == 'M' && inTime:
				d += time.Duration(n) * time.Minute
			case c == 'S' && inTime:
				d += time.Duration(n) * time.Second
			}
		}
	}
	return d
}

var icsDays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday, "TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

// occurrences lists the starts of a recurrence before limit (and before UNTIL
// or after COUNT). Unknown FREQ values give the first occurrence only.
func occurrences(start time.Time, r map[string]string, limit time.Time, loc *time.Location) []time.Time {
	interval, _ := strconv.Atoi(r["INTERVAL"])
	if interval < 1 {
		interval = 1
	}
	count, _ := strconv.Atoi(r["COUNT"])
	until := limit
	if u, ok := r["UNTIL"]; ok {
		if t, _, ok := icsTime(icsProp{params: map[string]string{}, value: u}, loc); ok && t.Before(until) {
			until = t.Add(24 * time.Hour) // UNTIL is inclusive, a date means the whole day
			if len(u) > 8 {
				until = t.Add(time.Second)
			}
		}
	}
	var days []time.Weekday
	if r["FREQ"] == "WEEKLY" {
		for _, d := range strings.Split(r["BYDAY"], ",") {
			if w, ok := icsDays[strings.TrimLeft(d, "+-0123456789")]; ok {
				days = append(days, w)
			}
		}
		if len(days) == 0 {
			days = []time.Weekday{start.Weekday()}
		}
	}
	var out []time.Time
	emit := func(t time.Time) bool { // false: stop
		if !t.Before(until) || t.Before(start) {
			return t.Before(start)
		}
		out = append(out, t)
		return count == 0 || len(out) < count
	}
	for i := 0; i < icsMaxSteps; i++ {
		var base time.Time
		switch r["FREQ"] {
		case "DAILY":
			base = start.AddDate(0, 0, i*interval)
		case "WEEKLY":
			base = start.AddDate(0, 0, 7*i*interval)
		case "MONTHLY":
			base = start.AddDate(0, i*interval, 0)
			if base.Day() != start.Day() { // the 31st of a short month: no occurrence
				continue
			}
		case "YEARLY":
			base = start.AddDate(i*interval, 0, 0)
			if base.Day() != start.Day() {
				continue
			}
		default:
			return []time.Time{start}
		}
		if !base.Before(until) && (r["FREQ"] != "WEEKLY" || base.AddDate(0, 0, -6).After(until)) {
			break
		}
		if r["FREQ"] == "WEEKLY" {
			// the days of this week (the week of base, starting on Monday)
			mon := base.AddDate(0, 0, -((int(base.Weekday()) + 6) % 7))
			for off := 0; off < 7; off++ {
				d := mon.AddDate(0, 0, off)
				for _, w := range days {
					if d.Weekday() == w {
						if !emit(time.Date(d.Year(), d.Month(), d.Day(), start.Hour(), start.Minute(), start.Second(), 0, start.Location())) {
							return out
						}
					}
				}
			}
			continue
		}
		if !emit(base) {
			return out
		}
	}
	return out
}
