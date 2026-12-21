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

func TestProbeIncidentMeasuresClosedDowntime(t *testing.T) {
	t.Parallel()

	tgt := entity.Target{ID: uuid.New(), Name: "api", TargetType: entity.TargetTypeProbe}
	start := testNow.Add(-3 * time.Hour)
	probes := []*entity.Probe{
		probe(tgt.ID, start, true, 10),
		probe(tgt.ID, start.Add(time.Minute), false, 0),
		probe(tgt.ID, start.Add(2*time.Minute), false, 0),
		probe(tgt.ID, start.Add(6*time.Minute), true, 12),
	}

	got := insight.ProbeIncidents(tgt, probes, 2)
	require.Len(t, got, 1)

	inc := got[0]
	assert.Equal(t, insight.IncidentClosed, inc.State)
	assert.Equal(t, "probe failed", inc.Reason)
	assert.True(t, inc.StartedAtKnown)
	require.NotNil(t, inc.DurationS)
	assert.Equal(t, int64(300), *inc.DurationS)

	stats := insight.Stats(got, testNow)
	assert.Equal(t, 1, stats.Count)
	assert.Equal(t, int64(300), stats.TotalS)
	assert.Equal(t, int64(300), stats.LongestS)
	assert.Equal(t, 0, stats.Unclosed)
}

func TestOutageStartedBeforeLoadedDataIsMarkedUnknown(t *testing.T) {
	t.Parallel()

	tgt := entity.Target{ID: uuid.New(), Name: "api", TargetType: entity.TargetTypeProbe}
	start := testNow.Add(-10 * time.Minute)
	probes := []*entity.Probe{
		probe(tgt.ID, start, false, 0),
		probe(tgt.ID, start.Add(time.Minute), false, 0),
		probe(tgt.ID, start.Add(5*time.Minute), true, 10),
	}

	got := insight.ProbeIncidents(tgt, probes, 2)
	require.Len(t, got, 1)

	assert.False(t, got[0].StartedAtKnown)
	assert.True(t, got[0].StartedAt.Equal(start))
	require.NotNil(t, got[0].DurationS)
	assert.Equal(t, int64(300), *got[0].DurationS)
}

func TestOutageAfterSuccessHasKnownStart(t *testing.T) {
	t.Parallel()

	tgt := entity.Target{ID: uuid.New(), Name: "api", TargetType: entity.TargetTypeProbe}
	start := testNow.Add(-10 * time.Minute)
	probes := []*entity.Probe{
		probe(tgt.ID, start, true, 10),
		probe(tgt.ID, start.Add(time.Minute), false, 0),
		probe(tgt.ID, start.Add(2*time.Minute), false, 0),
		probe(tgt.ID, start.Add(3*time.Minute), true, 10),
	}

	got := insight.ProbeIncidents(tgt, probes, 2)
	require.Len(t, got, 1)

	assert.True(t, got[0].StartedAtKnown)
	assert.True(t, got[0].StartedAt.Equal(start.Add(time.Minute)))
	require.NotNil(t, got[0].DurationS)
	assert.Equal(t, int64(120), *got[0].DurationS)
}

func TestProbeOutageWaitsForFailureThreshold(t *testing.T) {
	t.Parallel()

	tgt := entity.Target{ID: uuid.New(), Name: "api", TargetType: entity.TargetTypeProbe}
	start := testNow.Add(-2 * time.Hour)
	probes := []*entity.Probe{
		probe(tgt.ID, start.Add(time.Minute), false, 0),
		probe(tgt.ID, start.Add(2*time.Minute), false, 0),
		probe(tgt.ID, start.Add(3*time.Minute), true, 10),
		probe(tgt.ID, start.Add(10*time.Minute), false, 0),
		probe(tgt.ID, start.Add(11*time.Minute), false, 0),
		probe(tgt.ID, start.Add(12*time.Minute), false, 0),
		probe(tgt.ID, start.Add(13*time.Minute), true, 10),
	}

	got := insight.ProbeIncidents(tgt, probes, 3)
	require.Len(t, got, 1)
	assert.True(t, got[0].StartedAt.Equal(start.Add(10*time.Minute)))
	assert.Equal(t, insight.IncidentClosed, got[0].State)
}

func TestStatsOpenIncidentCountsTillNow(t *testing.T) {
	t.Parallel()

	tgt := entity.Target{ID: uuid.New(), Name: "api", TargetType: entity.TargetTypeProbe}
	start := testNow.Add(-41 * time.Minute)
	probes := []*entity.Probe{
		probe(tgt.ID, start, false, 0),
		probe(tgt.ID, start.Add(40*time.Minute), false, 0),
	}

	got := insight.ProbeIncidents(tgt, probes, 2)
	require.Len(t, got, 1)
	assert.Equal(t, insight.IncidentOpen, got[0].State)
	assert.Nil(t, got[0].DurationS)

	stats := insight.Stats(got, testNow)
	assert.Equal(t, 1, stats.Open)
	assert.Equal(t, int64(2460), stats.TotalS)
	require.NotNil(t, got[0].DurationS)
	assert.Equal(t, int64(2460), *got[0].DurationS)
}

