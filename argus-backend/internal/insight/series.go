package insight

import (
	"math"
	"time"

	"argus-collector/internal/domain/entity"

	"github.com/google/uuid"
)

// Points is how many buckets fit between since and now; the chart limit is MaxPoints.
func Points(since, now time.Time, step time.Duration) int {
	if step <= 0 || since.After(now) {
		return 0
	}

	if since.Equal(now) {
		return 1
	}

	return int(math.Ceil(float64(now.Sub(since)) / float64(step)))
}

// Timeline derives the worst state of every slot for all targets and overall.
func Timeline(in Inputs, since time.Time, slot time.Duration) TimelineResult {
	now := in.Now.UTC()
	count := Points(since, now, slot)
	out := TimelineResult{
		At:      now,
		SlotS:   int64(slot / time.Second),
		Overall: make([]SlotState, count),
		Targets: make(map[string][]SlotState),
	}

	if count <= 0 || slot <= 0 {
		return out
	}

	start := now.Add(-time.Duration(count) * slot)
	threshold := thresholdOr(in.Threshold)
	stops := containerStopsByName(in)
	alertsByTarget := alertSlots(in.Alerts, start, slot, count, now)

	overallOutage := make([]bool, count)
	overallFailed := make([]bool, count)
	overallPlanned := make([]bool, count)
	anyProbe := make([]bool, count)
	anyEvent := make([]bool, count)

	for _, target := range in.Targets {
		if target == nil {
			continue
		}

		if in.TargetID != nil && target.ID != *in.TargetID {
			continue
		}

		switch target.TargetType {
		case entity.TargetTypeProbe:
			result := probeTimeline(target, in, threshold, stops[target.Name], alertsByTarget[target.ID], start, slot, count, now)
			out.Targets[target.ID.String()] = result.slots
			aggregateTimeline(result, overallOutage, overallFailed, overallPlanned, anyProbe, anyEvent)
		case entity.TargetTypeContainer:
			result := containerTimeline(target, in, start, slot, count, now)
			out.Targets[target.ID.String()] = result.slots
			aggregateTimeline(result, overallOutage, overallFailed, overallPlanned, anyProbe, anyEvent)
		default:
		}
	}

	globalAlerts := globalAlertSlots(in.Alerts, start, slot, count, now, in.TargetID)

	for i := range count {
		switch {
		case overallOutage[i]:
			out.Overall[i] = SlotOutage
		case overallFailed[i] || globalAlerts[i]:
			out.Overall[i] = SlotFailed
		case overallPlanned[i]:
			out.Overall[i] = SlotPlanned
		case !anyProbe[i] && !anyEvent[i]:
			out.Overall[i] = SlotNoData
		default:
			out.Overall[i] = SlotOK
		}
	}

	return out
}

type timelineResult struct {
	slots    []SlotState
	hasProbe []bool
	hasEvent []bool
	outage   []bool
	failed   []bool
	planned  []bool
}

func aggregateTimeline(
	result timelineResult,
	overallOutage, overallFailed, overallPlanned, anyProbe, anyEvent []bool,
) {
	for i := range result.slots {
		if result.outage != nil && result.outage[i] {
			overallOutage[i] = true
		}

		if result.failed != nil && result.failed[i] {
			overallFailed[i] = true
		}

		if result.planned != nil && result.planned[i] {
			overallPlanned[i] = true
		}

		if result.hasProbe != nil && result.hasProbe[i] {
			anyProbe[i] = true
		}

		if result.hasEvent != nil && result.hasEvent[i] {
			anyEvent[i] = true
		}
	}
}

