package insight_test

import (
	"testing"
	"time"

	"argus-collector/internal/domain/entity"
	"argus-collector/internal/insight"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimelineNoProbesIsNoData(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}

	in := input([]*entity.Target{probeTarget}, nil, nil)
	got := insight.Timeline(in, testNow.Add(-2*time.Hour), 30*time.Minute)
	require.Len(t, got.Overall, 4)

	for _, slot := range got.Overall {
		assert.Equal(t, insight.SlotNoData, slot)
	}

	require.Len(t, got.Targets[probeTarget.ID.String()], 4)
	for _, slot := range got.Targets[probeTarget.ID.String()] {
		assert.Equal(t, insight.SlotNoData, slot)
	}
}

func TestTimelineWorstStateWins(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}
	since := testNow.Add(-2 * time.Hour)
	slot0 := since
	slot1 := since.Add(30 * time.Minute)
	slot2 := since.Add(time.Hour)
	slot3 := since.Add(90 * time.Minute)

	probes := []*entity.Probe{
		probe(probeTarget.ID, slot0.Add(5*time.Minute), false, 0),
		probe(probeTarget.ID, slot0.Add(10*time.Minute), false, 0),
		probe(probeTarget.ID, slot0.Add(15*time.Minute), true, 10),
		probe(probeTarget.ID, slot1.Add(5*time.Minute), false, 0),
		probe(probeTarget.ID, slot3.Add(5*time.Minute), true, 10),
	}
	alertAt := slot2.Add(5 * time.Minute)
	alerts := []*entity.Alert{
		{ID: 1, TargetID: &probeTarget.ID, Severity: entity.SeverityWarning, Details: "warning", CreatedAt: alertAt},
	}

	in := input([]*entity.Target{probeTarget}, map[uuid.UUID][]*entity.Probe{probeTarget.ID: probes}, nil)
	in.Alerts = alerts
	got := insight.Timeline(in, since, 30*time.Minute)
	require.Len(t, got.Overall, 4)
	assert.Equal(t, []insight.SlotState{insight.SlotOutage, insight.SlotFailed, insight.SlotFailed, insight.SlotOK}, got.Overall)

	slots := got.Targets[probeTarget.ID.String()]
	require.Len(t, slots, 4)
	assert.Equal(t, []insight.SlotState{insight.SlotOutage, insight.SlotFailed, insight.SlotFailed, insight.SlotOK}, slots)
}

func TestTimelineContainerSlots(t *testing.T) {
	t.Parallel()

	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "web-frontend",
		Source:     "web-frontend",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}
	since := testNow.Add(-2 * time.Hour)
	firstSlot := since.Add(5 * time.Minute)
	secondSlot := since.Add(35 * time.Minute)
	events := []*entity.ContainerEvent{
		event(containerTarget.ID, firstSlot, entity.ContainerDie, "exitCode=137"),
		event(containerTarget.ID, firstSlot.Add(time.Minute), entity.ContainerStart, ""),
		event(containerTarget.ID, secondSlot, entity.ContainerKill, "signal=15"),
		event(containerTarget.ID, secondSlot.Add(5*time.Second), entity.ContainerDie, "exitCode=0"),
		event(containerTarget.ID, secondSlot.Add(time.Minute), entity.ContainerStart, ""),
	}

	in := input(
		[]*entity.Target{containerTarget},
		nil,
		map[uuid.UUID][]*entity.ContainerEvent{containerTarget.ID: events},
	)
	got := insight.Timeline(in, since, 30*time.Minute)
	require.Len(t, got.Overall, 4)

	slots := got.Targets[containerTarget.ID.String()]
	require.Len(t, slots, 4)
	assert.Equal(t, []insight.SlotState{insight.SlotOutage, insight.SlotPlanned, insight.SlotNone, insight.SlotNone}, slots)
}

