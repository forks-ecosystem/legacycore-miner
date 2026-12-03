package stratum

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

type Job struct {
	ID           string
	PrevHash     string
	Coinbase1    string
	Coinbase2    string
	MerkleBranch []string
	Version      uint32
	Bits         uint32
	NTime        uint32
	CleanJobs    bool
}

func ParseNotify(msg Message) (Job, error) {
	if msg.Method != "mining.notify" {
		return Job{}, fmt.Errorf("unexpected notification method %q", msg.Method)
	}

	var params []json.RawMessage
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		return Job{}, fmt.Errorf("invalid mining.notify params: %w", err)
	}
	if len(params) != 9 {
		return Job{}, fmt.Errorf("mining.notify has %d parameters, expected 9", len(params))
	}

	var job Job
	fields := []*string{
		&job.ID,
		&job.PrevHash,
		&job.Coinbase1,
		&job.Coinbase2,
	}

	for i, dst := range fields {
		if err := json.Unmarshal(params[i], dst); err != nil {
			return Job{}, fmt.Errorf("mining.notify parameter %d: %w", i, err)
		}
	}

	if job.ID == "" {
		return Job{}, fmt.Errorf("empty job ID")
	}
	if err := validateHex("previous block hash", job.PrevHash, 32); err != nil {
		return Job{}, err
	}
	if err := validateHex("coinbase1", job.Coinbase1, -1); err != nil {
		return Job{}, err
	}
	if err := validateHex("coinbase2", job.Coinbase2, -1); err != nil {
		return Job{}, err
	}

	if err := json.Unmarshal(params[4], &job.MerkleBranch); err != nil {
		return Job{}, fmt.Errorf("invalid merkle branch: %w", err)
	}
	for i, branch := range job.MerkleBranch {
		if err := validateHex(fmt.Sprintf("merkle branch %d", i), branch, 32); err != nil {
			return Job{}, err
		}
	}

	var version, bits, ntime string
	if err := json.Unmarshal(params[5], &version); err != nil {
		return Job{}, fmt.Errorf("invalid version: %w", err)
	}
	if err := json.Unmarshal(params[6], &bits); err != nil {
		return Job{}, fmt.Errorf("invalid bits: %w", err)
	}
	if err := json.Unmarshal(params[7], &ntime); err != nil {
		return Job{}, fmt.Errorf("invalid ntime: %w", err)
	}
	if err := json.Unmarshal(params[8], &job.CleanJobs); err != nil {
		return Job{}, fmt.Errorf("invalid clean_jobs: %w", err)
	}

	var err error
	if job.Version, err = parseUint32Hex("version", version); err != nil {
		return Job{}, err
	}
	if job.Bits, err = parseUint32Hex("bits", bits); err != nil {
		return Job{}, err
	}
	if job.NTime, err = parseUint32Hex("ntime", ntime); err != nil {
		return Job{}, err
	}

	return job, nil
}

func ParseDifficulty(msg Message) (float64, error) {
	if msg.Method != "mining.set_difficulty" {
		return 0, fmt.Errorf("unexpected notification method %q", msg.Method)
	}

	var params []json.RawMessage
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		return 0, fmt.Errorf("invalid difficulty params: %w", err)
	}
	if len(params) != 1 {
		return 0, fmt.Errorf("mining.set_difficulty has %d parameters, expected 1", len(params))
	}

	var difficulty float64
	if err := json.Unmarshal(params[0], &difficulty); err != nil {
		return 0, fmt.Errorf("invalid difficulty: %w", err)
	}
	if math.IsNaN(difficulty) || math.IsInf(difficulty, 0) || difficulty <= 0 {
		return 0, fmt.Errorf("difficulty must be a positive finite number")
	}
	return difficulty, nil
}

func parseUint32Hex(name, value string) (uint32, error) {
	if len(value) == 0 || len(value) > 8 {
		return 0, fmt.Errorf("%s must contain 1 to 8 hex digits", name)
	}
	n, err := strconv.ParseUint(value, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, value, err)
	}
	return uint32(n), nil
}

func validateHex(name, value string, expectedBytes int) error {
	if len(value)%2 != 0 {
		return fmt.Errorf("%s has an odd number of hex digits", name)
	}
	if expectedBytes >= 0 && len(value) != expectedBytes*2 {
		return fmt.Errorf("%s must be %d bytes, got %d", name, expectedBytes, len(value)/2)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return fmt.Errorf("%s is not valid hex: %w", name, err)
	}
	return nil
}
