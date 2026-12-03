package stratum

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"testing"
)

func TestBuildHeaderLayout(t *testing.T) {
	job := Job{
		ID:        "job-1",
		PrevHash:  "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
		Coinbase1: "01020304",
		Coinbase2: "aabbccdd",
		Version:   0x20000000,
		Bits:      0x1d00ffff,
		NTime:     0x67500000,
	}

	header, err := BuildHeader(job, "11223344", []byte{0x55, 0x66, 0x77, 0x88}, 0x12345678)
	if err != nil {
		t.Fatal(err)
	}

	if got := binary.LittleEndian.Uint32(header[0:4]); got != job.Version {
		t.Fatalf("version = %08x, want %08x", got, job.Version)
	}
	if got := binary.LittleEndian.Uint32(header[68:72]); got != job.NTime {
		t.Fatalf("ntime = %08x, want %08x", got, job.NTime)
	}
	if got := binary.LittleEndian.Uint32(header[72:76]); got != job.Bits {
		t.Fatalf("bits = %08x, want %08x", got, job.Bits)
	}
	if got := binary.LittleEndian.Uint32(header[76:80]); got != 0x12345678 {
		t.Fatalf("nonce = %08x, want 12345678", got)
	}

	prev, _ := hex.DecodeString(job.PrevHash)
	for i := 0; i < 32; i++ {
		if header[4+i] != prev[31-i] {
			t.Fatalf("prevhash byte %d was not reversed", i)
		}
	}

	if header[36:68] == nil {
		t.Fatal("missing merkle root")
	}
}

func TestPoolTarget(t *testing.T) {
	target1, err := PoolTarget(1)
	if err != nil {
		t.Fatal(err)
	}
	target2, err := PoolTarget(2.9)
	if err != nil {
		t.Fatal(err)
	}
	targetLow, err := PoolTarget(0.5)
	if err != nil {
		t.Fatal(err)
	}

	if target1 != targetLow {
		t.Fatal("difficulty below 1 must use difficulty 1 target")
	}
	if target1 == target2 {
		t.Fatal("difficulty 2 must produce a smaller target")
	}
}

func TestPoolTargetRejectsInvalidDifficulty(t *testing.T) {
	for _, d := range []float64{0, -1, math.Inf(1), math.NaN()} {
		if _, err := PoolTarget(d); err == nil {
			t.Fatalf("expected error for difficulty %v", d)
		}
	}
}