func TestLatencyGapsAndAllGroup(t *testing.T) {
	t.Parallel()

	first := &entity.Target{
		ID:         uuid.New(),
		Name:       "first",
		Source:     "https://first.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}
	second := &entity.Target{
		ID:         uuid.New(),
		Name:       "second",
		Source:     "https://second.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}
	since := testNow.Add(-2 * time.Hour)
	bucket := 30 * time.Minute

	firstProbes := []*entity.Probe{
		probe(first.ID, since.Add(5*time.Minute), true, 100),
		probe(first.ID, since.Add(10*time.Minute), true, 200),
		probe(first.ID, since.Add(time.Hour+5*time.Minute), false, 0),
		probe(first.ID, since.Add(time.Hour+10*time.Minute), false, 0),
		probe(first.ID, since.Add(90*time.Minute+5*time.Minute), true, 300),
	}
	secondProbes := []*entity.Probe{
		probe(second.ID, since.Add(5*time.Minute), true, 50),
	}

	in := input(
		[]*entity.Target{first, second},
		map[uuid.UUID][]*entity.Probe{first.ID: firstProbes, second.ID: secondProbes},
		nil,
	)

	perTarget := insight.Latency(in, since, bucket, false)
	firstPoints := perTarget.Series[first.ID.String()]
	require.Len(t, firstPoints, 4)
	assert.Equal(t, 2, firstPoints[0].Checks)
	require.NotNil(t, firstPoints[0].P95MS)
	assert.Equal(t, 200.0, *firstPoints[0].P95MS)
	assert.Equal(t, 0, firstPoints[1].Checks)
	assert.Nil(t, firstPoints[1].P95MS)
	assert.Equal(t, 2, firstPoints[2].Checks)
	assert.Nil(t, firstPoints[2].P95MS)
	assert.Equal(t, 1, firstPoints[3].Checks)
	require.NotNil(t, firstPoints[3].P95MS)
	assert.Equal(t, 300.0, *firstPoints[3].P95MS)

	all := insight.Latency(in, since, bucket, true)
	require.Len(t, all.Series, 1)
	allPoints := all.Series["all"]
	require.Len(t, allPoints, 4)
	assert.Equal(t, 3, allPoints[0].Checks)
	assert.Equal(t, 0, allPoints[1].Checks)
	assert.Nil(t, allPoints[1].P95MS)
	assert.Equal(t, 2, allPoints[2].Checks)
	assert.Nil(t, allPoints[2].P95MS)
}

func TestUptimeDailyRespectsTimezone(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	probeTime := time.Date(2026, 12, 20, 23, 30, 0, 0, time.UTC)
	in := input([]*entity.Target{probeTarget}, map[uuid.UUID][]*entity.Probe{probeTarget.ID: {probe(probeTarget.ID, probeTime, true, 10)}}, nil)
	in.Now = now

	loc, err := time.LoadLocation("Asia/Bishkek")
	require.NoError(t, err)

	got := insight.UptimeDaily(in, 2, loc)
	require.Len(t, got.Days, 2)
	assert.Equal(t, "2026-12-20", got.Days[0].Date)
	assert.True(t, got.Days[0].Closed)
	assert.Equal(t, 0, got.Days[0].Targets[probeTarget.ID.String()].Checks)

	assert.Equal(t, "2026-12-21", got.Days[1].Date)
	assert.False(t, got.Days[1].Closed)
	assert.Equal(t, 1, got.Days[1].Targets[probeTarget.ID.String()].Checks)
	assert.Equal(t, 1, got.Days[1].Targets[probeTarget.ID.String()].Successes)
	assert.Equal(t, insight.SlotOK, got.Days[1].Targets[probeTarget.ID.String()].Worst)
}

func TestUptimeDailyBerlinDST(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-24 * time.Hour),
	}
	now := time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC)
	beforeMidnight := time.Date(2026, 3, 28, 22, 30, 0, 0, time.UTC) // 23:30 CET on Mar 28
	afterMidnight := time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC)   // 01:30 CET on Mar 29
	afterJump := time.Date(2026, 3, 29, 1, 30, 0, 0, time.UTC)       // 03:30 CEST on Mar 29

	probes := []*entity.Probe{
		probe(probeTarget.ID, beforeMidnight, true, 10),
		probe(probeTarget.ID, afterMidnight, true, 10),
		probe(probeTarget.ID, afterJump, true, 10),
	}
	in := input([]*entity.Target{probeTarget}, map[uuid.UUID][]*entity.Probe{probeTarget.ID: probes}, nil)
	in.Now = now

	loc, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)

	got := insight.UptimeDaily(in, 2, loc)
	require.Len(t, got.Days, 2)
	assert.Equal(t, "2026-03-28", got.Days[0].Date)
	assert.Equal(t, 1, got.Days[0].Targets[probeTarget.ID.String()].Checks)
	assert.Equal(t, "2026-03-29", got.Days[1].Date)
	assert.Equal(t, 2, got.Days[1].Targets[probeTarget.ID.String()].Checks)
}

