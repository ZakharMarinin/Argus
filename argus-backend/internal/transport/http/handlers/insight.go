package handlers

import (
	"argus-collector/internal/insight"
	"argus-collector/response"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/go-chi/render"
	"github.com/google/uuid"
)

const insightQueryTimeout = 2 * time.Second

// InsightReader is the read API the SPA uses for derived facts.
type InsightReader interface {
	Status(ctx context.Context) (insight.StatusResponse, error)
	Incidents(ctx context.Context, q insight.IncidentQuery) (insight.IncidentsResponse, error)
	Timeline(ctx context.Context, q insight.SeriesQuery) (insight.TimelineResult, error)
	Latency(ctx context.Context, q insight.SeriesQuery) (insight.LatencySeries, error)
	UptimeDaily(ctx context.Context, days int, loc *time.Location, target *uuid.UUID) (insight.DailyResponse, error)
}

// GetStatus godoc
// @Summary      Current target status
// @Description  Current status and 24h facts for every probe and container target
// @Tags         insight
// @Produce      json
// @Success      200  {object} insight.StatusResponse
// @Failure      500  {object} response.ErrorResponse
// @Router       /status [get].
func (h *Handler) GetStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), insightQueryTimeout)
	defer cancel()

	resp, err := h.insights.Status(ctx)
	if err != nil {
		response.HandleError(w, r, h.log, err)

		return
	}

	renderInsight(w, r, resp)
}

// GetIncidents godoc
// @Summary      Outages over a window
// @Description  Probe and container outages with durations and planned flags
// @Tags         insight
// @Produce      json
// @Param        since     query    string false "RFC 3339 or duration like 24h, 7d, 14d"
// @Param        until     query    string false "RFC 3339 or duration"
// @Param        target_id query    string false "Target ID"
// @Param        kind      query    string false "Target kind" Enums(probe, container)
// @Success      200  {object} insight.IncidentsResponse
// @Failure      400  {object} response.ErrorResponse
// @Failure      404  {object} response.ErrorResponse
// @Failure      500  {object} response.ErrorResponse
// @Router       /incidents [get].
func (h *Handler) GetIncidents(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	q := r.URL.Query()

	since, err := parseSince(q.Get("since"), now, 24*time.Hour)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, err.Error())

		return
	}

	until, err := parseUntil(q.Get("until"), now)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, err.Error())

		return
	}

	if since.After(until) {
		response.JSONError(w, r, http.StatusBadRequest, "since must not be after until")

		return
	}

	if now.Sub(since) > insight.Retention {
		response.JSONError(w, r, http.StatusBadRequest, "since is older than 14 days")

		return
	}

	targetID, hasTarget, err := parseTargetID(q.Get("target_id"))
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid target_id")

		return
	}

	var targetFilter *uuid.UUID
	if hasTarget {
		id := targetID
		targetFilter = &id
	}

	kind := q.Get("kind")
	if kind != "" && kind != "probe" && kind != "container" {
		response.JSONError(w, r, http.StatusBadRequest, "invalid kind")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), insightQueryTimeout)
	defer cancel()

	resp, err := h.insights.Incidents(ctx, insight.IncidentQuery{
		Since:    since,
		Until:    until,
		TargetID: targetFilter,
		Kind:     kind,
	})
	if err != nil {
		response.HandleError(w, r, h.log, err)

		return
	}

	renderInsight(w, r, resp)
}

// GetTimeline godoc
// @Summary      Worst state per timeline slot
// @Description  Overall and per-target timeline slots; container slots without events are "none"
// @Tags         insight
// @Produce      json
// @Param        since     query    string false "RFC 3339 or duration like 24h"
// @Param        slot      query    string false "Slot duration like 30m"
// @Param        target_id query    string false "Target ID"
// @Success      200  {object} insight.TimelineResult
// @Failure      400  {object} response.ErrorResponse
// @Failure      404  {object} response.ErrorResponse
// @Router       /timeline [get].
func (h *Handler) GetTimeline(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	q := r.URL.Query()

	since, err := parseSince(q.Get("since"), now, 24*time.Hour)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, err.Error())

		return
	}

	slot, err := parseStep(q.Get("slot"), 30*time.Minute)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid slot")

		return
	}

	if insight.Points(since, now, slot) > insight.MaxPoints {
		response.JSONError(w, r, http.StatusBadRequest, fmt.Sprintf("too many points: max %d", insight.MaxPoints))

		return
	}

	targetID, hasTarget, err := parseTargetID(q.Get("target_id"))
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid target_id")

		return
	}

	var targetFilter *uuid.UUID
	if hasTarget {
		id := targetID
		targetFilter = &id
	}

	ctx, cancel := context.WithTimeout(r.Context(), insightQueryTimeout)
	defer cancel()

	resp, err := h.insights.Timeline(ctx, insight.SeriesQuery{
		Since:    since,
		Step:     slot,
		TargetID: targetFilter,
	})
	if err != nil {
		response.HandleError(w, r, h.log, err)

		return
	}

	renderInsight(w, r, resp)
}

