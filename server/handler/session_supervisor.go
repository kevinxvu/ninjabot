package handler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/storage"
	"github.com/rodrigo-brito/ninjabot/tools/log"
)

const (
	resumeMinDelay = 10 * time.Second
	resumeMaxDelay = 5 * time.Minute
	// resumeStagger spaces the sessions resumed at startup, so they do not
	// download their history from Binance all at once.
	resumeStagger = 500 * time.Millisecond
	// stableRun is how long a bot must run for its earlier failures to be
	// forgotten.
	stableRun = 10 * time.Minute
)

// supervision tracks the automatic restarts of one session.
type supervision struct {
	failures int
	// cancel stops the pending restart, if any.
	cancel context.CancelFunc
}

// resumeDelay grows with consecutive failures.
func resumeDelay(failures int) time.Duration {
	delay := resumeMinDelay
	for i := 1; i < failures && delay < resumeMaxDelay; i++ {
		delay *= 2
	}
	return min(delay, resumeMaxDelay)
}

// ResumeInterrupted restarts, in the background, the sessions that should be
// running but are not: those running when the server stopped, and those waiting
// for a retry. Sessions the user stopped stay stopped.
func (m *SignalManager) ResumeInterrupted() {
	sessions, err := m.db.GetSessionsByType("REALTIME_SIGNAL")
	if err != nil {
		log.Errorf("resume interrupted sessions: %v", err)
		return
	}
	scheduled := 0
	for _, session := range sessions {
		if session.AutoResume && !m.IsRunning(session.ID) {
			m.scheduleResume(session.ID, time.Duration(scheduled)*resumeStagger)
			scheduled++
		}
	}
	if scheduled > 0 {
		log.Infof("Resuming %d interrupted realtime sessions", scheduled)
	}
}

// scheduleResume restarts a session after delay, replacing any pending restart.
func (m *SignalManager) scheduleResume(sessionID string, delay time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	state := m.supervised[sessionID]
	if state == nil {
		state = &supervision{}
		m.supervised[sessionID] = state
	}
	if state.cancel != nil {
		state.cancel()
	}
	state.cancel = cancel
	m.mu.Unlock()

	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
		case <-time.After(delay):
			m.autoResume(ctx, sessionID)
		}
	}()
}

// forgetSupervision drops the pending restart and failure count of a session
// the user took over.
func (m *SignalManager) forgetSupervision(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state := m.supervised[sessionID]; state != nil {
		if state.cancel != nil {
			state.cancel()
		}
		delete(m.supervised, sessionID)
	}
}

func (m *SignalManager) autoResume(ctx context.Context, sessionID string) {
	session, err := m.db.GetSessionByID(sessionID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			m.handleFailure(sessionID, err, 0)
		}
		return
	}
	if !session.AutoResume {
		return
	}

	// Probe first: a session must not flip between running and error while
	// Binance is unreachable.
	if err := m.probe(ctx, session); err != nil {
		if ctx.Err() == nil {
			m.handleFailure(sessionID, fmt.Errorf("could not resume: %w", err), 0)
		}
		return
	}
	if ctx.Err() != nil {
		return
	}
	if _, err := m.resume(ctx, sessionID, true); err != nil && !errors.Is(err, ErrSessionBusy) {
		m.handleFailure(sessionID, fmt.Errorf("could not resume: %w", err), 0)
	}
}

// probe checks that the exchange serves the session's market.
func (m *SignalManager) probe(ctx context.Context, session *model.Session) error {
	feeder := m.feeder()
	if feeder == nil {
		return errExchangeUnavailable
	}
	_, err := feeder.CandlesByLimit(ctx, session.Pair, session.Timeframe, 1)
	return err
}

// handleFailure records why a session that should be running is not, alerts the
// user and schedules another attempt. ran is how long the bot had been running.
func (m *SignalManager) handleFailure(sessionID string, cause error, ran time.Duration) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	session, err := m.db.GetSessionByID(sessionID)
	if err != nil {
		log.Errorf("session %s failed (%v) and cannot be loaded: %v", sessionID, cause, err)
		return
	}
	if !session.AutoResume {
		return // stopped by the user meanwhile
	}

	m.mu.Lock()
	state := m.supervised[sessionID]
	if state == nil {
		state = &supervision{}
		m.supervised[sessionID] = state
	}
	if ran >= stableRun {
		state.failures = 0
	}
	state.failures++
	failures := state.failures
	m.mu.Unlock()
	delay := resumeDelay(failures)

	log.Errorf("Realtime session %s failed (attempt %d, next in %s): %v", sessionID, failures, delay, cause)
	repeated := session.Status == "error"
	now := time.Now()
	if session.Status == "running" || session.StoppedAt == nil {
		session.StoppedAt = &now
	}
	session.Status = "error"
	session.Error = cause.Error()
	if err := m.db.UpdateSession(session); err != nil {
		log.Errorf("Failed to mark session %s as failed: %v", sessionID, err)
	}
	// Later attempts of the same outage would only repeat the message.
	if !repeated {
		m.recordSessionEvent(sessionID, model.SessionEventTypeError, session.Error)
	}
	if failures == 1 {
		m.alerter.SessionFailure(session, delay)
	}
	m.scheduleResume(sessionID, delay)
}