func TestUptimeDailyExcludesPlannedAndGaps(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "app",
		Source:     "https://app.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-72 * time.Hour),
	}
	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "app",
		Source:     "app",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-72 * time.Hour),
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

	// Day 19: no probes at all.
	// Day 20: one real outage.
	day20Start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	outageProbes := make([]*entity.Probe, 0, 3)
	outageProbes = append(outageProbes,
		probe(probeTarget.ID, day20Start, false, 0),
		probe(probeTarget.ID, day20Start.Add(time.Minute), false, 0),
		probe(probeTarget.ID, day20Start.Add(5*time.Minute), true, 10),
	)

	// Day 21: planned restart around 10:50 UTC; failures inside are excluded.
	stop := time.Date(2026, 12, 21, 10, 50, 0, 0, time.UTC)
	todayProbes := []*entity.Probe{
		probe(probeTarget.ID, time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC), true, 10),
		probe(probeTarget.ID, stop.Add(20*time.Second), false, 0),
		probe(probeTarget.ID, stop.Add(40*time.Second), false, 0),
		probe(probeTarget.ID, time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC), true, 10),
		probe(probeTarget.ID, time.Date(2026, 12, 21, 11, 30, 0, 0, time.UTC), false, 0),
	}
	events := []*entity.ContainerEvent{
		event(containerTarget.ID, stop, entity.ContainerKill, "signal=15"),
		event(containerTarget.ID, stop.Add(5*time.Second), entity.ContainerDie, "exitCode=0"),
		event(containerTarget.ID, stop.Add(time.Minute), entity.ContainerStart, ""),
	}

	probes := append(outageProbes, todayProbes...)
	in := input(
		[]*entity.Target{probeTarget, containerTarget},
		map[uuid.UUID][]*entity.Probe{probeTarget.ID: probes},
		map[uuid.UUID][]*entity.ContainerEvent{containerTarget.ID: events},
	)
	in.Now = now

	got := insight.UptimeDaily(in, 3, time.UTC)
	require.Len(t, got.Days, 3)

	day19 := got.Days[0].Targets[probeTarget.ID.String()]
	assert.True(t, got.Days[0].Closed)
	assert.Equal(t, 0, day19.Checks)
	assert.Equal(t, insight.SlotNoData, day19.Worst)

	day20 := got.Days[1].Targets[probeTarget.ID.String()]
	assert.True(t, got.Days[1].Closed)
	assert.Equal(t, 3, day20.Checks)
	assert.Equal(t, 1, day20.Successes)
	assert.Equal(t, insight.SlotOutage, day20.Worst)

	day21 := got.Days[2].Targets[probeTarget.ID.String()]
	assert.False(t, got.Days[2].Closed)
	assert.Equal(t, 3, day21.Checks)
	assert.Equal(t, 2, day21.Successes)
	assert.Equal(t, insight.SlotFailed, day21.Worst)
}

func TestPointsLimit(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	assert.Equal(t, 336, insight.Points(now.Add(-7*24*time.Hour), now, 30*time.Minute))
	assert.Equal(t, 672, insight.Points(now.Add(-14*24*time.Hour), now, 30*time.Minute))
	assert.Equal(t, 96, insight.Points(now.Add(-24*time.Hour), now, 15*time.Minute))
}

func TestPointsIgnoresClockDrift(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 4, 0, 0, 0, time.UTC)
	// The handler parses since=24h a moment before the service reads its own clock.
	assert.Equal(t, 48, insight.Points(now.Add(-24*time.Hour), now.Add(500*time.Microsecond), 30*time.Minute))
	assert.Equal(t, 96, insight.Points(now.Add(-24*time.Hour), now.Add(2*time.Millisecond), 15*time.Minute))
}
