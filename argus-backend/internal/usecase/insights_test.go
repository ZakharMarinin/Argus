package usecase_test

import (
	"testing"
	"time"

	"argus-collector/internal/domain/entity"
	"argus-collector/internal/insight"
	"argus-collector/internal/usecase"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mocks "argus-collector/internal/usecase/mocks"
)

type fakeLastErrors struct {
	errs map[uuid.UUID]insight.ErrorAt
}

func (f fakeLastErrors) LastErrors() map[uuid.UUID]insight.ErrorAt {
	return f.errs
}

func TestInsightsLoadsOncePerTable(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	target := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  now.Add(-time.Hour),
	}

	db := mocks.NewMockStorage(t)
	db.On("GetAllTargets", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Target{target}, nil).Once()
	db.On("GetProbesSince", mock.Anything, now.Add(-48*time.Hour)).Return([]*entity.Probe{}, nil).Once()
	db.On("GetEventsSince", mock.Anything, now.Add(-insight.Retention)).Return([]*entity.ContainerEvent{}, nil).Once()
	db.On("GetAlertsSince", mock.Anything, now.Add(-24*time.Hour), entity.SeverityWarning).Return([]*entity.Alert{}, nil).Once()
	db.On("GetLogMatchesSince", mock.Anything, now.Add(-24*time.Hour)).Return([]*entity.LogMatch{}, nil).Once()

	insights := usecase.NewInsights(db, fakeLastErrors{}, 2, func() time.Time { return now })
	resp, err := insights.Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, now, resp.At)
	require.Len(t, resp.Targets, 1)
	assert.Equal(t, target.ID, resp.Targets[0].ID)
}

func TestInsightsProbeLookback(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	db := mocks.NewMockStorage(t)
	db.On("GetAllTargets", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Target{}, nil).Once()
	db.On("GetProbesSince", mock.Anything, now.Add(-48*time.Hour)).Return([]*entity.Probe{}, nil).Once()
	db.On("GetEventsSince", mock.Anything, mock.Anything).Return([]*entity.ContainerEvent{}, nil).Once()
	db.On("GetAlertsSince", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Alert{}, nil).Once()
	db.On("GetLogMatchesSince", mock.Anything, mock.Anything).Return([]*entity.LogMatch{}, nil).Once()

	insights := usecase.NewInsights(db, nil, 2, func() time.Time { return now })
	_, err := insights.Status(t.Context())
	require.NoError(t, err)
	db.AssertExpectations(t)
}

func TestInsightsDailyCachesClosedDays(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	target := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  now.Add(-30 * 24 * time.Hour),
	}

	firstSince := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	todayStart := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	probetime := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	probes := []*entity.Probe{
		{
			ID:        1,
			TargetID:  target.ID,
			Success:   true,
			Latency:   10_000,
			CreatedAt: probetime,
		},
	}

	db := mocks.NewMockStorage(t)
	db.On("GetAllTargets", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Target{target}, nil).Twice()
	db.On("GetProbesSince", mock.Anything, firstSince).Return(probes, nil).Once()
	db.On("GetEventsSince", mock.Anything, firstSince).Return([]*entity.ContainerEvent{}, nil).Once()
	db.On("GetProbesSince", mock.Anything, todayStart).Return([]*entity.Probe{}, nil).Once()
	db.On("GetEventsSince", mock.Anything, todayStart).Return([]*entity.ContainerEvent{}, nil).Once()

	insights := usecase.NewInsights(db, nil, 2, func() time.Time { return now })
	first, err := insights.UptimeDaily(t.Context(), 7, time.UTC, nil)
	require.NoError(t, err)
	require.Len(t, first.Days, 7)
	assert.Equal(t, "2026-12-20", first.Days[5].Date)
	assert.True(t, first.Days[5].Closed)
	assert.Equal(t, 1, first.Days[5].Targets[target.ID.String()].Checks)

	second, err := insights.UptimeDaily(t.Context(), 7, time.UTC, nil)
	require.NoError(t, err)
	require.Len(t, second.Days, 7)
	assert.Equal(t, 1, second.Days[5].Targets[target.ID.String()].Checks)
	db.AssertExpectations(t)
}

