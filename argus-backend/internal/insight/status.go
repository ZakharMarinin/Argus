package insight

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"argus-collector/internal/domain/entity"

	"github.com/google/uuid"
)

const defaultFailureThreshold = 2

// Status derives current target facts from the loaded entities.
func Status(in Inputs) []TargetStatus {
	threshold := thresholdOr(in.Threshold)
	now := in.Now.UTC()
	dayAgo := now.Add(-24 * time.Hour)
	stops := containerStopsByName(in)
	out := make([]TargetStatus, 0, len(in.Targets))

	for _, target := range in.Targets {
		if target == nil {
			continue
		}

		if in.TargetID != nil && target.ID != *in.TargetID {
			continue
		}

		switch target.TargetType {
		case entity.TargetTypeProbe:
			out = append(out, probeStatus(target, in, threshold, now, dayAgo, stops[target.Name]))
		case entity.TargetTypeContainer:
			out = append(out, containerStatus(target, in, now, dayAgo))
		default:
		}
	}

	return out
}

func probeStatus(
	target *entity.Target,
	in Inputs,
	threshold int,
	now time.Time,
	dayAgo time.Time,
	stops []StopWindow,
) TargetStatus {
	probes := sortedByTime(in.Probes[target.ID], func(p *entity.Probe) time.Time { return p.CreatedAt })
	facts := &ProbeFacts{}

	window := make([]*entity.Probe, 0, len(probes))
	for _, p := range probes {
		if p.CreatedAt.Before(dayAgo) || p.CreatedAt.After(now) {
			continue
		}

		if facts.FirstCheckedAt24h == nil {
			first := p.CreatedAt.UTC()
			facts.FirstCheckedAt24h = &first
		}

		window = append(window, p)
	}

	kept := WithoutPlanned(window, stops)

	latencies := make([]float64, 0, len(kept))
	for _, p := range kept {
		facts.Checks24h++

		if p.Success {
			facts.Successes24h++
			latencies = append(latencies, float64(p.Latency)/1000)
		}
	}

	if p95, ok := p95MS(latencies); ok {
		facts.P95MS24h = &p95
	}

	if len(probes) > 0 {
		latest := probes[len(probes)-1]
		checked := latest.CreatedAt.UTC()
		facts.LastCheckedAt = &checked

		if latest.Success {
			latency := float64(latest.Latency) / 1000
			facts.LastLatencyMS = &latency
		}

		for _, p := range slices.Backward(probes) {
			if !p.Success {
				continue
			}

			at := p.CreatedAt.UTC()
			latency := float64(p.Latency) / 1000
			facts.LastSuccessAt = &at
			facts.LastSuccessLatencyMS = &latency

			break
		}
	}

	incidents := ProbeIncidents(*target, probes, threshold)
	for idx := range incidents {
		incidents[idx] = MarkPlanned(incidents[idx], stops)
	}

	var since *time.Time
	for _, inc := range slices.Backward(incidents) {
		if inc.State == IncidentOpen {
			at := inc.StartedAt.UTC()
			since = &at

			break
		}
	}

	status := TargetStatus{
		ID:          target.ID,
		Kind:        target.TargetType,
		Name:        target.Name,
		Source:      target.Source,
		Status:      target.Status,
		StatusSince: since,
		CreatedAt:   target.CreatedAt.UTC(),
		Probe:       facts,
		Outages24h:  Stats(WithinWindow(incidents, dayAgo), now),
	}

	lastError, lastErrorAt := probeLastError(target, in.LastError, in.Alerts, now)
	if lastError != nil {
		status.Probe.LastError = lastError
		status.Probe.LastErrorAt = lastErrorAt
	}

	return status
}

func containerStatus(target *entity.Target, in Inputs, now, dayAgo time.Time) TargetStatus {
	events := sortedByTime(in.Events[target.ID], func(e *entity.ContainerEvent) time.Time { return e.CreatedAt })
	windowEvents := make([]*entity.ContainerEvent, 0, len(events))
	for _, e := range events {
		if e.CreatedAt.After(now) {
			continue
		}

		windowEvents = append(windowEvents, e)
	}

	facts := &ContainerFacts{State: containerState(target.Status)}

	if len(windowEvents) > 0 {
		latest := windowEvents[len(windowEvents)-1]
		eventName := string(latest.Event)
		at := latest.CreatedAt.UTC()
		facts.LastEvent = &eventName
		facts.LastEventAt = &at
	}

	facts.Image = latestImage(windowEvents)
	crashes, lastReturn := CrashesSince(windowEvents, now.Add(-CrashWindow))
	facts.Crashes15m = crashes
	if lastReturn != nil {
		clearAt := lastReturn.Add(CrashWindow).UTC()
		facts.ClearsAt = &clearAt
	}

	facts.CrashLoop = countCrashes(windowEvents, now.Add(-CrashLoopWindow), now) >= CrashLoopRestarts

	facts.Restarts24h = countEvents(windowEvents, []entity.EventType{entity.ContainerStart, entity.ContainerRestart}, dayAgo, now)
	facts.StartedAt = latestEventTime(windowEvents, []entity.EventType{entity.ContainerStart}, now)

	incidents := ContainerIncidents(*target, windowEvents)
	outages := Stats(WithinWindow(incidents, dayAgo), now)
	facts.Planned24h = outages.Planned
	facts.LogMatches24h = countLogMatches(in.LogMatches[target.ID], now, dayAgo)

	return TargetStatus{
		ID:          target.ID,
		Kind:        target.TargetType,
		Name:        target.Name,
		Source:      target.Source,
		Status:      target.Status,
		StatusSince: containerStatusSince(target, windowEvents, now),
		CreatedAt:   target.CreatedAt.UTC(),
		Container:   facts,
		Outages24h:  outages,
	}
}

