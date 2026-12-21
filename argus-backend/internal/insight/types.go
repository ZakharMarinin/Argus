// Package insight derives the monitoring facts the dashboard reads:
// outages, target status, timeline slots, latency and daily uptime.
//
// Nothing here touches the database or the clock: callers pass the loaded
// entities and `now` explicitly, so every rule is a pure function with tests.
package insight

import (
	"time"

	"argus-collector/internal/domain/entity"

	"github.com/google/uuid"
)

const (
	// MaxPoints is the chart limit from spec §2.7 and §12.2.
	MaxPoints = 340

	// ProbeLookback is extra history loaded before the requested window so an
	// outage that started before the window keeps its real start.
	ProbeLookback = 24 * time.Hour

	// Retention is how long probes, events and log matches are kept (14 days).
	Retention = 14 * 24 * time.Hour

	// PlannedStopGrace is the kill -> die window that marks a container stop as planned.
	PlannedStopGrace = 30 * time.Second

	// PlannedRestartSlack is how long after a container return probe failures are still planned.
	PlannedRestartSlack = time.Minute

	// CrashWindow is how long a recovered crash keeps a container in "recovering".
	CrashWindow = 15 * time.Minute

	// CrashLoopRestarts and CrashLoopWindow describe the collector crash loop policy.
	CrashLoopRestarts = 5
	CrashLoopWindow   = 5 * time.Minute
)

// IncidentState is what exactly is known about an outage interval.
type IncidentState string

const (
	IncidentOpen     IncidentState = "open"
	IncidentClosed   IncidentState = "closed"
	IncidentUnclosed IncidentState = "unclosed"
)

// Incident is one outage interval derived from probes or Docker events.
type Incident struct {
	TargetID       uuid.UUID     `json:"target_id"`
	Name           string        `json:"name"`
	Kind           string        `json:"kind"`
	StartedAt      time.Time     `json:"started_at"`
	StartedAtKnown bool          `json:"started_at_known"`
	EndedAt        *time.Time    `json:"ended_at"`
	LastKnownAt    time.Time     `json:"last_known_at"`
	State          IncidentState `json:"state"`
	Planned        bool          `json:"planned"`
	Crash          bool          `json:"-"`
	Reason         string        `json:"reason"`
	DurationS      *int64        `json:"duration_s"`
}

// IncidentStats summarizes incidents over a period.
type IncidentStats struct {
	Count    int   `json:"count"`
	TotalS   int64 `json:"total_s"`
	LongestS int64 `json:"longest_s"`
	Open     int   `json:"open"`
	Unclosed int   `json:"unclosed"`
	Planned  int   `json:"planned"`
}

// StopWindow is a planned container stop that probe failures may fall into.
type StopWindow struct {
	From time.Time
	To   *time.Time
}

// ProbeFacts is the probe part of a target's current status.
type ProbeFacts struct {
	LastCheckedAt        *time.Time `json:"last_checked_at"`
	LastLatencyMS        *float64   `json:"last_latency_ms"`
	LastSuccessAt        *time.Time `json:"last_success_at"`
	LastSuccessLatencyMS *float64   `json:"last_success_latency_ms"`
	FirstCheckedAt24h    *time.Time `json:"first_checked_at_24h"`
	Checks24h            int        `json:"checks_24h"`
	Successes24h         int        `json:"successes_24h"`
	P95MS24h             *float64   `json:"p95_24h_ms"`
	LastError            *string    `json:"last_error"`
	LastErrorAt          *time.Time `json:"last_error_at"`
}

// ContainerFacts is the Docker part of a container target's current status.
type ContainerFacts struct {
	State         string     `json:"state"`
	Image         *string    `json:"image"`
	StartedAt     *time.Time `json:"started_at"`
	Crashes15m    int        `json:"crashes_15m"`
	ClearsAt      *time.Time `json:"clears_at"`
	CrashLoop     bool       `json:"crash_loop"`
	Restarts24h   int        `json:"restarts_24h"`
	Planned24h    int        `json:"planned_24h"`
	LastEvent     *string    `json:"last_event"`
	LastEventAt   *time.Time `json:"last_event_at"`
	LogMatches24h int        `json:"log_matches_24h"`
}

