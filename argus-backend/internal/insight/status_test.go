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

func TestStatusTargetWithoutChecks(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "fresh",
		Source:     "https://fresh.local/health",
		Status:     "unknown",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-time.Hour),
	}

	got := insight.Status(input([]*entity.Target{probeTarget}, nil, nil))
	require.Len(t, got, 1)

	status := got[0]
	require.NotNil(t, status.Probe)
	assert.Equal(t, 0, status.Probe.Checks24h)
	assert.Equal(t, 0, status.Probe.Successes24h)
	assert.Nil(t, status.Probe.P95MS24h)
	assert.Nil(t, status.Probe.LastCheckedAt)
	assert.Nil(t, status.Probe.LastSuccessAt)
	assert.Nil(t, status.Probe.FirstCheckedAt24h)
	assert.Nil(t, status.Probe.LastError)
	assert.Nil(t, status.StatusSince)
	assert.Equal(t, insight.IncidentStats{}, status.Outages24h)
}

func TestStatusDownTargetFacts(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "minio",
		Source:     "https://s3.local/minio/health",
		Status:     "down",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-30 * 24 * time.Hour),
	}

	probes := make([]*entity.Probe, 0, 44)
	probes = append(probes,
		probe(probeTarget.ID, testNow.Add(-43*time.Minute), true, 91),
		probe(probeTarget.ID, testNow.Add(-42*time.Minute), true, 95),
	)
	for i := range 42 {
		probes = append(probes, probe(probeTarget.ID, testNow.Add(-41*time.Minute+time.Duration(i)*time.Minute), false, 0))
	}

	now := testNow
	in := input([]*entity.Target{probeTarget}, map[uuid.UUID][]*entity.Probe{probeTarget.ID: probes}, nil)
	in.LastError = map[uuid.UUID]insight.ErrorAt{
		probeTarget.ID: {Text: "context deadline exceeded", At: now.Add(-30 * time.Second)},
	}

	got := insight.Status(in)
	require.Len(t, got, 1)

	status := got[0]
	require.NotNil(t, status.Probe)
	assert.Equal(t, 44, status.Probe.Checks24h)
	assert.Equal(t, 2, status.Probe.Successes24h)
	assert.Nil(t, status.Probe.LastLatencyMS)
	require.NotNil(t, status.Probe.P95MS24h)
	assert.Equal(t, 95.0, *status.Probe.P95MS24h)
	require.NotNil(t, status.Probe.LastCheckedAt)
	assert.True(t, status.Probe.LastCheckedAt.Equal(now))
	require.NotNil(t, status.Probe.LastSuccessAt)
	assert.True(t, status.Probe.LastSuccessAt.Equal(now.Add(-42*time.Minute)))
	require.NotNil(t, status.Probe.LastSuccessLatencyMS)
	assert.Equal(t, 95.0, *status.Probe.LastSuccessLatencyMS)
	require.NotNil(t, status.Probe.FirstCheckedAt24h)
	assert.True(t, status.Probe.FirstCheckedAt24h.Equal(now.Add(-43*time.Minute)))
	require.NotNil(t, status.Probe.LastError)
	assert.Equal(t, "context deadline exceeded", *status.Probe.LastError)
	require.NotNil(t, status.StatusSince)
	assert.True(t, status.StatusSince.Equal(now.Add(-41*time.Minute)))
	assert.Equal(t, 1, status.Outages24h.Count)
	assert.Equal(t, 1, status.Outages24h.Open)
	assert.Equal(t, int64(2460), status.Outages24h.TotalS)
}

