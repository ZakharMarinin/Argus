package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"argus-collector/internal/domain/entity"
	"argus-collector/internal/insight"
	"argus-collector/internal/stream"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mocks "argus-collector/internal/usecase/mocks"
)

type fakeInsightReader struct {
	statusResp    insight.StatusResponse
	incidentsResp insight.IncidentsResponse
	timelineResp  insight.TimelineResult
	latencyResp   insight.LatencySeries
	dailyResp     insight.DailyResponse
	err           error

	gotIncidentQ insight.IncidentQuery
	gotSeriesQ   insight.SeriesQuery
	gotDays      int
	gotLoc       *time.Location
	gotTarget    *uuid.UUID
}

func (f *fakeInsightReader) Status(context.Context) (insight.StatusResponse, error) {
	return f.statusResp, f.err
}

func (f *fakeInsightReader) Incidents(_ context.Context, q insight.IncidentQuery) (insight.IncidentsResponse, error) {
	f.gotIncidentQ = q

	return f.incidentsResp, f.err
}

func (f *fakeInsightReader) Timeline(_ context.Context, q insight.SeriesQuery) (insight.TimelineResult, error) {
	f.gotSeriesQ = q

	return f.timelineResp, f.err
}

func (f *fakeInsightReader) Latency(_ context.Context, q insight.SeriesQuery) (insight.LatencySeries, error) {
	f.gotSeriesQ = q

	return f.latencyResp, f.err
}

func (f *fakeInsightReader) UptimeDaily(_ context.Context, days int, loc *time.Location, target *uuid.UUID) (insight.DailyResponse, error) {
	f.gotDays = days
	f.gotLoc = loc
	f.gotTarget = target

	return f.dailyResp, f.err
}

func testLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestStatusReturnsAt(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 22, 1, 0, 0, time.UTC)
	reader := &fakeInsightReader{statusResp: insight.StatusResponse{At: now, Targets: []insight.TargetStatus{}}}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/status", http.NoBody)
	rec := httptest.NewRecorder()
	h.GetStatus(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "application/json")

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	_, hasAt := body["at"]
	_, hasTargets := body["targets"]
	assert.True(t, hasAt)
	assert.True(t, hasTargets)
}

func TestDurationParamAcceptsDays(t *testing.T) {
	t.Parallel()

	fixedNow := time.Date(2026, 12, 21, 22, 1, 0, 0, time.UTC)
	fromDays, err := parseSince("7d", fixedNow, 24*time.Hour)
	require.NoError(t, err)
	fromRFC, err := parseSince("2026-12-14T22:01:00Z", fixedNow, 24*time.Hour)
	require.NoError(t, err)

	assert.True(t, fromDays.Equal(fixedNow.Add(-7*24*time.Hour)))
	assert.True(t, fromDays.Equal(fromRFC))

	from24h, err := parseSince("24h", fixedNow, 7*24*time.Hour)
	require.NoError(t, err)
	assert.True(t, from24h.Equal(fixedNow.Add(-24*time.Hour)))

	_, err = parseSince("yesterday", fixedNow, 24*time.Hour)
	require.Error(t, err)
}

func TestSeriesRejectsTooManyPoints(t *testing.T) {
	t.Parallel()

	reader := &fakeInsightReader{}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/latency?since=14d&bucket=30m", http.NoBody)
	rec := httptest.NewRecorder()
	h.GetLatency(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "340")

	req = httptest.NewRequest(http.MethodGet, "/v1/api/timeline?since=14d&slot=15m", http.NoBody)
	rec = httptest.NewRecorder()
	h.GetTimeline(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "340")
}