// GetLatency godoc
// @Summary      p95 latency buckets
// @Description  p95 of successful checks per bucket; no checks is null with checks 0
// @Tags         insight
// @Produce      json
// @Param        since     query    string false "RFC 3339 or duration like 24h"
// @Param        bucket    query    string false "Bucket duration like 15m"
// @Param        target_id query    string false "Target ID"
// @Param        group     query    string false "target or all" Enums(target, all)
// @Success      200  {object} insight.LatencySeries
// @Failure      400  {object} response.ErrorResponse
// @Failure      404  {object} response.ErrorResponse
// @Router       /latency [get].
func (h *Handler) GetLatency(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	q := r.URL.Query()

	since, err := parseSince(q.Get("since"), now, 24*time.Hour)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, err.Error())

		return
	}

	bucket, err := parseStep(q.Get("bucket"), 15*time.Minute)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid bucket")

		return
	}

	if insight.Points(since, now, bucket) > insight.MaxPoints {
		response.JSONError(w, r, http.StatusBadRequest, fmt.Sprintf("too many points: max %d", insight.MaxPoints))

		return
	}

	targetID, hasTarget, err := parseTargetID(q.Get("target_id"))
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid target_id")

		return
	}

	var targetFilter *uuid.UUID
	if hasTarget {
		id := targetID
		targetFilter = &id
	}

	all := false

	switch q.Get("group") {
	case "", "target":
	case "all":
		all = true
	default:
		response.JSONError(w, r, http.StatusBadRequest, "invalid group")

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), insightQueryTimeout)
	defer cancel()

	resp, err := h.insights.Latency(ctx, insight.SeriesQuery{
		Since:    since,
		Step:     bucket,
		TargetID: targetFilter,
		All:      all,
	})
	if err != nil {
		response.HandleError(w, r, h.log, err)

		return
	}

	renderInsight(w, r, resp)
}

// GetUptimeDaily godoc
// @Summary      Uptime by calendar day
// @Description  Per-target checks and worst state for the last days in the browser's timezone
// @Tags         insight
// @Produce      json
// @Param        days      query    int    false "Days, 1..14"
// @Param        tz        query    string false "IANA timezone"
// @Param        target_id query    string false "Target ID"
// @Success      200  {object} insight.DailyResponse
// @Failure      400  {object} response.ErrorResponse
// @Failure      404  {object} response.ErrorResponse
// @Router       /uptime/daily [get].
func (h *Handler) GetUptimeDaily(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := 7
	if raw := q.Get("days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 14 {
			response.JSONError(w, r, http.StatusBadRequest, "days must be between 1 and 14")

			return
		}

		days = parsed
	}

	tz := q.Get("tz")
	if tz == "" {
		tz = "UTC"
	}

	loc, err := time.LoadLocation(tz)
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid timezone")

		return
	}

	targetID, hasTarget, err := parseTargetID(q.Get("target_id"))
	if err != nil {
		response.JSONError(w, r, http.StatusBadRequest, "invalid target_id")

		return
	}

	var targetFilter *uuid.UUID
	if hasTarget {
		id := targetID
		targetFilter = &id
	}

	ctx, cancel := context.WithTimeout(r.Context(), insightQueryTimeout)
	defer cancel()

	resp, err := h.insights.UptimeDaily(ctx, days, loc, targetFilter)
	if err != nil {
		response.HandleError(w, r, h.log, err)

		return
	}

	renderInsight(w, r, resp)
}

func renderInsight(w http.ResponseWriter, r *http.Request, payload any) {
	w.Header().Set("Content-Type", "application/json")
	render.JSON(w, r, payload)
}

func parseSince(raw string, now time.Time, def time.Duration) (time.Time, error) {
	if raw == "" {
		return now.Add(-def).UTC(), nil
	}

	parsed, err := parseMoment(raw, now)
	if err != nil {
		return time.Time{}, errors.New("invalid since")
	}

	return parsed, nil
}

func parseUntil(raw string, now time.Time) (time.Time, error) {
	if raw == "" {
		return now, nil
	}

	parsed, err := parseMoment(raw, now)
	if err != nil {
		return time.Time{}, errors.New("invalid until")
	}

	return parsed, nil
}

func parseMoment(raw string, now time.Time) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, raw)
	if err == nil {
		return t.UTC(), nil
	}

	d, err := parseInsightDuration(raw)
	if err != nil {
		return time.Time{}, err
	}

	return now.Add(-d).UTC(), nil
}

func parseStep(raw string, def time.Duration) (time.Duration, error) {
	if raw == "" {
		return def, nil
	}

	d, err := parseInsightDuration(raw)
	if err != nil || d <= 0 {
		return 0, errors.New("invalid duration")
	}

	return d, nil
}

func parseInsightDuration(raw string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, errors.New("invalid duration")
		}

		return time.Duration(n) * 24 * time.Hour, nil
	}

	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, errors.New("invalid duration")
	}

	return d, nil
}

func parseTargetID(raw string) (uuid.UUID, bool, error) {
	if raw == "" {
		return uuid.Nil, false, nil
	}

	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, false, err
	}

	return id, true, nil
}
