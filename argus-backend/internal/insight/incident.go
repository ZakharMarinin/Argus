package insight

import (
	"sort"
	"strings"
	"time"

	"argus-collector/internal/domain/entity"
)

const (
	countsCrash    = "crash"
	countsPlanned  = "planned"
	countsRecovery = "recovery"
	countsNone     = "none"
)

// opensDowntime reports whether an event starts a container outage.
func opensDowntime(event entity.EventType) bool {
	return event == entity.ContainerDie || event == entity.ContainerOOM || event == entity.ContainerKill
}

// closesDowntime reports whether an event closes an outage.
func closesDowntime(event entity.EventType) bool {
	return event == entity.ContainerStart || event == entity.ContainerRestart || event == entity.ContainerDestroy
}

// ProbeIncidents derives outages from probe history. An open outage starts
// after threshold consecutive failures; its DurationS is filled by Finish.
func ProbeIncidents(t entity.Target, probes []*entity.Probe, threshold int) []Incident {
	sorted := sortedByTime(probes, func(p *entity.Probe) time.Time { return p.CreatedAt })
	threshold = max(threshold, 1)

	var (
		out      []Incident
		current  *Incident
		failures int
	)

	for idx, p := range sorted {
		if !p.Success {
			if current == nil {
				current = &Incident{
					TargetID:       t.ID,
					Name:           t.Name,
					Kind:           entity.TargetTypeProbe,
					StartedAt:      p.CreatedAt,
					StartedAtKnown: idx != 0,
					LastKnownAt:    p.CreatedAt,
					State:          IncidentOpen,
					Reason:         "probe failed",
				}
				failures = 0
			}

			failures++
			current.LastKnownAt = p.CreatedAt

			continue
		}

		if current != nil && failures >= threshold {
			endedAt := p.CreatedAt
			current.EndedAt = &endedAt
			current.LastKnownAt = endedAt
			current.State = IncidentClosed
			current.DurationS = durationSeconds(current.StartedAt, endedAt)
			out = append(out, *current)
		}

		current = nil
		failures = 0
	}

	if current != nil && failures >= threshold {
		out = append(out, *current)
	}

	return out
}

// ContainerIncidents derives outages from Docker events. A kill+die pair
// within PlannedStopGrace is one planned stop; no recovery record leaves the
// incident unclosed with no duration.
func ContainerIncidents(t entity.Target, events []*entity.ContainerEvent) []Incident {
	sorted := sortedByTime(events, func(e *entity.ContainerEvent) time.Time { return e.CreatedAt })

	var (
		out       []Incident
		current   *Incident
		startedBy entity.EventType
	)

	for _, e := range sorted {
		switch {
		case opensDowntime(e.Event):
			if current != nil {
				current.LastKnownAt = e.CreatedAt

				if startedBy == entity.ContainerKill && e.Event == entity.ContainerDie &&
					e.CreatedAt.Sub(current.StartedAt) <= PlannedStopGrace {
					current.Planned = true
					current.Reason = "planned restart"
				}

				continue
			}

			startedBy = e.Event
			current = &Incident{
				TargetID:       t.ID,
				Name:           t.Name,
				Kind:           entity.TargetTypeContainer,
				StartedAt:      e.CreatedAt,
				StartedAtKnown: true,
				LastKnownAt:    e.CreatedAt,
				State:          IncidentUnclosed,
				Crash:          crashed(e),
				Reason:         containerReason(e),
			}

		case closesDowntime(e.Event) && current != nil:
			endedAt := e.CreatedAt
			current.EndedAt = &endedAt
			current.LastKnownAt = endedAt
			current.State = IncidentClosed
			if current.Planned {
				current.Reason = "planned restart"
			}
			current.DurationS = durationSeconds(current.StartedAt, endedAt)
			out = append(out, *current)
			current = nil
			startedBy = ""
		}
	}

	if current != nil {
		out = append(out, *current)
	}

	return out
}

// PlannedStops returns the windows of planned container stops.
func PlannedStops(incidents []Incident) []StopWindow {
	var out []StopWindow

	for _, i := range incidents {
		if i.Planned {
			out = append(out, StopWindow{From: i.StartedAt, To: i.EndedAt})
		}
	}

	return out
}

func (s StopWindow) covers(at time.Time) bool {
	return !at.Before(s.From) && (s.To == nil || !at.After(s.To.Add(PlannedRestartSlack)))
}

func inPlannedStop(at time.Time, stops []StopWindow) bool {
	for _, s := range stops {
		if s.covers(at) {
			return true
		}
	}

	return false
}

// WithoutPlanned drops probe failures that belong to a planned container
// restart; successes keep counting and reset the planned run.
func WithoutPlanned(probes []*entity.Probe, stops []StopWindow) []*entity.Probe {
	if len(stops) == 0 {
		return probes
	}

	probes = sortedByTime(probes, func(p *entity.Probe) time.Time { return p.CreatedAt })
	out := make([]*entity.Probe, 0, len(probes))
	planned := false

	for i, p := range probes {
		if p.Success {
			planned = false
			out = append(out, p)

			continue
		}

		if i == 0 || probes[i-1].Success {
			planned = inPlannedStop(p.CreatedAt, stops)
		}

		if !planned {
			out = append(out, p)
		}
	}

	return out
}