func TestStatusP95ExcludesFailuresAndPlanned(t *testing.T) {
	t.Parallel()

	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "app",
		Source:     "https://app.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-30 * 24 * time.Hour),
	}
	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "app",
		Source:     "app",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-30 * 24 * time.Hour),
	}

	probes := []*entity.Probe{
		probe(probeTarget.ID, testNow.Add(-2*time.Hour), true, 10),
		probe(probeTarget.ID, testNow.Add(-90*time.Minute), true, 20),
		probe(probeTarget.ID, testNow.Add(-80*time.Minute), false, 500),
		probe(probeTarget.ID, testNow.Add(-70*time.Minute), true, 30),
		probe(probeTarget.ID, testNow.Add(-60*time.Minute+20*time.Second), false, 999),
	}
	stop := testNow.Add(-time.Hour)
	events := []*entity.ContainerEvent{
		event(containerTarget.ID, stop, entity.ContainerKill, "signal=15"),
		event(containerTarget.ID, stop.Add(5*time.Second), entity.ContainerDie, "exitCode=0"),
		event(containerTarget.ID, stop.Add(time.Minute), entity.ContainerStart, ""),
	}

	in := input(
		[]*entity.Target{probeTarget, containerTarget},
		map[uuid.UUID][]*entity.Probe{probeTarget.ID: probes},
		map[uuid.UUID][]*entity.ContainerEvent{containerTarget.ID: events},
	)

	got := insight.Status(in)
	require.Len(t, got, 2)

	var facts *insight.ProbeFacts
	for idx := range got {
		if got[idx].Kind == entity.TargetTypeProbe {
			facts = got[idx].Probe
		}
	}

	require.NotNil(t, facts)
	assert.Equal(t, 4, facts.Checks24h)
	assert.Equal(t, 3, facts.Successes24h)
	require.NotNil(t, facts.P95MS24h)
	assert.Equal(t, 30.0, *facts.P95MS24h)
}

func TestStatusContainerRecovering(t *testing.T) {
	t.Parallel()

	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "web-frontend",
		Source:     "web-frontend",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-20 * 24 * time.Hour),
	}
	died := time.Date(2026, 12, 21, 21, 56, 8, 0, time.UTC)
	started := time.Date(2026, 12, 21, 21, 58, 2, 0, time.UTC)
	events := []*entity.ContainerEvent{
		event(containerTarget.ID, died, entity.ContainerDie, "name=web-frontend image=nginx:1.27-alpine exitCode=137"),
		event(containerTarget.ID, started, entity.ContainerStart, "name=web-frontend image=nginx:1.27-alpine"),
	}

	in := input(
		[]*entity.Target{containerTarget},
		nil,
		map[uuid.UUID][]*entity.ContainerEvent{containerTarget.ID: events},
	)
	in.Now = testNow

	got := insight.Status(in)
	require.Len(t, got, 1)

	status := got[0]
	require.NotNil(t, status.Container)
	assert.Equal(t, "running", status.Container.State)
	assert.Equal(t, 1, status.Container.Crashes15m)
	require.NotNil(t, status.Container.ClearsAt)
	assert.True(t, status.Container.ClearsAt.Equal(time.Date(2026, 12, 21, 22, 13, 2, 0, time.UTC)))
	assert.False(t, status.Container.CrashLoop)
	require.NotNil(t, status.Container.StartedAt)
	assert.True(t, status.Container.StartedAt.Equal(started))
	require.NotNil(t, status.Container.LastEvent)
	assert.Equal(t, "start", *status.Container.LastEvent)
	require.NotNil(t, status.Container.LastEventAt)
	assert.True(t, status.Container.LastEventAt.Equal(started))
	require.NotNil(t, status.Container.Image)
	assert.Equal(t, "nginx:1.27-alpine", *status.Container.Image)
	assert.Equal(t, 1, status.Outages24h.Count)
	assert.Equal(t, int64(114), status.Outages24h.TotalS)
}

func TestStatusContainerCrashLoop(t *testing.T) {
	t.Parallel()

	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "looper",
		Source:     "looper",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-time.Hour),
	}

	events := make([]*entity.ContainerEvent, 0, 10)
	base := testNow.Add(-4 * time.Minute)
	for i := range 5 {
		died := base.Add(time.Duration(i) * 30 * time.Second)
		events = append(events,
			event(containerTarget.ID, died, entity.ContainerDie, "exitCode=1"),
			event(containerTarget.ID, died.Add(15*time.Second), entity.ContainerStart, ""),
		)
	}

	in := input(
		[]*entity.Target{containerTarget},
		nil,
		map[uuid.UUID][]*entity.ContainerEvent{containerTarget.ID: events},
	)
	got := insight.Status(in)
	require.Len(t, got, 1)

	require.NotNil(t, got[0].Container)
	assert.True(t, got[0].Container.CrashLoop)
	assert.Equal(t, 5, got[0].Container.Crashes15m)
}

func TestStatusContainerStartedAtUnknownPastRetention(t *testing.T) {
	t.Parallel()

	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "old",
		Source:     "old",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-30 * 24 * time.Hour),
	}

	in := input([]*entity.Target{containerTarget}, nil, nil)
	got := insight.Status(in)
	require.Len(t, got, 1)
	require.NotNil(t, got[0].Container)
	assert.Nil(t, got[0].Container.StartedAt)
	assert.Nil(t, got[0].Container.LastEvent)
}

