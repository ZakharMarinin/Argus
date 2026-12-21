package usecase

import (
	"context"
	"sort"
	"sync"
	"time"

	"argus-collector/internal/domain/entity"
	"argus-collector/internal/insight"

	"github.com/google/uuid"
)

const insightsTargetsLimit uint64 = 5000

// LastErrorSource is the prober's in-memory latest failure reason per target.
type LastErrorSource interface {
	LastErrors() map[uuid.UUID]insight.ErrorAt
}

// Insights answers the dashboard's read routes from one load per table.
type Insights struct {
	db        Storage
	errs      LastErrorSource
	threshold int
	now       func() time.Time

	mu   sync.Mutex
	days map[dayCacheKey]insight.Day
}

type dayCacheKey struct {
	date   string
	tz     string
	target string
}

type loadParams struct {
	now         time.Time
	probeWindow time.Time
	withAlerts  bool
	alertsSince time.Time
	withLogs    bool
	logsSince   time.Time
	targetID    *uuid.UUID
}

// NewInsights builds the insight service. now is replaced in tests.
func NewInsights(db Storage, errs LastErrorSource, threshold int, now func() time.Time) *Insights {
	if now == nil {
		now = time.Now
	}

	return &Insights{
		db:        db,
		errs:      errs,
		threshold: threshold,
		now:       now,
		days:      make(map[dayCacheKey]insight.Day),
	}
}

// Status returns current facts for every target.
func (s *Insights) Status(ctx context.Context) (insight.StatusResponse, error) {
	const op = "Insights.Status"

	now := s.now().UTC()
	since := now.Add(-24 * time.Hour)

	in, err := s.load(ctx, loadParams{
		now:         now,
		probeWindow: since,
		withAlerts:  true,
		alertsSince: since,
		withLogs:    true,
		logsSince:   since,
	})
	if err != nil {
		return insight.StatusResponse{}, wrapErr(op, err)
	}

	return insight.StatusResponse{
		At:      now,
		Targets: insight.Status(in),
	}, nil
}

// Incidents returns target and container outages over the requested window.
func (s *Insights) Incidents(ctx context.Context, q insight.IncidentQuery) (insight.IncidentsResponse, error) {
	const op = "Insights.Incidents"

	now := s.now().UTC()
	since := q.Since.UTC()
	if since.IsZero() {
		since = now.Add(-24 * time.Hour)
	}

	until := q.Until.UTC()
	if until.IsZero() {
		until = now
	}

	in, err := s.load(ctx, loadParams{
		now:         now,
		probeWindow: since,
		targetID:    q.TargetID,
	})
	if err != nil {
		return insight.IncidentsResponse{}, wrapErr(op, err)
	}

	items := buildIncidents(in, s.threshold, since, until, q.TargetID, q.Kind)
	stats := insight.Stats(items, now)
	sort.SliceStable(items, func(i, j int) bool { return items[i].StartedAt.After(items[j].StartedAt) })

	return insight.IncidentsResponse{
		At:    now,
		Items: items,
		Stats: stats,
	}, nil
}

// Timeline returns worst states per slot.
func (s *Insights) Timeline(ctx context.Context, q insight.SeriesQuery) (insight.TimelineResult, error) {
	const op = "Insights.Timeline"

	now := s.now().UTC()
	in, err := s.load(ctx, loadParams{
		now:         now,
		probeWindow: q.Since,
		withAlerts:  true,
		alertsSince: q.Since,
		targetID:    q.TargetID,
	})
	if err != nil {
		return insight.TimelineResult{}, wrapErr(op, err)
	}

	return insight.Timeline(in, q.Since, q.Step), nil
}

// Latency returns p95 buckets per target or grouped into one "all" series.
func (s *Insights) Latency(ctx context.Context, q insight.SeriesQuery) (insight.LatencySeries, error) {
	const op = "Insights.Latency"

	now := s.now().UTC()
	in, err := s.load(ctx, loadParams{
		now:         now,
		probeWindow: q.Since,
		targetID:    q.TargetID,
	})
	if err != nil {
		return insight.LatencySeries{}, wrapErr(op, err)
	}

	return insight.Latency(in, q.Since, q.Step, q.All), nil
}