// TargetStatus is one target with the facts the dashboard needs right now.
type TargetStatus struct {
	ID          uuid.UUID       `json:"id"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Source      string          `json:"source"`
	Status      string          `json:"status"`
	StatusSince *time.Time      `json:"status_since"`
	CreatedAt   time.Time       `json:"created_at"`
	Probe       *ProbeFacts     `json:"probe,omitempty"`
	Container   *ContainerFacts `json:"container,omitempty"`
	Outages24h  IncidentStats   `json:"outages_24h"`
}

// StatusResponse is GET /v1/api/status.
type StatusResponse struct {
	At      time.Time      `json:"at"`
	Targets []TargetStatus `json:"targets"`
}

// IncidentQuery are the filters of GET /v1/api/incidents.
type IncidentQuery struct {
	Since    time.Time
	Until    time.Time
	TargetID *uuid.UUID
	Kind     string
}

// IncidentsResponse is GET /v1/api/incidents.
type IncidentsResponse struct {
	At    time.Time     `json:"at"`
	Items []Incident    `json:"items"`
	Stats IncidentStats `json:"stats"`
}

// SeriesQuery are the filters of timeline and latency requests.
type SeriesQuery struct {
	Since    time.Time
	Step     time.Duration
	TargetID *uuid.UUID
	All      bool
}

// SlotState is the worst state of one timeline slot.
type SlotState string

const (
	SlotOutage  SlotState = "outage"
	SlotFailed  SlotState = "failed"
	SlotPlanned SlotState = "planned"
	SlotOK      SlotState = "ok"
	SlotNoData  SlotState = "no_data"
	SlotNone    SlotState = "none"
)

// Timeline is GET /v1/api/timeline.
type TimelineResult struct {
	At      time.Time              `json:"at"`
	SlotS   int64                  `json:"slot_s"`
	Overall []SlotState            `json:"overall"`
	Targets map[string][]SlotState `json:"targets"`
}

// LatencyPoint is one p95 bucket; nil p95 with zero checks means no checks.
type LatencyPoint struct {
	T      time.Time `json:"t"`
	P95MS  *float64  `json:"p95_ms"`
	Checks int       `json:"checks"`
}

// LatencySeries is GET /v1/api/latency.
type LatencySeries struct {
	At      time.Time                 `json:"at"`
	BucketS int64                     `json:"bucket_s"`
	Series  map[string][]LatencyPoint `json:"series"`
}

// DayCell is one target's day in the uptime table.
type DayCell struct {
	Checks    int       `json:"checks"`
	Successes int       `json:"successes"`
	Worst     SlotState `json:"worst"`
}

// Day is one calendar day in the requested timezone.
type Day struct {
	Date    string             `json:"date"`
	Closed  bool               `json:"closed"`
	Targets map[string]DayCell `json:"targets"`
}

// DailyResponse is GET /v1/api/uptime/daily.
type DailyResponse struct {
	At   time.Time `json:"at"`
	Days []Day     `json:"days"`
}

// ErrorAt is the latest probe failure reason remembered by the prober.
type ErrorAt struct {
	Text string
	At   time.Time
}

// Inputs is everything the pure insight functions need for one calculation.
type Inputs struct {
	Now        time.Time
	Threshold  int
	Targets    []*entity.Target
	Probes     map[uuid.UUID][]*entity.Probe
	Events     map[uuid.UUID][]*entity.ContainerEvent
	Alerts     []*entity.Alert
	LogMatches map[uuid.UUID][]*entity.LogMatch
	LastError  map[uuid.UUID]ErrorAt
	TargetID   *uuid.UUID
}