func TestStatusContainerRestartsCountPlannedSeparately(t *testing.T) {
	t.Parallel()

	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "app",
		Source:     "app",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-10 * time.Hour),
	}
	stopped := testNow.Add(-10 * time.Minute)
	events := []*entity.ContainerEvent{
		event(containerTarget.ID, stopped, entity.ContainerKill, "signal=15"),
		event(containerTarget.ID, stopped.Add(5*time.Second), entity.ContainerDie, "exitCode=0"),
		event(containerTarget.ID, stopped.Add(time.Minute), entity.ContainerStart, ""),
		event(containerTarget.ID, testNow.Add(-3*time.Hour), entity.ContainerStart, ""),
		event(containerTarget.ID, testNow.Add(-6*time.Hour), entity.ContainerRestart, ""),
	}

	in := input(
		[]*entity.Target{containerTarget},
		nil,
		map[uuid.UUID][]*entity.ContainerEvent{containerTarget.ID: events},
	)
	got := insight.Status(in)
	require.Len(t, got, 1)
	require.NotNil(t, got[0].Container)
	assert.Equal(t, 3, got[0].Container.Restarts24h)
	assert.Equal(t, 1, got[0].Container.Planned24h)
}

func TestStatusLastErrorFallsBackToDownAlert(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	downTarget := &entity.Target{
		ID:         id,
		Name:       "minio",
		Source:     "https://s3.local/minio/health",
		Status:     "down",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  testNow.Add(-time.Hour),
	}
	oldAt := testNow.Add(-5 * time.Minute)
	newAt := testNow.Add(-2 * time.Minute)
	infoAt := testNow.Add(-time.Minute)
	alerts := []*entity.Alert{
		{ID: 1, TargetID: &id, Severity: entity.SeverityError, Details: "old reason", CreatedAt: oldAt},
		{ID: 2, TargetID: &id, Severity: entity.SeverityError, Details: "context deadline exceeded", CreatedAt: newAt},
		{ID: 3, TargetID: &id, Severity: entity.SeverityInfo, Details: "Service is back up", CreatedAt: infoAt},
	}

	in := input([]*entity.Target{downTarget}, nil, nil)
	in.Alerts = alerts
	got := insight.Status(in)
	require.Len(t, got, 1)
	require.NotNil(t, got[0].Probe)
	require.NotNil(t, got[0].Probe.LastError)
	assert.Equal(t, "context deadline exceeded", *got[0].Probe.LastError)
	require.NotNil(t, got[0].Probe.LastErrorAt)
	assert.True(t, got[0].Probe.LastErrorAt.Equal(newAt))

	in.LastError = map[uuid.UUID]insight.ErrorAt{
		id: {Text: "prober reason", At: testNow.Add(-time.Minute)},
	}
	got = insight.Status(in)
	require.NotNil(t, got[0].Probe.LastError)
	assert.Equal(t, "prober reason", *got[0].Probe.LastError)

	downTarget.Status = "up"
	in.LastError = nil
	got = insight.Status(in)
	require.Len(t, got, 1)
	assert.Nil(t, got[0].Probe.LastError)
}

func TestStatusLogMatchesCount(t *testing.T) {
	t.Parallel()

	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "gitea",
		Source:     "gitea",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  testNow.Add(-time.Hour),
	}
	matches := []*entity.LogMatch{
		{ID: 1, TargetID: containerTarget.ID, Severity: entity.SeverityWarning, Message: "a", CreatedAt: testNow.Add(-2 * time.Hour)},
		{ID: 2, TargetID: containerTarget.ID, Severity: entity.SeverityWarning, Message: "b", CreatedAt: testNow.Add(-30 * time.Minute)},
		{ID: 3, TargetID: containerTarget.ID, Severity: entity.SeverityWarning, Message: "c", CreatedAt: testNow.Add(-25 * time.Hour)},
	}

	in := input(
		[]*entity.Target{containerTarget},
		nil,
		nil,
	)
	in.LogMatches = map[uuid.UUID][]*entity.LogMatch{containerTarget.ID: matches}
	got := insight.Status(in)
	require.Len(t, got, 1)
	require.NotNil(t, got[0].Container)
	assert.Equal(t, 2, got[0].Container.LogMatches24h)
}
