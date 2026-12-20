// Wire types of the collector's /v1/api (SPEC §12.2 plus the older read routes).

export type Kind = 'probe' | 'container';
export type TargetStatusValue = 'up' | 'down' | 'unknown';
export type Slot = 'outage' | 'failed' | 'planned' | 'ok' | 'no_data' | 'none';

export interface IncidentStats {
  count: number;
  total_s: number;
  longest_s: number;
  open?: number;
  unclosed?: number;
  planned?: number;
}

export interface ProbeFacts {
  last_checked_at: string | null;
  last_latency_ms: number | null;
  last_success_at: string | null;
  last_success_latency_ms: number | null;
  first_checked_at_24h: string | null;
  checks_24h: number;
  successes_24h: number;
  p95_24h_ms: number | null;
  last_error: string | null;
  last_error_at: string | null;
}

export interface ContainerFacts {
  state: string;
  image: string | null;
  started_at: string | null;
  crashes_15m: number;
  clears_at: string | null;
  crash_loop: boolean;
  restarts_24h: number;
  planned_24h: number;
  last_event: string | null;
  last_event_at: string | null;
  log_matches_24h: number;
}

export interface TargetStatus {
  id: string;
  kind: Kind;
  name: string;
  source: string;
  status: TargetStatusValue;
  status_since: string | null;
  created_at: string | null;
  probe?: ProbeFacts | null;
  container?: ContainerFacts | null;
  outages_24h: IncidentStats;
}

export interface StatusResponse {
  at: string;
  targets: TargetStatus[];
}

export type IncidentState = 'open' | 'closed' | 'unclosed';

export interface Incident {
  target_id: string;
  name: string;
  kind: 'probe' | 'container';
  started_at: string;
  started_at_known?: boolean;
  ended_at: string | null;
  last_known_at: string;
  state: IncidentState;
  planned: boolean;
  reason: string;
  duration_s: number | null;
}

export interface IncidentsResponse {
  at: string;
  items: Incident[];
  stats: IncidentStats;
}

export interface Timeline {
  at: string;
  slot_s: number;
  overall: Slot[];
  targets: Record<string, Slot[]>;
}

export interface LatencyPoint {
  t: string;
  p95_ms: number | null;
  checks: number;
}

export interface LatencySeries {
  at: string;
  bucket_s: number;
  series: Record<string, LatencyPoint[]>;
}

export interface DayCell {
  checks: number;
  successes: number;
  worst: Slot;
}

export interface Day {
  date: string;
  closed: boolean;
  targets: Record<string, DayCell>;
}

export interface DailyResponse {
  at: string;
  days: Day[];
}

export interface ProbeRow {
  id: number;
  target_id: string;
  success: boolean;
  latency: number; // microseconds
  created_at: string;
}

export interface EventRow {
  id: number;
  target_id: string;
  event: string;
  details: string;
  created_at: string;
  counts_as?: 'crash' | 'planned' | 'recovery' | 'none' | string;
}

export interface LogMatchRow {
  id: number;
  target_id: string;
  severity: number; // 0 critical .. 4 debug
  message: string;
  created_at: string;
}

export interface AlertRow {
  id: number;
  target_id: string | null;
  severity: number;
  details: string;
  status: string;
  created_at: string;
}

export interface PageResult<T> {
  items: T[];
  total: number;
}

export interface HostMetric {
  percent: number;
  used?: number;
  total?: number;
  level: 'ok' | 'warning' | 'critical' | string;
}

export interface HostSnapshot {
  hostname: string;
  sampled_at: string | null;
  cpu: HostMetric | null;
  memory: HostMetric | null;
  disk: HostMetric | null;
}

export interface Settings {
  failure_threshold: number;
  probe_interval_s?: number;
  probe_timeout_s?: number;
  host_interval_s?: number;
  host_warning_pct?: number;
  host_critical_pct?: number;
  host_consecutive?: number;
  crash_loop_restarts?: number;
  crash_loop_window_s?: number;
  alert_cooldown_s?: number;
  retention_s?: number;
  planned_stop_grace_s?: number;
  crash_window_s?: number;
}

export interface TargetRow {
  id: string;
  source: string;
  name: string;
  status: string;
  target_type: Kind;
  created_at: string;
  updated_at: string;
}

export const SEV = {
  critical: 0,
  error: 1,
  warning: 2,
  info: 3,
  debug: 4,
} as const;

export type SeverityName = 'critical' | 'error' | 'warning' | 'info' | 'debug';

export function severityName(level: number): SeverityName {
  switch (level) {
    case 0:
      return 'critical';
    case 1:
      return 'error';
    case 2:
      return 'warning';
    case 4:
      return 'debug';
    default:
      return 'info';
  }
}
