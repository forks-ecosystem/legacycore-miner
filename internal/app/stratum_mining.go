package app

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sync/atomic"

	"github.com/forks-ecosystem/legacycore-miner/internal/consensus"
	"github.com/forks-ecosystem/legacycore-miner/internal/stratum"
)

type stratumTarget struct {
	value [32]byte
}

type stratumTargetState struct {
	value atomic.Pointer[stratumTarget]
}

func (s *stratumTargetState) Store(target [32]byte) {
	copyTarget := &stratumTarget{value: target}
	s.value.Store(copyTarget)
}

func (s *stratumTargetState) Load() *stratumTarget {
	return s.value.Load()
}

type stratumCandidate struct {
	jobID       string
	extraNonce2 string
	ntime       string
	nonce       string
}

type stratumSubmitResult struct {
	accepted bool
	err      error
}

func (m *Model) runStratumWorkers(
	ctx context.Context,
	job stratum.Job,
	subscription stratum.SubscribeResult,
	targetState *stratumTargetState,
	candidates chan<- stratumCandidate,
) {
	workers := m.threads
	if workers < 1 {
		workers = 1
	}

	totalMiners := m.totalMiners
	if totalMiners < 1 {
		totalMiners = 1
	}

	stride := uint64(workers) * uint64(totalMiners)
	if stride == 0 {
		return
	}

	extraNonce1, err := hex.DecodeString(subscription.ExtraNonce1)
	if err != nil {
		fmt.Printf("Stratum extranonce1 error: %v\n", err)
		return
	}
	_ = extraNonce1

	for workerID := 0; workerID < workers; workerID++ {
		go func(workerID int) {
			// Each worker gets its own hasher. This matters for the
			// experimental pure-Go backend, which owns reusable scratch.
			hasher := newHasher("LegacyCoinPoW")

			extraNonce2 := make([]byte, subscription.ExtraNonce2Size)

			slot := uint64(m.minerID)*uint64(workers) + uint64(workerID)
			if !writeBigEndianCounter(extraNonce2, slot) {
				return
			}

			startNonce := slot
			for {
				select {
				case <-ctx.Done():
					return
				default:
				}

				header, buildErr := stratum.BuildHeader(
					job,
					subscription.ExtraNonce1,
					extraNonce2,
					0,
				)
				if buildErr != nil {
					fmt.Printf("Stratum header error: %v\n", buildErr)
					return
				}

				for nonce := startNonce; nonce <= uint64(^uint32(0)); nonce += stride {
					select {
					case <-ctx.Done():
						return
					default:
					}

					binary.LittleEndian.PutUint32(header[76:80], uint32(nonce))

					hash, hashErr := hasher.HashHeaderRaw(header[:])
					m.count.hashCount.Add(1)
					if hashErr != nil {
						fmt.Printf("Stratum hashing error: %v\n", hashErr)
						return
					}

					target := targetState.Load()
					if target == nil {
						continue
					}

					if consensus.CheckHashTarget(hash, &target.value) == nil {
						candidate := stratumCandidate{
							jobID:       job.ID,
							extraNonce2: hex.EncodeToString(extraNonce2),
							ntime:       fmt.Sprintf("%08x", job.NTime),
							nonce:       fmt.Sprintf("%08x", uint32(nonce)),
						}

						select {
						case candidates <- candidate:
						case <-ctx.Done():
							return
						}
					}

					if nonce > uint64(^uint32(0))-stride {
						break
					}
				}

				// Move this worker to a new extranonce2 value after
				// exhausting its assigned nonce range.
				if !addBigEndianCounter(extraNonce2, stride) {
					return
				}
			}
		}(workerID)
	}
}

func writeBigEndianCounter(dst []byte, value uint64) bool {
	for i := len(dst) - 1; i >= 0; i-- {
		dst[i] = byte(value)
		value >>= 8
	}
	return value == 0
}

func addBigEndianCounter(dst []byte, value uint64) bool {
	for i := len(dst) - 1; i >= 0; i-- {
		sum := uint64(dst[i]) + (value & 0xff)
		dst[i] = byte(sum)
		value >>= 8

		if sum > 0xff {
			value++
		}
	}
	return value == 0
}
