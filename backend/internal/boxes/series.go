package boxes

import (
	"context"

	"github.com/antonbier/DreamHub/backend/internal/autotimer"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
)

// Series returns the serienrecorder.Client that forwards to the context's
// box. A box whose entry has no SerienRecorder client reports the plugin
// as absent.
func (r *Registry) Series() serienrecorder.Client { return seriesRouter{r} }

type seriesRouter struct{ reg *Registry }

func (c seriesRouter) client(ctx context.Context) (serienrecorder.Client, error) {
	e, err := c.reg.For(ctx)
	if err != nil {
		return nil, err
	}
	if e.Series == nil {
		return nil, serienrecorder.ErrNotInstalled
	}
	return e.Series, nil
}

func (c seriesRouter) Info(ctx context.Context) (*serienrecorder.Info, error) {
	s, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return s.Info(ctx)
}

func (c seriesRouter) Markers(ctx context.Context) ([]serienrecorder.Marker, error) {
	s, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return s.Markers(ctx)
}

func (c seriesRouter) UpcomingEpisodes(ctx context.Context) ([]serienrecorder.UpcomingEpisode, error) {
	s, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return s.UpcomingEpisodes(ctx)
}

func (c seriesRouter) SeriesInfo(ctx context.Context, wlid, fsid string) (*serienrecorder.SeriesInfo, error) {
	s, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return s.SeriesInfo(ctx, wlid, fsid)
}

func (c seriesRouter) SearchSeries(ctx context.Context, term string, start int) (serienrecorder.SeriesSearch, error) {
	s, err := c.client(ctx)
	if err != nil {
		return serienrecorder.SeriesSearch{}, err
	}
	return s.SearchSeries(ctx, term, start)
}

func (c seriesRouter) ToggleMarker(ctx context.Context, fsid string) error {
	s, err := c.client(ctx)
	if err != nil {
		return err
	}
	return s.ToggleMarker(ctx, fsid)
}

func (c seriesRouter) CreateMarker(ctx context.Context, m serienrecorder.NewMarker) error {
	s, err := c.client(ctx)
	if err != nil {
		return err
	}
	return s.CreateMarker(ctx, m)
}

func (c seriesRouter) DeleteMarker(ctx context.Context, m serienrecorder.DeleteMarker) error {
	s, err := c.client(ctx)
	if err != nil {
		return err
	}
	return s.DeleteMarker(ctx, m)
}

// AutoTimer returns the autotimer.Client that forwards to the context's box.
func (r *Registry) AutoTimer() autotimer.Client { return autoTimerRouter{r} }

type autoTimerRouter struct{ reg *Registry }

func (c autoTimerRouter) client(ctx context.Context) (autotimer.Client, error) {
	e, err := c.reg.For(ctx)
	if err != nil {
		return nil, err
	}
	if e.AutoTimer == nil {
		return nil, autotimer.ErrNotInstalled
	}
	return e.AutoTimer, nil
}

func (c autoTimerRouter) List(ctx context.Context) ([]autotimer.AutoTimer, error) {
	a, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return a.List(ctx)
}

func (c autoTimerRouter) Simulate(ctx context.Context) ([]autotimer.SimulatedTimer, error) {
	a, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return a.Simulate(ctx)
}

func (c seriesRouter) ActiveChannels(ctx context.Context) ([]serienrecorder.ChannelAssignment, error) {
	s, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return s.ActiveChannels(ctx)
}

func (c seriesRouter) MarkerSeasons(ctx context.Context, fsid string) (serienrecorder.SeasonSettings, error) {
	s, err := c.client(ctx)
	if err != nil {
		return serienrecorder.SeasonSettings{}, err
	}
	return s.MarkerSeasons(ctx, fsid)
}

func (c seriesRouter) SetMarkerSeasons(ctx context.Context, w serienrecorder.SeasonWrite) error {
	s, err := c.client(ctx)
	if err != nil {
		return err
	}
	return s.SetMarkerSeasons(ctx, w)
}

func (c seriesRouter) SetMarkerChannels(ctx context.Context, fsid string, channels []string) error {
	s, err := c.client(ctx)
	if err != nil {
		return err
	}
	return s.SetMarkerChannels(ctx, fsid, channels)
}

func (c seriesRouter) MarkerSettings(ctx context.Context, id int) (serienrecorder.MarkerSettings, error) {
	s, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return s.MarkerSettings(ctx, id)
}

func (c seriesRouter) SetMarkerSettings(ctx context.Context, id int, st serienrecorder.MarkerSettings) error {
	s, err := c.client(ctx)
	if err != nil {
		return err
	}
	return s.SetMarkerSettings(ctx, id, st)
}