func probeTimeline(
	target *entity.Target,
	in Inputs,
	threshold int,
	stops []StopWindow,
	targetAlerts []bool,
	start time.Time,
	slot time.Duration,
	count int,
	now time.Time,
) timelineResult {
	probes := sortedByTime(in.Probes[target.ID], func(p *entity.Probe) time.Time { return p.CreatedAt })
	result := newTimelineResult(count)
	kept := WithoutPlanned(probes, stops)

	for _, p := range probes {
		idx, ok := slotIndex(p.CreatedAt, start, slot, count)
		if ok && !p.CreatedAt.After(now) {
			result.hasProbe[idx] = true
		}
	}

	failedProbe := make([]bool, count)
	keptProbe := make([]bool, count)
	for _, p := range kept {
		idx, ok := slotIndex(p.CreatedAt, start, slot, count)
		if !ok || p.CreatedAt.After(now) {
			continue
		}

		keptProbe[idx] = true

		if !p.Success {
			failedProbe[idx] = true
		}
	}

	incidents := ProbeIncidents(*target, probes, threshold)
	for idx := range incidents {
		incidents[idx] = MarkPlanned(incidents[idx], stops)
	}

	result.markIncidents(incidents, start, slot, count, now)

	for i := range count {
		switch {
		case result.outage[i]:
			result.slots[i] = SlotOutage
		case failedProbe[i]:
			result.failed[i] = true
			result.slots[i] = SlotFailed
		case result.planned[i]:
			result.slots[i] = SlotPlanned
		case targetAlerts != nil && targetAlerts[i]:
			result.failed[i] = true
			result.slots[i] = SlotFailed
		case keptProbe[i]:
			result.slots[i] = SlotOK
		case slotOverlapsStops(start.Add(time.Duration(i)*slot), start.Add(time.Duration(i+1)*slot), stops):
			result.planned[i] = true
			result.slots[i] = SlotPlanned
		default:
			result.slots[i] = SlotNoData
		}
	}

	return result
}

func containerTimeline(
	target *entity.Target,
	in Inputs,
	start time.Time,
	slot time.Duration,
	count int,
	now time.Time,
) timelineResult {
	events := sortedByTime(in.Events[target.ID], func(e *entity.ContainerEvent) time.Time { return e.CreatedAt })
	result := newTimelineResult(count)

	for _, e := range events {
		if e.CreatedAt.After(now) {
			continue
		}

		if idx, ok := slotIndex(e.CreatedAt, start, slot, count); ok {
			result.hasEvent[idx] = true
		}
	}

	incidents := ContainerIncidents(*target, events)
	result.markIncidents(incidents, start, slot, count, now)

	for i := range count {
		switch {
		case result.outage[i]:
			result.slots[i] = SlotOutage
		case result.planned[i]:
			result.slots[i] = SlotPlanned
		default:
			result.slots[i] = SlotNone
		}
	}

	return result
}

func newTimelineResult(count int) timelineResult {
	return timelineResult{
		slots:    make([]SlotState, count),
		hasProbe: make([]bool, count),
		hasEvent: make([]bool, count),
		outage:   make([]bool, count),
		failed:   make([]bool, count),
		planned:  make([]bool, count),
	}
}

func (r *timelineResult) markIncidents(incidents []Incident, start time.Time, slot time.Duration, count int, now time.Time) {
	for _, inc := range incidents {
		end := now
		if inc.EndedAt != nil {
			end = *inc.EndedAt
		}

		for i := range count {
			slotStart := start.Add(time.Duration(i) * slot)
			slotEnd := slotStart.Add(slot)

			if !overlaps(inc.StartedAt, end, slotStart, slotEnd) {
				continue
			}

			if inc.Planned {
				r.planned[i] = true
			} else {
				r.outage[i] = true
			}
		}
	}
}

