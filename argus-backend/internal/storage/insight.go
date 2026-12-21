package storage

import (
	"context"
	"fmt"
	"time"

	"argus-collector/internal/domain/entity"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// InsightRepository loads the raw history for the read API in one query per table.
type InsightRepository struct {
	db *pgxpool.Pool
}

// GetProbesSince returns every probe created at or after since, oldest first.
func (ir *InsightRepository) GetProbesSince(ctx context.Context, since time.Time) ([]*entity.Probe, error) {
	const op = "Storage.InsightRepository.GetProbesSince"

	builder := sq.
		Select("id", "target_id", "success", "latency", "created_at").
		From("probes").
		Where(sq.GtOrEq{"created_at": since}).
		OrderBy("created_at ASC", "id ASC")

	return queryRowsSince(ctx, ir.db, op, builder, func(rows pgx.Rows) (*entity.Probe, error) {
		var probe entity.Probe
		err := rows.Scan(&probe.ID, &probe.TargetID, &probe.Success, &probe.Latency, &probe.CreatedAt)

		return &probe, err
	})
}

// GetEventsSince returns every Docker event at or after since, oldest first.
func (ir *InsightRepository) GetEventsSince(ctx context.Context, since time.Time) ([]*entity.ContainerEvent, error) {
	const op = "Storage.InsightRepository.GetEventsSince"

	builder := sq.
		Select("id", "target_id", "event", "COALESCE(details, '') AS details", "event_time").
		From("events").
		Where(sq.GtOrEq{"event_time": since}).
		OrderBy("event_time ASC", "id ASC")

	return queryRowsSince(ctx, ir.db, op, builder, func(rows pgx.Rows) (*entity.ContainerEvent, error) {
		var event entity.ContainerEvent
		err := rows.Scan(&event.ID, &event.TargetID, &event.Event, &event.Details, &event.CreatedAt)

		return &event, err
	})
}

// GetAlertsSince returns alerts at or after since with severity <= maxSeverity, oldest first.
func (ir *InsightRepository) GetAlertsSince(
	ctx context.Context,
	since time.Time,
	maxSeverity entity.Severity,
) ([]*entity.Alert, error) {
	const op = "Storage.InsightRepository.GetAlertsSince"

	builder := sq.
		Select("id", "target_id", "severity", "details", "status", "created_at").
		From("alerts").
		Where(sq.GtOrEq{"created_at": since}).
		Where(sq.LtOrEq{"severity": maxSeverity}).
		OrderBy("created_at ASC", "id ASC")

	return queryRowsSince(ctx, ir.db, op, builder, func(rows pgx.Rows) (*entity.Alert, error) {
		var alert entity.Alert
		err := rows.Scan(&alert.ID, &alert.TargetID, &alert.Severity, &alert.Details, &alert.Status, &alert.CreatedAt)

		return &alert, err
	})
}

// GetLogMatchesSince returns every log match at or after since, oldest first.
func (ir *InsightRepository) GetLogMatchesSince(ctx context.Context, since time.Time) ([]*entity.LogMatch, error) {
	const op = "Storage.InsightRepository.GetLogMatchesSince"

	builder := sq.
		Select("id", "target_id", "severity", "message", "created_at").
		From("log_matches").
		Where(sq.GtOrEq{"created_at": since}).
		OrderBy("created_at ASC", "id ASC")

	return queryRowsSince(ctx, ir.db, op, builder, func(rows pgx.Rows) (*entity.LogMatch, error) {
		var match entity.LogMatch
		err := rows.Scan(&match.ID, &match.TargetID, &match.Severity, &match.Message, &match.CreatedAt)

		return &match, err
	})
}

func queryRowsSince[T any](
	ctx context.Context,
	db *pgxpool.Pool,
	op string,
	builder sq.SelectBuilder,
	scan func(pgx.Rows) (T, error),
) ([]T, error) {
	query, args, err := builder.PlaceholderFormat(sq.Dollar).ToSql()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer rows.Close()

	out := make([]T, 0)

	for rows.Next() {
		item, scanErr := scan(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("%s: %w", op, scanErr)
		}

		out = append(out, item)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return out, nil
}
