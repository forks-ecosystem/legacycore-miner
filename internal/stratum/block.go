package stratum

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"

	"github.com/forks-ecosystem/legacycore-miner/internal/chainhash"
)

// BuildHeader constructs the 80-byte LegacyCoin PoW header.
// extranonce2 must contain exactly the size announced by mining.subscribe.
func BuildHeader(job Job, extraNonce1 string, extraNonce2 []byte, nonce uint32) ([80]byte, error) {
	var header [80]byte

	prevHash, err := hex.DecodeString(job.PrevHash)
	if err != nil || len(prevHash) != 32 {
		return header, fmt.Errorf("invalid previous block hash")
	}

	en1, err := hex.DecodeString(extraNonce1)
	if err != nil {
		return header, fmt.Errorf("invalid extranonce1: %w", err)
	}

	coinb1, err := hex.DecodeString(job.Coinbase1)
	if err != nil {
		return header, fmt.Errorf("invalid coinbase1: %w", err)
	}
	coinb2, err := hex.DecodeString(job.Coinbase2)
	if err != nil {
		return header, fmt.Errorf("invalid coinbase2: %w", err)
	}

	coinbase := make([]byte, 0, len(coinb1)+len(en1)+len(extraNonce2)+len(coinb2))
	coinbase = append(coinbase, coinb1...)
	coinbase = append(coinbase, en1...)
	coinbase = append(coinbase, extraNonce2...)
	coinbase = append(coinbase, coinb2...)

	merkleRoot := chainhash.DoubleHashB(coinbase)
	for i, branchHex := range job.MerkleBranch {
		branch, err := hex.DecodeString(branchHex)
		if err != nil || len(branch) != 32 {
			return header, fmt.Errorf("invalid merkle branch %d", i)
		}

		combined := make([]byte, 0, 64)
		combined = append(combined, merkleRoot[:]...)
		combined = append(combined, branch...)
		merkleRoot = chainhash.DoubleHashB(combined)
	}

	binary.LittleEndian.PutUint32(header[0:4], job.Version)

	// Stratum prevhash is displayed in RPC byte order.
	for i := 0; i < 32; i++ {
		header[4+i] = prevHash[31-i]
	}

	// Merkle root is already in the raw SHA256d byte order.
	copy(header[36:68], merkleRoot[:])

	binary.LittleEndian.PutUint32(header[68:72], job.NTime)
	binary.LittleEndian.PutUint32(header[72:76], job.Bits)
	binary.LittleEndian.PutUint32(header[76:80], nonce)

	return header, nil
}

var poolDiff1 = func() *big.Int {
	n, ok := new(big.Int).SetString(
		"00007fffff000000000000000000000000000000000000000000000000000000",
		16,
	)
	if !ok {
		panic("invalid pool difficulty-1 target")
	}
	return n
}()

// PoolTarget reproduces the LegacyBTC Pool difficultyToTarget rule:
// POOL_DIFF1 / max(1, floor(difficulty)).
func PoolTarget(difficulty float64) ([32]byte, error) {
	var target [32]byte

	if math.IsNaN(difficulty) || math.IsInf(difficulty, 0) || difficulty <= 0 {
		return target, fmt.Errorf("difficulty must be positive and finite")
	}

	floored := math.Floor(difficulty)
	if floored < 1 {
		floored = 1
	}
	if floored > math.MaxInt64 {
		return target, fmt.Errorf("difficulty is too large")
	}

	divisor := big.NewInt(int64(floored))
	value := new(big.Int).Div(new(big.Int).Set(poolDiff1), divisor)

	if value.Sign() <= 0 {
		return target, fmt.Errorf("difficulty target is zero")
	}
	if value.BitLen() > 256 {
		return target, fmt.Errorf("difficulty target exceeds 256 bits")
	}

	value.FillBytes(target[:])
	return target, nil
}