// MarkPlanned marks a probe incident that started inside a planned container stop.
func MarkPlanned(i Incident, stops []StopWindow) Incident {
	if inPlannedStop(i.StartedAt, stops) {
		i.Planned = true
		i.Reason = "planned restart"
	}

	return i
}

// CrashesSince counts closed crash intervals that ended after since and
// returns the latest return time.
func CrashesSince(events []*entity.ContainerEvent, since time.Time) (int, *time.Time) {
	var (
		n    int
		last *time.Time
	)

	for _, i := range ContainerIncidents(entity.Target{}, events) {
		if !i.Crash || i.State != IncidentClosed || i.EndedAt == nil || i.EndedAt.Before(since) {
			continue
		}

		n++

		if last == nil || i.EndedAt.After(*last) {
			last = i.EndedAt
		}
	}

	return n, last
}

// WithinWindow keeps incidents that overlap the period: started in it, ended
// in it, or still open.
func WithinWindow(incidents []Incident, since time.Time) []Incident {
	out := make([]Incident, 0, len(incidents))

	for _, i := range incidents {
		switch {
		case !i.StartedAt.Before(since):
			out = append(out, i)
		case i.EndedAt != nil && !i.EndedAt.Before(since):
			out = append(out, i)
		case i.State == IncidentOpen && !i.LastKnownAt.Before(since):
			out = append(out, i)
		}
	}

	return out
}

// Stats fills open durations up to now and summarizes incidents. Planned and
// unclosed intervals never enter TotalS or LongestS.
func Stats(incidents []Incident, now time.Time) IncidentStats {
	stats := IncidentStats{Count: len(incidents)}

	for idx := range incidents {
		i := &incidents[idx]
		i.Finish(now)

		if i.Planned {
			stats.Planned++

			continue
		}

		if i.State == IncidentUnclosed || i.DurationS == nil {
			stats.Unclosed++

			continue
		}

		if i.State == IncidentOpen {
			stats.Open++
		}

		stats.TotalS += *i.DurationS
		if *i.DurationS > stats.LongestS {
			stats.LongestS = *i.DurationS
		}
	}

	return stats
}

// Finish sets DurationS: closed uses EndedAt, open counts up to now, unclosed
// stays nil because its end is unknown.
func (i *Incident) Finish(now time.Time) {
	switch i.State {
	case IncidentClosed:
		if i.DurationS == nil && i.EndedAt != nil {
			i.DurationS = durationSeconds(i.StartedAt, *i.EndedAt)
		}
	case IncidentOpen:
		if now.Before(i.StartedAt) {
			zero := int64(0)
			i.DurationS = &zero

			return
		}

		d := int64(now.Sub(i.StartedAt) / time.Second)
		i.DurationS = &d
	case IncidentUnclosed:
		i.DurationS = nil
	}
}

// CountsAs explains a Docker event on the container page.
func CountsAs(e *entity.ContainerEvent, planned bool) string {
	switch e.Event {
	case entity.ContainerDie:
		if planned {
			return countsPlanned
		}

		if exitCode(e.Details) == "0" {
			return countsNone
		}

		return countsCrash
	case entity.ContainerOOM:
		return countsCrash
	case entity.ContainerStart, entity.ContainerRestart:
		return countsRecovery
	case entity.ContainerKill, entity.ContainerDestroy:
		return countsNone
	default:
		return countsNone
	}
}

func containerReason(e *entity.ContainerEvent) string {
	switch e.Event {
	case entity.ContainerDie:
		code := exitCode(e.Details)
		if code == "" {
			return "Exited unexpectedly"
		}

		return "Exited with code " + code
	case entity.ContainerOOM:
		return "Killed after running out of memory"
	case entity.ContainerKill:
		return "Stop requested"
	case entity.ContainerStart, entity.ContainerRestart, entity.ContainerDestroy:
		return string(e.Event)
	default:
		return string(e.Event)
	}
}

func crashed(e *entity.ContainerEvent) bool {
	switch e.Event {
	case entity.ContainerOOM:
		return true
	case entity.ContainerDie:
		return exitCode(e.Details) != "0"
	case entity.ContainerKill, entity.ContainerRestart, entity.ContainerDestroy, entity.ContainerStart:
		return false
	default:
		return false
	}
}

func exitCode(detail string) string {
	for f := range strings.FieldsSeq(detail) {
		if code, ok := strings.CutPrefix(f, "exitCode="); ok {
			return code
		}
	}

	return ""
}

// sortedByTime returns a copy sorted by ascending time without touching the caller's slice.
func sortedByTime[T any](items []T, at func(T) time.Time) []T {
	out := append([]T(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return at(out[i]).Before(at(out[j])) })

	return out
}

func durationSeconds(start, end time.Time) *int64 {
	if end.Before(start) {
		zero := int64(0)

		return &zero
	}

	d := int64(end.Sub(start) / time.Second)

	return &d
}