func TestInsightsTargetFilter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	first := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "up",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  now.Add(-time.Hour),
	}
	second := &entity.Target{
		ID:         uuid.New(),
		Name:       "db",
		Source:     "db",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  now.Add(-time.Hour),
	}

	db := mocks.NewMockStorage(t)
	db.On("GetAllTargets", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Target{first, second}, nil).Maybe()
	db.On("GetProbesSince", mock.Anything, mock.Anything).Return([]*entity.Probe{}, nil).Maybe()
	db.On("GetEventsSince", mock.Anything, mock.Anything).Return([]*entity.ContainerEvent{}, nil).Maybe()
	db.On("GetAlertsSince", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Alert{}, nil).Maybe()
	db.On("GetLogMatchesSince", mock.Anything, mock.Anything).Return([]*entity.LogMatch{}, nil).Maybe()

	insights := usecase.NewInsights(db, nil, 2, func() time.Time { return now })
	valid, err := insights.Incidents(t.Context(), insight.IncidentQuery{
		Since:    now.Add(-24 * time.Hour),
		Until:    now,
		TargetID: &first.ID,
	})
	require.NoError(t, err)
	assert.Empty(t, valid.Items)
	assert.Equal(t, 0, valid.Stats.Count)

	unknown := uuid.New()
	_, err = insights.Incidents(t.Context(), insight.IncidentQuery{
		Since:    now.Add(-24 * time.Hour),
		Until:    now,
		TargetID: &unknown,
	})
	require.ErrorIs(t, err, entity.ErrNotFound)
}

func TestInsightsIncidentsFilterByKindAndPlanned(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	probeTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "https://api.local/health",
		Status:     "down",
		TargetType: entity.TargetTypeProbe,
		CreatedAt:  now.Add(-time.Hour),
	}
	containerTarget := &entity.Target{
		ID:         uuid.New(),
		Name:       "api",
		Source:     "api",
		Status:     "up",
		TargetType: entity.TargetTypeContainer,
		CreatedAt:  now.Add(-time.Hour),
	}

	probes := []*entity.Probe{
		{ID: 1, TargetID: probeTarget.ID, Success: false, CreatedAt: now.Add(-10 * time.Minute)},
		{ID: 2, TargetID: probeTarget.ID, Success: false, CreatedAt: now.Add(-9 * time.Minute)},
	}
	stopped := now.Add(-5 * time.Minute)
	events := []*entity.ContainerEvent{
		{ID: 1, TargetID: containerTarget.ID, Event: entity.ContainerKill, Details: "signal=15", CreatedAt: stopped},
		{ID: 2, TargetID: containerTarget.ID, Event: entity.ContainerDie, Details: "exitCode=0", CreatedAt: stopped.Add(time.Second)},
		{ID: 3, TargetID: containerTarget.ID, Event: entity.ContainerStart, CreatedAt: stopped.Add(time.Minute)},
	}

	db := mocks.NewMockStorage(t)
	db.On("GetAllTargets", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Target{probeTarget, containerTarget}, nil).Maybe()
	db.On("GetProbesSince", mock.Anything, mock.Anything).Return(probes, nil).Maybe()
	db.On("GetEventsSince", mock.Anything, mock.Anything).Return(events, nil).Maybe()
	db.On("GetAlertsSince", mock.Anything, mock.Anything, mock.Anything).Return([]*entity.Alert{}, nil).Maybe()
	db.On("GetLogMatchesSince", mock.Anything, mock.Anything).Return([]*entity.LogMatch{}, nil).Maybe()

	insights := usecase.NewInsights(db, nil, 2, func() time.Time { return now })

	all, err := insights.Incidents(t.Context(), insight.IncidentQuery{Since: now.Add(-24 * time.Hour), Until: now})
	require.NoError(t, err)
	assert.Len(t, all.Items, 2)
	assert.Equal(t, 2, all.Stats.Count)
	assert.Equal(t, 1, all.Stats.Open)
	assert.Equal(t, 1, all.Stats.Planned)
	assert.Equal(t, int64(600), all.Stats.TotalS)

	containers, err := insights.Incidents(t.Context(), insight.IncidentQuery{
		Since: now.Add(-24 * time.Hour),
		Until: now,
		Kind:  entity.TargetTypeContainer,
	})
	require.NoError(t, err)
	require.Len(t, containers.Items, 1)
	assert.Equal(t, entity.TargetTypeContainer, containers.Items[0].Kind)
	assert.Equal(t, 1, containers.Stats.Planned)
	assert.Equal(t, int64(0), containers.Stats.TotalS)

	probesOnly, err := insights.Incidents(t.Context(), insight.IncidentQuery{
		Since:    now.Add(-24 * time.Hour),
		Until:    now,
		TargetID: &probeTarget.ID,
	})
	require.NoError(t, err)
	require.Len(t, probesOnly.Items, 1)
	assert.Equal(t, entity.TargetTypeProbe, probesOnly.Items[0].Kind)
	require.NotNil(t, probesOnly.Items[0].DurationS)
	assert.Equal(t, int64(600), *probesOnly.Items[0].DurationS)
}