func alertSlots(
	alerts []*entity.Alert,
	start time.Time,
	slot time.Duration,
	count int,
	now time.Time,
) map[uuid.UUID][]bool {
	out := make(map[uuid.UUID][]bool)

	for _, alert := range alerts {
		if alert == nil || alert.Severity > entity.SeverityWarning || alert.TargetID == nil || alert.CreatedAt.After(now) {
			continue
		}

		idx, ok := slotIndex(alert.CreatedAt, start, slot, count)
		if !ok {
			continue
		}

		targetAlerts := out[*alert.TargetID]
		if targetAlerts == nil {
			targetAlerts = make([]bool, count)
			out[*alert.TargetID] = targetAlerts
		}

		targetAlerts[idx] = true
	}

	return out
}

func globalAlertSlots(
	alerts []*entity.Alert,
	start time.Time,
	slot time.Duration,
	count int,
	now time.Time,
	targetID *uuid.UUID,
) []bool {
	out := make([]bool, count)

	for _, alert := range alerts {
		if alert == nil || alert.Severity > entity.SeverityWarning || alert.CreatedAt.After(now) {
			continue
		}

		if targetID != nil && (alert.TargetID == nil || *alert.TargetID != *targetID) {
			continue
		}

		idx, ok := slotIndex(alert.CreatedAt, start, slot, count)
		if ok {
			out[idx] = true
		}
	}

	return out
}

// Latency derives p95 per bucket. Successful checks only; planned failures
// are dropped and an empty bucket stays nil rather than zero.
func Latency(in Inputs, since time.Time, bucket time.Duration, all bool) LatencySeries {
	now := in.Now.UTC()
	count := Points(since, now, bucket)
	out := LatencySeries{
		At:      now,
		BucketS: int64(bucket / time.Second),
		Series:  make(map[string][]LatencyPoint),
	}

	if count <= 0 || bucket <= 0 {
		return out
	}

	start := now.Add(-time.Duration(count) * bucket)
	stops := containerStopsByName(in)
	active := activeProbeTargets(in)

	if all {
		acc := newBucketAccs(count)
		for _, target := range active {
			acc.fill(WithoutPlanned(in.Probes[target.ID], stops[target.Name]), start, bucket, count, now)
		}

		out.Series["all"] = acc.points(start, bucket)

		return out
	}

	for _, target := range active {
		acc := newBucketAccs(count)
		acc.fill(WithoutPlanned(in.Probes[target.ID], stops[target.Name]), start, bucket, count, now)
		out.Series[target.ID.String()] = acc.points(start, bucket)
	}

	return out
}

func activeProbeTargets(in Inputs) []*entity.Target {
	out := make([]*entity.Target, 0, len(in.Targets))

	for _, target := range in.Targets {
		if target == nil || target.TargetType != entity.TargetTypeProbe {
			continue
		}

		if in.TargetID != nil && target.ID != *in.TargetID {
			continue
		}

		out = append(out, target)
	}

	return out
}

type bucketAcc struct {
	checks    int
	latencies []float64
}

type bucketAccs []bucketAcc

func newBucketAccs(count int) bucketAccs {
	return make(bucketAccs, count)
}

func (b bucketAccs) fill(probes []*entity.Probe, start time.Time, bucket time.Duration, count int, now time.Time) {
	for _, p := range probes {
		if p.CreatedAt.After(now) {
			continue
		}

		idx := int(p.CreatedAt.Sub(start) / bucket)
		if idx < 0 {
			continue
		}

		if idx >= count {
			idx = count - 1
		}

		b[idx].checks++

		if p.Success {
			b[idx].latencies = append(b[idx].latencies, float64(p.Latency)/1000)
		}
	}
}

func (b bucketAccs) points(start time.Time, bucket time.Duration) []LatencyPoint {
	out := make([]LatencyPoint, len(b))

	for i := range b {
		out[i].T = start.Add(time.Duration(i) * bucket).UTC()
		out[i].Checks = b[i].checks

		if p95, ok := p95MS(b[i].latencies); ok {
			out[i].P95MS = &p95
		}
	}

	return out
}