func TestContainerIncidentMetricsAndReasons(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	tgt := entity.Target{ID: id, Name: "worker", TargetType: entity.TargetTypeContainer}

	t.Run("die closed by restart", func(t *testing.T) {
		t.Parallel()

		start := testNow.Add(-90 * time.Minute)
		events := []*entity.ContainerEvent{
			event(id, start, entity.ContainerDie, "name=worker image=nginx:1 exitCode=137"),
			event(id, start.Add(4*time.Minute), entity.ContainerRestart, "name=worker image=nginx:1"),
		}

		got := insight.ContainerIncidents(tgt, events)
		require.Len(t, got, 1)
		assert.Equal(t, insight.IncidentClosed, got[0].State)
		assert.Equal(t, "Exited with code 137", got[0].Reason)
		require.NotNil(t, got[0].DurationS)
		assert.Equal(t, int64(240), *got[0].DurationS)
		assert.True(t, got[0].Crash)
	})

	t.Run("die closed by start", func(t *testing.T) {
		t.Parallel()

		start := testNow.Add(-2 * time.Hour)
		events := []*entity.ContainerEvent{
			event(id, start, entity.ContainerDie, "exitCode=1"),
			event(id, start.Add(3*time.Minute), entity.ContainerStart, ""),
		}

		got := insight.ContainerIncidents(tgt, events)
		require.Len(t, got, 1)
		assert.Equal(t, insight.IncidentClosed, got[0].State)
		assert.Equal(t, "Exited with code 1", got[0].Reason)
	})

	t.Run("die without return is unclosed and has no duration", func(t *testing.T) {
		t.Parallel()

		events := []*entity.ContainerEvent{
			event(id, testNow.Add(-40*time.Minute), entity.ContainerDie, "exitCode=137"),
		}

		got := insight.ContainerIncidents(tgt, events)
		require.Len(t, got, 1)
		assert.Equal(t, insight.IncidentUnclosed, got[0].State)
		assert.Nil(t, got[0].DurationS)

		stats := insight.Stats(got, testNow)
		assert.Equal(t, 1, stats.Count)
		assert.Equal(t, 1, stats.Unclosed)
		assert.Equal(t, int64(0), stats.TotalS)
	})

	t.Run("exit code zero is not a crash", func(t *testing.T) {
		t.Parallel()

		events := []*entity.ContainerEvent{
			event(id, testNow.Add(-time.Hour), entity.ContainerDie, "exitCode=0"),
			event(id, testNow.Add(-50*time.Minute), entity.ContainerStart, ""),
		}

		got := insight.ContainerIncidents(tgt, events)
		require.Len(t, got, 1)
		assert.Equal(t, "Exited with code 0", got[0].Reason)
		assert.False(t, got[0].Crash)
	})

	t.Run("oom reason", func(t *testing.T) {
		t.Parallel()

		events := []*entity.ContainerEvent{
			event(id, testNow.Add(-time.Hour), entity.ContainerOOM, ""),
			event(id, testNow.Add(-50*time.Minute), entity.ContainerStart, ""),
		}

		got := insight.ContainerIncidents(tgt, events)
		require.Len(t, got, 1)
		assert.Equal(t, "Killed after running out of memory", got[0].Reason)
		assert.True(t, got[0].Crash)
	})
}

func TestKillAndDiePairIsOnePlannedOutage(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	tgt := entity.Target{ID: id, Name: "worker", TargetType: entity.TargetTypeContainer}
	stopped := testNow.Add(-30 * time.Minute)
	events := []*entity.ContainerEvent{
		event(id, stopped, entity.ContainerKill, "signal=15"),
		event(id, stopped.Add(time.Second), entity.ContainerDie, "exitCode=0"),
		event(id, stopped.Add(7*time.Minute), entity.ContainerStart, ""),
	}

	got := insight.ContainerIncidents(tgt, events)
	require.Len(t, got, 1)
	assert.Equal(t, insight.IncidentClosed, got[0].State)
	assert.True(t, got[0].Planned)
	assert.Equal(t, "planned restart", got[0].Reason)

	stats := insight.Stats(got, testNow)
	assert.Equal(t, 1, stats.Count)
	assert.Equal(t, 1, stats.Planned)
	assert.Equal(t, int64(0), stats.TotalS)
	assert.Equal(t, 0, stats.Unclosed)
}

func TestIncidentDerivationKeepsEventOrder(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	tgt := entity.Target{ID: id, Name: "worker", TargetType: entity.TargetTypeContainer}
	base := testNow.Add(-3 * time.Hour)
	events := []*entity.ContainerEvent{
		event(id, base.Add(time.Hour), entity.ContainerKill, "last"),
		event(id, base, entity.ContainerKill, "first"),
		event(id, base.Add(time.Minute), entity.ContainerDie, "second"),
		event(id, base.Add(2*time.Minute), entity.ContainerStart, "third"),
	}

	_ = insight.ContainerIncidents(tgt, events)
	assert.Equal(t, "last", events[0].Details)
	assert.Equal(t, "first", events[1].Details)
}

