package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/forks-ecosystem/legacycore-miner/internal/stratum"
)

func (m *Model) runStratumLoop(ctx context.Context) {
	backoff := time.Second

	for {
		if ctx.Err() != nil {
			return
		}

		address := strings.TrimPrefix(m.stratumURL, "stratum+tcp://")
		address = strings.TrimPrefix(address, "tcp://")

		dialCtx, dialCancel := context.WithTimeout(ctx, 15*time.Second)
		client, err := stratum.Dial(dialCtx, address)
		dialCancel()

		if err != nil {
			fmt.Fprintf(os.Stderr, "Stratum connection failed: %v\n", err)
			if !waitStratumRetry(ctx, backoff) {
				return
			}
			backoff = nextStratumBackoff(backoff)
			continue
		}

		sessionCtx, sessionCancel := context.WithCancel(ctx)
		err = m.runStratumSession(sessionCtx, client)
		sessionCancel()
		_ = client.Close()

		if ctx.Err() != nil {
			return
		}

		if err != nil {
			fmt.Fprintf(os.Stderr, "Stratum session ended: %v\n", err)
		}

		if !waitStratumRetry(ctx, backoff) {
			return
		}
		backoff = nextStratumBackoff(backoff)
	}
}

func (m *Model) runStratumSession(ctx context.Context, client *stratum.Client) error {
	requestCtx, requestCancel := context.WithTimeout(ctx, 15*time.Second)
	subscription, err := client.Subscribe(requestCtx)
	requestCancel()
	if err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}

	if _, err := hex.DecodeString(subscription.ExtraNonce1); err != nil {
		return fmt.Errorf("invalid extranonce1: %w", err)
	}

	requestCtx, requestCancel = context.WithTimeout(ctx, 15*time.Second)
	err = client.Authorize(requestCtx, m.stratumUser, m.stratumPass)
	requestCancel()
	if err != nil {
		return fmt.Errorf("authorize: %w", err)
	}

	fmt.Fprintf(os.Stderr, "Stratum authorized as %s\n", m.stratumUser)

	target, err := stratum.PoolTarget(1)
	if err != nil {
		return err
	}

	var targetState stratumTargetState
	targetState.Store(target)

	candidates := make(chan stratumCandidate, maxInt(16, m.threads*4))
	submitResults := make(chan stratumSubmitResult, 16)
	submitSlots := make(chan struct{}, 8)

	type activeJob struct {
		ctx    context.Context
		cancel context.CancelFunc
	}

	jobs := make(map[string]activeJob)
	jobOrder := make([]string, 0, 6)
	var currentBits uint32

	cancelAllJobs := func() {
		for id, active := range jobs {
			active.cancel()
			delete(jobs, id)
		}
		jobOrder = jobOrder[:0]
	}

	removeJob := func(id string) {
		if active, ok := jobs[id]; ok {
			active.cancel()
			delete(jobs, id)
		}
		for i, existingID := range jobOrder {
			if existingID == id {
				jobOrder = append(jobOrder[:i], jobOrder[i+1:]...)
				break
			}
		}
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	lastHashes := m.count.hashCount.Load()
	lastTime := time.Now()
	var hashrate float64

	for {
		select {
		case <-ctx.Done():
			cancelAllJobs()
			return ctx.Err()

		case <-client.Done():
			cancelAllJobs()
			return stratum.ErrDisconnected

		case notification := <-client.Notifications():
			switch notification.Method {
			case "mining.set_difficulty":
				difficulty, parseErr := stratum.ParseDifficulty(notification)
				if parseErr != nil {
					fmt.Fprintf(os.Stderr, "Stratum difficulty error: %v\n", parseErr)
					continue
				}

				newTarget, targetErr := stratum.PoolTarget(difficulty)
				if targetErr != nil {
					fmt.Fprintf(os.Stderr, "Stratum target error: %v\n", targetErr)
					continue
				}

				targetState.Store(newTarget)
				fmt.Fprintf(os.Stderr, "Stratum difficulty: %g\n", difficulty)

			case "mining.notify":
				job, parseErr := stratum.ParseNotify(notification)
				if parseErr != nil {
					fmt.Fprintf(os.Stderr, "Stratum job error: %v\n", parseErr)
					continue
				}

				// clean_jobs invalidates every previously announced job.
				if job.CleanJobs {
					cancelAllJobs()
				}

				// A reused job ID replaces its previous instance.
				removeJob(job.ID)

				jobCtx, cancel := context.WithCancel(ctx)
				jobs[job.ID] = activeJob{ctx: jobCtx, cancel: cancel}
				jobOrder = append(jobOrder, job.ID)

				// Keep the current job and up to five recent jobs.
				for len(jobOrder) > 6 {
					oldest := jobOrder[0]
					jobOrder = jobOrder[1:]
					if active, ok := jobs[oldest]; ok {
						active.cancel()
						delete(jobs, oldest)
					}
				}

				currentBits = job.Bits
				go m.runStratumWorkers(jobCtx, job, subscription, &targetState, candidates)
				fmt.Fprintf(os.Stderr, "Stratum job: %s (clean=%t)\n", job.ID, job.CleanJobs)
			}

		case candidate := <-candidates:
			active, exists := jobs[candidate.jobID]
			if !exists || active.ctx.Err() != nil {
				continue
			}

			m.found.Add(1)
			select {
			case submitSlots <- struct{}{}:
				go func(candidate stratumCandidate, jobCtx context.Context) {
					defer func() { <-submitSlots }()

					submitCtx, cancel := context.WithTimeout(jobCtx, 15*time.Second)
					defer cancel()

					accepted, submitErr := client.Submit(
						submitCtx,
						m.stratumUser,
						candidate.jobID,
						candidate.extraNonce2,
						candidate.ntime,
						candidate.nonce,
					)
					result := stratumSubmitResult{accepted: accepted, err: submitErr}
					select {
					case submitResults <- result:
					case <-ctx.Done():
					}
				}(candidate, active.ctx)
			case <-ctx.Done():
				cancelAllJobs()
				return ctx.Err()
			}

		case result := <-submitResults:
			if result.err != nil {
				if errors.Is(result.err, context.Canceled) ||
					errors.Is(result.err, context.DeadlineExceeded) {
					fmt.Fprintf(os.Stderr, "Stratum share submission interrupted: %v\\n", result.err)
					continue
				}

				message := strings.ToLower(result.err.Error())
				if strings.Contains(message, "stale") ||
					strings.Contains(message, "job not found") {
					m.stale.Add(1)
				} else {
					m.rejected.Add(1)
				}
				fmt.Fprintf(os.Stderr, "Stratum share rejected: %v\\n", result.err)
			} else if result.accepted {
				m.accepted.Add(1)
				fmt.Fprintln(os.Stderr, "Stratum share accepted")
			} else {
				m.rejected.Add(1)
				fmt.Fprintln(os.Stderr, "Stratum share rejected by pool")
			}

		case now := <-ticker.C:
			hashes := m.count.hashCount.Load()
			elapsed := now.Sub(lastTime).Seconds()
			if elapsed > 0 {
				hashrate = float64(hashes-lastHashes) / elapsed
			}
			lastHashes = hashes
			lastTime = now

			select {
			case m.statsCh <- statsMsg{
				hashrate: hashrate,
				found:    m.found.Load(),
				accepted: m.accepted.Load(),
				rejected: m.rejected.Load(),
				stale:    m.stale.Load(),
				bits:     fmt.Sprintf("%08x", currentBits),
				running:  true,
			}:
			default:
			}
		}
	}
}

func waitStratumRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextStratumBackoff(current time.Duration) time.Duration {
	current *= 2
	if current > 30*time.Second {
		return 30 * time.Second
	}
	return current
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