// UptimeDaily builds the target × day table in loc. Today is never closed.
func UptimeDaily(in Inputs, days int, loc *time.Location) DailyResponse {
	if loc == nil {
		loc = time.UTC
	}

	now := in.Now.UTC()
	out := DailyResponse{At: now, Days: make([]Day, 0, max(days, 0))}
	if days <= 0 {
		return out
	}

	nowLocal := in.Now.In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	threshold := thresholdOr(in.Threshold)
	stops := containerStopsByName(in)
	targets := activeProbeTargets(in)
	incidents := make(map[uuid.UUID][]Incident, len(targets))

	for _, target := range targets {
		found := ProbeIncidents(*target, in.Probes[target.ID], threshold)
		for idx := range found {
			found[idx] = MarkPlanned(found[idx], stops[target.Name])
		}

		incidents[target.ID] = found
	}

	for offset := days - 1; offset >= 0; offset-- {
		dayLocal := todayStart.AddDate(0, 0, -offset)
		dayEndLocal := dayLocal.AddDate(0, 0, 1)
		day := Day{
			Date:    dayLocal.Format("2006-01-02"),
			Closed:  !sameDay(dayLocal, todayStart),
			Targets: make(map[string]DayCell, len(targets)),
		}

		for _, target := range targets {
			day.Targets[target.ID.String()] = uptimeDayCell(
				target,
				in,
				incidents[target.ID],
				stops[target.Name],
				dayLocal,
				dayEndLocal,
				now,
			)
		}

		out.Days = append(out.Days, day)
	}

	return out
}

func uptimeDayCell(
	target *entity.Target,
	in Inputs,
	incidents []Incident,
	stops []StopWindow,
	dayStartLocal time.Time,
	dayEndLocal time.Time,
	now time.Time,
) DayCell {
	dayStart := dayStartLocal.UTC()
	dayEnd := dayEndLocal.UTC()

	dayProbes := make([]*entity.Probe, 0)
	for _, p := range in.Probes[target.ID] {
		if p.CreatedAt.After(now) || p.CreatedAt.Before(dayStart) || !p.CreatedAt.Before(dayEnd) {
			continue
		}

		dayProbes = append(dayProbes, p)
	}

	kept := WithoutPlanned(dayProbes, stops)
	cell := DayCell{Checks: len(kept)}

	for _, p := range kept {
		if p.Success {
			cell.Successes++
		}
	}

	cell.Worst = SlotNoData
	if cell.Checks > 0 {
		cell.Worst = SlotOK

		if cell.Successes < cell.Checks {
			cell.Worst = SlotFailed
		}
	}

	for _, inc := range incidents {
		if inc.Planned {
			continue
		}

		end := now
		if inc.EndedAt != nil {
			end = *inc.EndedAt
		}

		if overlaps(inc.StartedAt, end, dayStart, dayEnd) {
			cell.Worst = SlotOutage

			break
		}
	}

	return cell
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func slotIndex(at, start time.Time, slot time.Duration, count int) (int, bool) {
	if at.Before(start) {
		return 0, false
	}

	idx := int(at.Sub(start) / slot)
	if idx < 0 {
		return 0, false
	}

	if idx >= count {
		if at.Equal(start.Add(time.Duration(count) * slot)) {
			idx = count - 1
		} else {
			return 0, false
		}
	}

	return idx, true
}

func slotOverlapsStops(slotStart, slotEnd time.Time, stops []StopWindow) bool {
	for _, stop := range stops {
		if stop.To == nil {
			if slotEnd.After(stop.From) || slotStart.Equal(stop.From) {
				return true
			}

			continue
		}

		if overlaps(stop.From, stop.To.Add(PlannedRestartSlack), slotStart, slotEnd) {
			return true
		}
	}

	return false
}

func overlaps(start, end, slotStart, slotEnd time.Time) bool {
	if end.Equal(start) {
		return !start.Before(slotStart) && start.Before(slotEnd)
	}

	return start.Before(slotEnd) && end.After(slotStart)
}
