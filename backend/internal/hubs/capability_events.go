package hubs

import (
	"context"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/events"
	"github.com/antonbier/DreamHub/backend/internal/hub"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

// RegisterEventCapabilities adds one Event capability per bus key
// (events.All) to reg. The catalog ids are stable, dotted and lower-case;
// the bus keys are older and partly camelCase, so Source maps between them.
// Every event may carry "box" when the user has several boxes. A test checks
// that no key in events.All is left out.
func RegisterEventCapabilities(reg *capability.Registry) error {
	for _, e := range eventCapabilities() {
		if err := reg.Register(e); err != nil {
			return err
		}
	}
	return nil
}

func eventCapabilities() []capability.Entry {
	name := str("name of the recording, timer, service or app", 200)
	service := str("channel name", 200)
	count := prop(capability.Integer, "how many")
	names := str("names, comma-separated", 500)
	reason := str("short reason", 500)
	box := str("box id; only present when there are several boxes", 64)
	ev := func(id, source, hubID string, p perm.Perm, title, desc string, params map[string]*capability.Schema) capability.Entry {
		params["box"] = box
		return capability.Entry{
			ID: id, Kind: capability.Event, Source: source, Hub: hubID, Perm: p,
			Title: title, Description: desc, Output: obj(params),
		}
	}
	return []capability.Entry{
		ev("recording.started", events.RecordingStarted, hub.IDTimer, perm.Watch, "Recording started",
			"A timer started recording. Params: name (programme), service (channel), serviceReference, begin and end (the timer's, Unix seconds UTC, margins included: with them timer.change can name this timer).",
			map[string]*capability.Schema{"name": name, "service": service, "serviceReference": str("channel reference, as timer.change takes it", 200),
				"begin": prop(capability.Integer, "timer start, Unix seconds UTC"), "end": prop(capability.Integer, "timer end, Unix seconds UTC")}),
		ev("recording.finished", events.RecordingFinished, hub.IDTimer, perm.Watch, "Recording finished",
			"A recording is done being written (finished, or the timer was deleted while recording). Params: name, service, path (the recording file, .ts; missing when the box did not name it).",
			map[string]*capability.Schema{"name": name, "service": service, "path": str("recording file (.ts)", 1024)}),
		ev("timer.conflict", events.TimerConflict, hub.IDTimer, perm.Watch, "Timer conflict",
			"Two or more timers need more tuners than the box has and a new clash appeared. Params: name, service, begin (Unix seconds, UTC).",
			map[string]*capability.Schema{"name": name, "service": service, "begin": prop(capability.Integer, "start time, Unix seconds UTC")}),
		ev("disk.low", events.DiskAboveLimit, hub.IDMedia, perm.Watch, "Disk almost full",
			"A recording disk crossed the fullness threshold. Params: model (disk), percent (used share, 0-100).",
			map[string]*capability.Schema{"model": str("disk model", 200), "percent": prop(capability.Number, "used share, 0-100")}),
		ev("media.ads_found", events.MediaAdsFound, hub.IDMedia, perm.Watch, "Ad breaks found",
			"Ad detection after a recording found breaks. Params: name, count (breaks), minutes (total), folder.",
			map[string]*capability.Schema{"name": name, "count": count, "minutes": prop(capability.Number, "total length of the breaks"), "folder": str("recording folder", 300)}),
		ev("series.missing_airing", events.MissingAiring, hub.IDSeries, perm.Watch, "Series airing missing",
			"A followed series has an upcoming episode that no timer will record. Params: series (name), code (episode code), title (episode title, may be empty), service (channel), start (Unix seconds UTC).",
			map[string]*capability.Schema{"series": str("series name", 200), "code": str("episode code, e.g. S01E02", 50), "title": str("episode title", 200), "service": service, "start": prop(capability.Integer, "start time, Unix seconds UTC")}),
		ev("service.failed", events.ServiceFailed, hub.IDDevice, perm.System, "Service failed",
			"A system service on the box stopped working. Params: name, unit.",
			map[string]*capability.Schema{"name": name, "unit": str("systemd unit", 200)}),
		ev("service.recovered", events.ServiceRecovered, hub.IDDevice, perm.System, "Service recovered",
			"A failed system service is running again. Params: name, unit.",
			map[string]*capability.Schema{"name": name, "unit": str("systemd unit", 200)}),
		ev("package.upgradable", events.PackageUpgradable, hub.IDDevice, perm.System, "Packages upgradable",
			"New package updates are available. Params: count, names.",
			map[string]*capability.Schema{"count": count, "names": names}),
		ev("dreamhub.update_available", events.DreamHubUpdateAvailable, hub.IDDevice, perm.System, "DreamHub update available",
			"A newer DreamHub is out; it is installed from Settings, System. Params: version, current.",
			map[string]*capability.Schema{"version": str("new version", 64), "current": str("installed version", 64)}),
		ev("library.request_available", events.LibraryRequestAvailable, hub.IDLibrary, perm.Watch, "Requested title arrived",
			"A film or series asked for in the request manager is available now. Params: title, kind (film or series), tmdb.",
			map[string]*capability.Schema{"title": str("title", 200), "kind": str("film or series", 10), "tmdb": prop(capability.Integer, "TMDB number")}),
		ev("library.request_declined", events.LibraryRequestDeclined, hub.IDLibrary, perm.Watch, "Request declined",
			"A request in the request manager was declined. Params: title, kind (film or series), tmdb.",
			map[string]*capability.Schema{"title": str("title", 200), "kind": str("film or series", 10), "tmdb": prop(capability.Integer, "TMDB number")}),
		ev("app.upgradable", events.AppUpgradable, hub.IDApps, perm.System, "App update available",
			"A Docker app has a newer image. Params: appId, name.",
			map[string]*capability.Schema{"appId": str("app id", 100), "name": name}),
		ev("updates.applied", events.UpdatesApplied, hub.IDApps, perm.System, "Automatic updates applied",
			"Automatic app updates ran. Params: count, names.",
			map[string]*capability.Schema{"count": count, "names": names}),
		ev("updates.failed", events.UpdatesFailed, hub.IDApps, perm.System, "Automatic update failed",
			"An automatic app update failed. Params: name, reason.",
			map[string]*capability.Schema{"name": name, "reason": reason}),
		ev("updates.rolled_back", events.UpdatesRolledBack, hub.IDApps, perm.System, "Automatic update rolled back",
			"An automatic app update was undone because the app did not start. Params: name, reason.",
			map[string]*capability.Schema{"name": name, "reason": reason}),
		ev("app.crash_loop", events.AppCrashLoop, hub.IDApps, perm.System, "App keeps stopping",
			"A Docker app stops again and again. Params: appId, name.",
			map[string]*capability.Schema{"appId": str("app id", 100), "name": name}),
	}
}

// FeedCapabilities passes every event on the bus to reg's subscribers until
// ctx ends. The bus never blocks on a slow consumer and neither does this:
// handlers must hand real work off (capability.Handler).
func FeedCapabilities(ctx context.Context, bus *events.Bus, reg *capability.Registry) {
	ch, cancel := bus.Subscribe()
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-ch:
			reg.FeedRef(n.Key, "n"+strconv.FormatInt(n.ID, 10), n.Params, n.At)
		}
	}
}