// UptimeDaily returns the target by day table. Closed days are cached per
// (date, timezone, target); a repeated call only loads today's history.
func (s *Insights) UptimeDaily(
	ctx context.Context,
	days int,
	loc *time.Location,
	target *uuid.UUID,
) (insight.DailyResponse, error) {
	const op = "Insights.UptimeDaily"

	if loc == nil {
		loc = time.UTC
	}

	now := s.now().UTC()
	nowLocal := now.In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)

	targets, err := s.db.GetAllTargets(ctx, insightsTargetsLimit, 0)
	if err != nil {
		return insight.DailyResponse{}, wrapErr(op, err)
	}

	if target != nil && !hasTarget(targets, *target) {
		return insight.DailyResponse{}, wrapErr(op, entity.ErrNotFound)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneDays(todayStart, loc)

	targetKey := ""
	if target != nil {
		targetKey = target.String()
	}

	type requestedDay struct {
		date   string
		start  time.Time
		closed bool
	}

	requested := make([]requestedDay, 0, max(days, 0))
	missingClosed := false
	earliestMissing := todayStart

	for offset := days - 1; offset >= 0; offset-- {
		dayStart := todayStart.AddDate(0, 0, -offset)
		date := dayStart.Format("2006-01-02")
		closed := offset != 0
		requested = append(requested, requestedDay{date: date, start: dayStart, closed: closed})

		if !closed {
			continue
		}

		_, cached := s.days[dayCacheKey{date: date, tz: loc.String(), target: targetKey}]
		if !cached {
			missingClosed = true
			if dayStart.Before(earliestMissing) {
				earliestMissing = dayStart
			}
		}
	}

	loadSince := todayStart
	if missingClosed {
		loadSince = earliestMissing
	}

	probes, err := s.db.GetProbesSince(ctx, loadSince.UTC())
	if err != nil {
		return insight.DailyResponse{}, wrapErr(op, err)
	}

	events, err := s.db.GetEventsSince(ctx, loadSince.UTC())
	if err != nil {
		return insight.DailyResponse{}, wrapErr(op, err)
	}

	var targetID *uuid.UUID
	if target != nil {
		id := *target
		targetID = &id
	}

	in := insight.Inputs{
		Now:       now,
		Threshold: s.threshold,
		Targets:   targets,
		Probes:    groupProbes(probes),
		Events:    groupEvents(events),
		TargetID:  targetID,
	}
	computed := insight.UptimeDaily(in, days, loc)
	computedByDate := make(map[string]insight.Day, len(computed.Days))

	for _, day := range computed.Days {
		computedByDate[day.Date] = day
	}

	result := make([]insight.Day, 0, len(requested))

	for _, req := range requested {
		key := dayCacheKey{date: req.date, tz: loc.String(), target: targetKey}

		if req.closed {
			if cached, ok := s.days[key]; ok {
				result = append(result, cached)

				continue
			}

			day, ok := computedByDate[req.date]
			if !ok {
				day = insight.Day{Date: req.date, Closed: true, Targets: map[string]insight.DayCell{}}
			}

			s.days[key] = day
			result = append(result, day)

			continue
		}

		day, ok := computedByDate[req.date]
		if !ok {
			day = insight.Day{Date: req.date, Closed: false, Targets: map[string]insight.DayCell{}}
		}

		result = append(result, day)
	}

	return insight.DailyResponse{At: now, Days: result}, nil
}

