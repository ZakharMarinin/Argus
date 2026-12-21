package insight_test

import (
	"time"

	"argus-collector/internal/domain/entity"
	"argus-collector/internal/insight"

	"github.com/google/uuid"
)

//nolint:gochecknoglobals // fixed test clock shared by all insight tests
var testNow = time.Date(2026, 12, 21, 22, 1, 0, 0, time.UTC)

func probe(targetID uuid.UUID, createdAt time.Time, success bool, latencyMS float64) *entity.Probe {
	return &entity.Probe{
		ID:        int(createdAt.UnixNano() % 1_000_000),
		TargetID:  targetID,
		Success:   success,
		Latency:   int64(latencyMS * 1000),
		CreatedAt: createdAt,
	}
}

func event(targetID uuid.UUID, at time.Time, kind entity.EventType, details string) *entity.ContainerEvent {
	return &entity.ContainerEvent{
		ID:        int(at.UnixNano() % 1_000_000),
		TargetID:  targetID,
		Event:     kind,
		Details:   details,
		CreatedAt: at,
	}
}

func input(targets []*entity.Target, probes map[uuid.UUID][]*entity.Probe, events map[uuid.UUID][]*entity.ContainerEvent) insight.Inputs {
	if probes == nil {
		probes = map[uuid.UUID][]*entity.Probe{}
	}

	if events == nil {
		events = map[uuid.UUID][]*entity.ContainerEvent{}
	}

	return insight.Inputs{
		Now:       testNow,
		Threshold: 2,
		Targets:   targets,
		Probes:    probes,
		Events:    events,
	}
}