func containerState(status string) string {
	switch status {
	case "up":
		return "running"
	case "down":
		return "exited"
	default:
		return "unknown"
	}
}

func containerStatusSince(target *entity.Target, events []*entity.ContainerEvent, now time.Time) *time.Time {
	types := []entity.EventType{entity.ContainerStart, entity.ContainerRestart}
	if target.Status == "down" {
		types = []entity.EventType{entity.ContainerDie, entity.ContainerDestroy}
	}

	at := latestEventTime(events, types, now)
	if at != nil {
		return at
	}

	return nil
}

func latestEventTime(events []*entity.ContainerEvent, types []entity.EventType, now time.Time) *time.Time {
	var latest *time.Time

	for _, e := range events {
		if e.CreatedAt.After(now) || !containsEvent(types, e.Event) {
			continue
		}

		at := e.CreatedAt.UTC()
		if latest == nil || at.After(*latest) {
			latest = &at
		}
	}

	return latest
}

func containsEvent(types []entity.EventType, event entity.EventType) bool {
	return slices.Contains(types, event)
}

func countEvents(events []*entity.ContainerEvent, types []entity.EventType, since, until time.Time) int {
	n := 0

	for _, e := range events {
		if e.CreatedAt.Before(since) || e.CreatedAt.After(until) || !containsEvent(types, e.Event) {
			continue
		}

		n++
	}

	return n
}

func countCrashes(events []*entity.ContainerEvent, since, until time.Time) int {
	planned := plannedDieEvents(events)
	n := 0

	for _, e := range events {
		if planned[e] || e.CreatedAt.Before(since) || e.CreatedAt.After(until) || !crashed(e) {
			continue
		}

		n++
	}

	return n
}

func countLogMatches(matches []*entity.LogMatch, now, dayAgo time.Time) int {
	n := 0

	for _, m := range matches {
		if m.CreatedAt.Before(dayAgo) || m.CreatedAt.After(now) {
			continue
		}

		n++
	}

	return n
}

func latestImage(events []*entity.ContainerEvent) *string {
	for _, event := range slices.Backward(events) {
		for field := range strings.FieldsSeq(event.Details) {
			image, ok := strings.CutPrefix(field, "image=")
			if ok && image != "" {
				return &image
			}
		}
	}

	return nil
}

func probeLastError(
	target *entity.Target,
	lastErrors map[uuid.UUID]ErrorAt,
	alerts []*entity.Alert,
	now time.Time,
) (*string, *time.Time) {
	if last, ok := lastErrors[target.ID]; ok && strings.TrimSpace(last.Text) != "" {
		text := last.Text
		at := last.At.UTC()

		return &text, &at
	}

	if target.Status != "down" {
		return nil, nil
	}

	var (
		latestAt   *time.Time
		latestText string
	)

	for _, alert := range alerts {
		if alert == nil || alert.TargetID == nil || *alert.TargetID != target.ID {
			continue
		}

		if alert.Severity != entity.SeverityError || alert.CreatedAt.After(now) {
			continue
		}

		at := alert.CreatedAt.UTC()
		if latestAt == nil || at.After(*latestAt) {
			latestAt = &at
			latestText = alert.Details
		}
	}

	if latestAt == nil {
		return nil, nil
	}

	return &latestText, latestAt
}

// containerStopsByName returns planned StopWindows of containers keyed by name.
func containerStopsByName(in Inputs) map[string][]StopWindow {
	stops := make(map[string][]StopWindow)

	for _, target := range in.Targets {
		if target == nil || target.TargetType != entity.TargetTypeContainer {
			continue
		}

		incidents := ContainerIncidents(*target, in.Events[target.ID])
		stops[target.Name] = append(stops[target.Name], PlannedStops(incidents)...)
	}

	return stops
}

func plannedDieEvents(events []*entity.ContainerEvent) map[*entity.ContainerEvent]bool {
	sorted := sortedByTime(events, func(e *entity.ContainerEvent) time.Time { return e.CreatedAt })
	out := make(map[*entity.ContainerEvent]bool)
	kills := make(map[uuid.UUID]time.Time)

	for _, e := range sorted {
		switch e.Event {
		case entity.ContainerKill:
			kills[e.TargetID] = e.CreatedAt
		case entity.ContainerDie:
			killedAt, ok := kills[e.TargetID]
			delete(kills, e.TargetID)

			if ok && e.CreatedAt.Sub(killedAt) <= PlannedStopGrace {
				out[e] = true
			}
		case entity.ContainerOOM, entity.ContainerStart, entity.ContainerRestart, entity.ContainerDestroy:
		}
	}

	return out
}

func thresholdOr(threshold int) int {
	if threshold <= 0 {
		return defaultFailureThreshold
	}

	return threshold
}

func p95MS(values []float64) (float64, bool) {
	if len(values) == 0 {
		return 0, false
	}

	return percentileDisc95(values), true
}

// percentileDisc95 matches percentile_disc(0.95): sort and take ceil(0.95*n)-th.
func percentileDisc95(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)

	idx := min(max(int(math.Ceil(0.95*float64(len(sorted))))-1, 0), len(sorted)-1)

	return sorted[idx]
}