func (s *Insights) load(ctx context.Context, p loadParams) (insight.Inputs, error) {
	targets, err := s.db.GetAllTargets(ctx, insightsTargetsLimit, 0)
	if err != nil {
		return insight.Inputs{}, err
	}

	if p.targetID != nil && !hasTarget(targets, *p.targetID) {
		return insight.Inputs{}, entity.ErrNotFound
	}

	probes, err := s.db.GetProbesSince(ctx, p.probeWindow.Add(-insight.ProbeLookback))
	if err != nil {
		return insight.Inputs{}, err
	}

	events, err := s.db.GetEventsSince(ctx, p.now.Add(-insight.Retention))
	if err != nil {
		return insight.Inputs{}, err
	}

	var alerts []*entity.Alert
	if p.withAlerts {
		alerts, err = s.db.GetAlertsSince(ctx, p.alertsSince, entity.SeverityWarning)
		if err != nil {
			return insight.Inputs{}, err
		}
	}

	var logs []*entity.LogMatch
	if p.withLogs {
		logs, err = s.db.GetLogMatchesSince(ctx, p.logsSince)
		if err != nil {
			return insight.Inputs{}, err
		}
	}

	var lastErrors map[uuid.UUID]insight.ErrorAt
	if s.errs != nil {
		lastErrors = s.errs.LastErrors()
	}

	var targetID *uuid.UUID
	if p.targetID != nil {
		id := *p.targetID
		targetID = &id
	}

	return insight.Inputs{
		Now:        p.now,
		Threshold:  s.threshold,
		Targets:    targets,
		Probes:     groupProbes(probes),
		Events:     groupEvents(events),
		Alerts:     alerts,
		LogMatches: groupLogMatches(logs),
		LastError:  lastErrors,
		TargetID:   targetID,
	}, nil
}

func buildIncidents(
	in insight.Inputs,
	threshold int,
	since time.Time,
	until time.Time,
	targetID *uuid.UUID,
	kind string,
) []insight.Incident {
	stops := make(map[string][]insight.StopWindow)
	containerIncidents := make(map[uuid.UUID][]insight.Incident)
	all := make([]insight.Incident, 0)

	for _, target := range in.Targets {
		if target == nil || target.TargetType != entity.TargetTypeContainer {
			continue
		}

		found := insight.ContainerIncidents(*target, in.Events[target.ID])
		containerIncidents[target.ID] = found
		stops[target.Name] = append(stops[target.Name], insight.PlannedStops(found)...)
	}

	for _, target := range in.Targets {
		if target == nil {
			continue
		}

		switch target.TargetType {
		case entity.TargetTypeProbe:
			found := insight.ProbeIncidents(*target, in.Probes[target.ID], threshold)
			for _, inc := range found {
				all = append(all, insight.MarkPlanned(inc, stops[target.Name]))
			}
		case entity.TargetTypeContainer:
			all = append(all, containerIncidents[target.ID]...)
		default:
		}
	}

	windowed := insight.WithinWindow(all, since)
	out := make([]insight.Incident, 0, len(windowed))

	for _, inc := range windowed {
		if inc.StartedAt.After(until) {
			continue
		}

		if targetID != nil && inc.TargetID != *targetID {
			continue
		}

		if kind != "" && inc.Kind != kind {
			continue
		}

		out = append(out, inc)
	}

	return out
}

func (s *Insights) pruneDays(todayStart time.Time, loc *time.Location) {
	cutoff := todayStart.AddDate(0, 0, -14)

	for key := range s.days {
		day, err := time.ParseInLocation("2006-01-02", key.date, loc)
		if err == nil && day.Before(cutoff) {
			delete(s.days, key)
		}
	}
}

func hasTarget(targets []*entity.Target, id uuid.UUID) bool {
	for _, target := range targets {
		if target != nil && target.ID == id {
			return true
		}
	}

	return false
}

func groupProbes(probes []*entity.Probe) map[uuid.UUID][]*entity.Probe {
	out := make(map[uuid.UUID][]*entity.Probe)

	for _, probe := range probes {
		out[probe.TargetID] = append(out[probe.TargetID], probe)
	}

	return out
}

func groupEvents(events []*entity.ContainerEvent) map[uuid.UUID][]*entity.ContainerEvent {
	out := make(map[uuid.UUID][]*entity.ContainerEvent)

	for _, event := range events {
		out[event.TargetID] = append(out[event.TargetID], event)
	}

	return out
}

func groupLogMatches(matches []*entity.LogMatch) map[uuid.UUID][]*entity.LogMatch {
	out := make(map[uuid.UUID][]*entity.LogMatch)

	for _, match := range matches {
		out[match.TargetID] = append(out[match.TargetID], match)
	}

	return out
}
