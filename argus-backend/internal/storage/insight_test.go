//go:build integration

package storage

import (
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"argus-collector/internal/config"
	"argus-collector/internal/domain/entity"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInsightQueriesReturnRowsSinceInOrder(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_URL")
	require.NotEmpty(t, dsn, "TEST_POSTGRES_URL must be set for integration tests")

	ctx := t.Context()
	pgCfg := config.Postgres{Addr: dsn, ConnectionTimeout: 5 * time.Second}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	require.NoError(t, Migrate(ctx, &pgCfg, log))

	store, err := NewStorage(ctx, &config.Config{Postgres: pgCfg})
	require.NoError(t, err)
	defer store.Close()

	since := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	probeID := uuid.New()
	containerID := uuid.New()

	insertTarget := func(id uuid.UUID, name, kind string) {
		t.Helper()

		_, err := store.db.Exec(ctx,
			`INSERT INTO targets (id, source, name, type, status) VALUES ($1, $2, $3, $4, 'up')`,
			id, "https://"+name+".local/health", name, kind,
		)
		require.NoError(t, err)
	}

	insertTarget(probeID, "insight-api-"+probeID.String()[:8], entity.TargetTypeProbe)
	insertTarget(containerID, "insight-app-"+containerID.String()[:8], entity.TargetTypeContainer)

	insertProbe := func(id int, at time.Time) {
		t.Helper()

		_, err := store.db.Exec(ctx,
			`INSERT INTO probes (id, target_id, success, latency, created_at) VALUES ($1, $2, true, 10000, $3)`,
			id, probeID, at,
		)
		require.NoError(t, err)
	}

	insertProbe(990001, since.Add(-time.Second))
	insertProbe(990002, since.Add(time.Second))
	insertProbe(990003, since.Add(2*time.Second))

	insertEvent := func(id int, at time.Time) {
		t.Helper()

		_, err := store.db.Exec(ctx,
			`INSERT INTO events (id, target_id, event, details, event_time) VALUES ($1, $2, 'die', 'exitCode=1', $3)`,
			id, containerID, at,
		)
		require.NoError(t, err)
	}

	insertEvent(990001, since.Add(-time.Second))
	insertEvent(990002, since.Add(2*time.Second))
	insertEvent(990003, since.Add(time.Second))

	insertAlert := func(id int, severity int, at time.Time) {
		t.Helper()

		_, err := store.db.Exec(ctx,
			`INSERT INTO alerts (id, target_id, severity, details, status, created_at) VALUES ($1, $2, $3, $4, 'sent', $5)`,
			id, probeID, severity, "details", at,
		)
		require.NoError(t, err)
	}

	insertAlert(990001, int(entity.SeverityCritical), since.Add(-time.Second))
	insertAlert(990002, int(entity.SeverityCritical), since.Add(time.Second))
	insertAlert(990003, int(entity.SeverityWarning), since.Add(2*time.Second))
	insertAlert(990004, int(entity.SeverityError), since.Add(3*time.Second))
	insertAlert(990005, int(entity.SeverityInfo), since.Add(4*time.Second))

	probes, err := store.GetProbesSince(ctx, since)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(probes), 2)

	expectedProbeIDs := []int{990002, 990003}
	gotProbeIDs := make([]int, 0, 2)
	for _, p := range probes {
		if p.TargetID == probeID {
			gotProbeIDs = append(gotProbeIDs, p.ID)
		}
	}

	assert.Equal(t, expectedProbeIDs, gotProbeIDs)

	events, err := store.GetEventsSince(ctx, since)
	require.NoError(t, err)

	expectedEventIDs := []int{990003, 990002}
	gotEventIDs := make([]int, 0, 2)
	for _, e := range events {
		if e.TargetID == containerID {
			gotEventIDs = append(gotEventIDs, e.ID)
		}
	}

	assert.Equal(t, expectedEventIDs, gotEventIDs)

	alerts, err := store.GetAlertsSince(ctx, since, entity.SeverityWarning)
	require.NoError(t, err)

	expectedAlertIDs := []int{990002, 990003, 990004}
	gotAlertIDs := make([]int, 0, 3)
	for _, a := range alerts {
		if a.TargetID != nil && *a.TargetID == probeID {
			gotAlertIDs = append(gotAlertIDs, a.ID)
		}
	}

	assert.Equal(t, expectedAlertIDs, gotAlertIDs)
}