func TestPlannedRestartIsLeftOutOfUptimeAndDowntime(t *testing.T) {
	t.Parallel()

	container := entity.Target{ID: uuid.New(), Name: "immich", TargetType: entity.TargetTypeContainer}
	probeTarget := entity.Target{ID: uuid.New(), Name: "immich", TargetType: entity.TargetTypeProbe}
	stopped := testNow.Add(-2 * time.Hour)
	events := []*entity.ContainerEvent{
		event(container.ID, stopped, entity.ContainerKill, "signal=15"),
		event(container.ID, stopped.Add(5*time.Second), entity.ContainerDie, "exitCode=0"),
		event(container.ID, stopped.Add(time.Minute), entity.ContainerStart, ""),
	}
	probes := []*entity.Probe{
		probe(probeTarget.ID, stopped.Add(-time.Minute), true, 10),
		probe(probeTarget.ID, stopped.Add(20*time.Second), false, 0),
		probe(probeTarget.ID, stopped.Add(50*time.Second), false, 0),
		probe(probeTarget.ID, stopped.Add(80*time.Second), true, 10),
		probe(probeTarget.ID, stopped.Add(time.Hour), false, 0),
		probe(probeTarget.ID, stopped.Add(time.Hour+time.Minute), true, 10),
	}

	in := input([]*entity.Target{&container, &probeTarget}, map[uuid.UUID][]*entity.Probe{probeTarget.ID: probes}, map[uuid.UUID][]*entity.ContainerEvent{container.ID: events})
	incidents := insight.ContainerIncidents(container, events)
	stops := insight.PlannedStops(incidents)
	require.Len(t, stops, 1)

	pIncidents := insight.ProbeIncidents(probeTarget, probes, 2)
	for idx := range pIncidents {
		pIncidents[idx] = insight.MarkPlanned(pIncidents[idx], stops)
	}

	plannedProbe := 0
	for _, inc := range pIncidents {
		if inc.Planned {
			plannedProbe++
		}
	}

	assert.Equal(t, 1, plannedProbe)

	statuses := insight.Status(in)
	var probeStatus, containerStatus *insight.TargetStatus
	for idx := range statuses {
		if statuses[idx].Kind == entity.TargetTypeProbe {
			probeStatus = &statuses[idx]
		} else {
			containerStatus = &statuses[idx]
		}
	}

	require.NotNil(t, probeStatus)
	require.NotNil(t, probeStatus.Probe)
	assert.Equal(t, 4, probeStatus.Probe.Checks24h)
	assert.Equal(t, 3, probeStatus.Probe.Successes24h)
	assert.Equal(t, 1, probeStatus.Outages24h.Planned)
	require.NotNil(t, containerStatus)
	assert.Equal(t, 1, containerStatus.Outages24h.Planned)
	assert.Equal(t, int64(0), containerStatus.Outages24h.TotalS)

	points := insight.Latency(in, testNow.Add(-24*time.Hour), time.Hour, true)
	totalChecks := 0
	for _, point := range points.Series["all"] {
		totalChecks += point.Checks
	}

	assert.Equal(t, 4, totalChecks)
}

func TestCountsAs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		event   entity.ContainerEvent
		planned bool
		want    string
	}{
		{name: "die nonzero", event: entity.ContainerEvent{Event: entity.ContainerDie, Details: "exitCode=137"}, want: "crash"},
		{name: "die zero", event: entity.ContainerEvent{Event: entity.ContainerDie, Details: "exitCode=0"}, want: "none"},
		{name: "die planned", event: entity.ContainerEvent{Event: entity.ContainerDie, Details: "exitCode=0"}, planned: true, want: "planned"},
		{name: "oom", event: entity.ContainerEvent{Event: entity.ContainerOOM}, want: "crash"},
		{name: "start", event: entity.ContainerEvent{Event: entity.ContainerStart}, want: "recovery"},
		{name: "restart", event: entity.ContainerEvent{Event: entity.ContainerRestart}, want: "recovery"},
		{name: "kill", event: entity.ContainerEvent{Event: entity.ContainerKill}, want: "none"},
		{name: "destroy", event: entity.ContainerEvent{Event: entity.ContainerDestroy}, want: "none"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, insight.CountsAs(&tc.event, tc.planned))
		})
	}
}

func TestCrashesSince(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	first := testNow.Add(-30 * time.Minute)
	second := testNow.Add(-5 * time.Minute)
	events := []*entity.ContainerEvent{
		event(id, first, entity.ContainerDie, "exitCode=1"),
		event(id, first.Add(time.Minute), entity.ContainerStart, ""),
		event(id, second, entity.ContainerDie, "exitCode=1"),
		event(id, second.Add(time.Minute), entity.ContainerStart, ""),
	}

	n, last := insight.CrashesSince(events, testNow.Add(-15*time.Minute))
	assert.Equal(t, 1, n)
	require.NotNil(t, last)
	assert.True(t, last.Equal(second.Add(time.Minute)))
}
