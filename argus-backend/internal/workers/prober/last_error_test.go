package prober

import (
	"sync"
	"testing"
	"time"

	"argus-collector/internal/config"
	"argus-collector/internal/domain/entity"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLastErrorsTracksFailuresAndClearsOnSuccess(t *testing.T) {
	t.Parallel()

	cfg := &config.Config{Prober: config.Prober{FailureThreshold: 2}}
	p := NewProber(cfg, nil, nil)
	source := "http://127.0.0.1:8093/health"
	target := &entity.Target{ID: uuid.New(), Source: source, Status: statusUp}

	at := time.Date(2026, 12, 21, 22, 0, 0, 0, time.UTC)
	reason := "Service is unreachable: connection refused" + selfAddressHint(source)
	status, alert := p.transition(probeResult{
		target: target,
		probe:  &entity.Probe{Success: false, CreatedAt: at},
		reason: reason,
	})
	require.Empty(t, status)
	require.Nil(t, alert)

	got := p.LastErrors()
	last, ok := got[target.ID]
	require.True(t, ok)
	assert.Equal(t, "Service is unreachable: connection refused", last.Text)
	assert.True(t, last.At.Equal(at))

	successAt := at.Add(time.Minute)
	status, alert = p.transition(probeResult{
		target: target,
		probe:  &entity.Probe{Success: true, CreatedAt: successAt},
	})
	require.Empty(t, status)
	require.Nil(t, alert)

	got = p.LastErrors()
	_, ok = got[target.ID]
	assert.False(t, ok)

	// LastErrors returns a copy; changing it must not affect the prober.
	p2 := NewProber(cfg, nil, nil)
	p2.transition(probeResult{
		target: target,
		probe:  &entity.Probe{Success: false, CreatedAt: at},
		reason: "failed",
	})
	copied := p2.LastErrors()
	copied[target.ID] = last
	again := p2.LastErrors()
	assert.Equal(t, "failed", again[target.ID].Text)
}

func TestLastErrorsConcurrentReads(t *testing.T) {
	t.Parallel()

	cfg := &config.Config{Prober: config.Prober{FailureThreshold: 1}}
	p := NewProber(cfg, nil, nil)
	target := &entity.Target{ID: uuid.New(), Source: "https://api.local/health", Status: statusUp}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
				_ = p.LastErrors()
			}
		}
	})

	now := time.Now()
	for i := range 500 {
		probe := &entity.Probe{Success: i%2 == 0, CreatedAt: now.Add(time.Duration(i) * time.Second)}
		target.Status = statusUp
		p.transition(probeResult{target: target, probe: probe, reason: "failed"})
	}

	close(done)
	wg.Wait()
}