func TestDailyRejectsUnknownTimezone(t *testing.T) {
	t.Parallel()

	reader := &fakeInsightReader{}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/uptime/daily?tz=Mars/Base", http.NoBody)
	rec := httptest.NewRecorder()
	h.GetUptimeDaily(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	req = httptest.NewRequest(http.MethodGet, "/v1/api/uptime/daily?days=15", http.NoBody)
	rec = httptest.NewRecorder()
	h.GetUptimeDaily(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestIncidentsParsesFilters(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	until := "2026-12-21T22:00:00Z"
	reader := &fakeInsightReader{incidentsResp: insight.IncidentsResponse{At: time.Now().UTC()}}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/incidents?since=7d&until="+until+"&target_id="+id.String()+"&kind=container", http.NoBody)
	rec := httptest.NewRecorder()
	h.GetIncidents(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	require.NotNil(t, reader.gotIncidentQ.TargetID)
	assert.Equal(t, id, *reader.gotIncidentQ.TargetID)
	assert.Equal(t, "container", reader.gotIncidentQ.Kind)
	assert.WithinDuration(t, time.Now().Add(-7*24*time.Hour), reader.gotIncidentQ.Since, 5*time.Second)

	wantUntil, err := time.Parse(time.RFC3339, until)
	require.NoError(t, err)
	assert.True(t, reader.gotIncidentQ.Until.Equal(wantUntil))
}

func TestIncidentsRejectsBadFilters(t *testing.T) {
	t.Parallel()

	h := &Handler{log: testLog(), insights: &fakeInsightReader{}}
	for _, query := range []string{
		"since=nope",
		"kind=service",
		"target_id=bad",
		"since=2026-12-21T22:00:00Z&until=2026-12-20T22:00:00Z",
		"since=2026-11-01T00:00:00Z",
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/api/incidents?"+query, http.NoBody)
		rec := httptest.NewRecorder()
		h.GetIncidents(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Code, query)
	}
}

func TestUnknownTargetIs404(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	reader := &fakeInsightReader{err: entity.ErrNotFound}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/latency?target_id="+id.String(), http.NoBody)
	rec := httptest.NewRecorder()
	h.GetLatency(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Body.String(), entity.ErrNotFound.Error())
}

func TestLatencyGroupParsing(t *testing.T) {
	t.Parallel()

	reader := &fakeInsightReader{latencyResp: insight.LatencySeries{At: time.Now().UTC()}}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/latency?since=24h&bucket=15m&group=all", http.NoBody)
	rec := httptest.NewRecorder()
	h.GetLatency(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, reader.gotSeriesQ.All)
	assert.Equal(t, 15*time.Minute, reader.gotSeriesQ.Step)

	req = httptest.NewRequest(http.MethodGet, "/v1/api/latency?group=weird", http.NoBody)
	rec = httptest.NewRecorder()
	h.GetLatency(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestUptimeDailyPassesDaysTimezoneAndTarget(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	reader := &fakeInsightReader{dailyResp: insight.DailyResponse{At: time.Now().UTC()}}
	h := &Handler{log: testLog(), insights: reader}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/uptime/daily?days=14&tz=Asia/Bishkek&target_id="+id.String(), http.NoBody)
	rec := httptest.NewRecorder()
	h.GetUptimeDaily(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 14, reader.gotDays)
	require.NotNil(t, reader.gotLoc)
	assert.Equal(t, "Asia/Bishkek", reader.gotLoc.String())
	require.NotNil(t, reader.gotTarget)
	assert.Equal(t, id, *reader.gotTarget)
}

func TestSettingsListsAllThresholds(t *testing.T) {
	t.Parallel()

	h := &Handler{
		log: testLog(),
		settings: entity.Settings{
			FailureThreshold:  2,
			ProbeIntervalS:    60,
			ProbeTimeoutS:     5,
			HostIntervalS:     15,
			HostWarningPct:    90,
			HostCriticalPct:   95,
			HostConsecutive:   3,
			CrashLoopRestarts: 5,
			CrashLoopWindowS:  300,
			AlertCooldownS:    300,
			RetentionS:        14 * 24 * 3600,
			PlannedStopGraceS: 30,
			CrashWindowS:      900,
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/settings", http.NoBody)
	rec := httptest.NewRecorder()
	h.GetSettings(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Len(t, body, 13)
	assert.Equal(t, float64(2), body["failure_threshold"])
	for _, field := range []string{
		"probe_interval_s", "probe_timeout_s", "host_interval_s", "host_warning_pct",
		"host_critical_pct", "host_consecutive", "crash_loop_restarts", "crash_loop_window_s",
		"alert_cooldown_s", "retention_s", "planned_stop_grace_s", "crash_window_s",
	} {
		_, ok := body[field]
		assert.True(t, ok, field)
	}
}

func TestEventsCarryCountsAs(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	base := time.Date(2026, 12, 21, 21, 50, 0, 0, time.UTC)
	events := []*entity.ContainerEvent{
		{ID: 1, TargetID: id, Event: entity.ContainerKill, Details: "signal=15", CreatedAt: base},
		{ID: 2, TargetID: id, Event: entity.ContainerDie, Details: "exitCode=0", CreatedAt: base.Add(5 * time.Second)},
		{ID: 3, TargetID: id, Event: entity.ContainerStart, CreatedAt: base.Add(time.Minute)},
		{ID: 4, TargetID: id, Event: entity.ContainerDie, Details: "exitCode=137", CreatedAt: base.Add(2 * time.Minute)},
	}

	db := mocks.NewMockStorage(t)
	db.On("GetEventsByTarget", mock.Anything, id).Return(events, nil).Once()
	h := &Handler{log: testLog(), uc: db}

	req := httptest.NewRequest(http.MethodGet, "/v1/api/events?target_id="+id.String(), http.NoBody)
	rec := httptest.NewRecorder()
	h.GetListEvents(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var got []entity.ContainerEvent
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Len(t, got, 4)
	assert.Equal(t, "none", got[0].CountsAs)
	assert.Equal(t, "planned", got[1].CountsAs)
	assert.Equal(t, "recovery", got[2].CountsAs)
	assert.Equal(t, "crash", got[3].CountsAs)
}

type fakeHost struct {
	snapshot entity.HostSnapshot
}

func (f fakeHost) Snapshot() entity.HostSnapshot { return f.snapshot }

func TestStreamSendsHostAndPublishesEvents(t *testing.T) {
	t.Parallel()

	hub := stream.NewHub()
	h := &Handler{
		log:    testLog(),
		events: hub,
		host:   fakeHost{snapshot: entity.HostSnapshot{Hostname: "vps-01"}},
		settings: entity.Settings{
			HostIntervalS: 15,
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(h.Stream))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/stream", http.NoBody)
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Contains(t, resp.Header.Get("Content-Type"), "text/event-stream")

	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "event: host\n", line)

	go func() {
		time.Sleep(50 * time.Millisecond)
		hub.Publish("probes", map[string]any{"at": time.Now().UTC(), "changed": []string{}})
	}()

	var eventLine string
	for range 4 {
		line, err = reader.ReadString('\n')
		require.NoError(t, err)
		if strings.HasPrefix(line, "event:") {
			eventLine = line

			break
		}
	}

	assert.Equal(t, "event: probes\n", eventLine)
}
