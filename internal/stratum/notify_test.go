package stratum

import (
	"encoding/json"
	"testing"
)

func TestParseNotify(t *testing.T) {
	msg := Message{
		Method: "mining.notify",
		Params: json.RawMessage(`[
	    "job-1",
	    "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff",
	    "01020304",
	    "aabbccdd",
	    ["11223344556677889900aabbccddeeff00112233445566778899aabbccddeeff"],
	    "20000000",
	    "1d00ffff",
	    "67500000",
	    true
	]`),
	}

	job, err := ParseNotify(msg)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != "job-1" {
		t.Fatalf("unexpected job ID: %q", job.ID)
	}
	if job.Version != 0x20000000 {
		t.Fatalf("unexpected version: %08x", job.Version)
	}
	if job.Bits != 0x1d00ffff {
		t.Fatalf("unexpected bits: %08x", job.Bits)
	}
	if job.NTime != 0x67500000 {
		t.Fatalf("unexpected ntime: %08x", job.NTime)
	}
	if !job.CleanJobs {
		t.Fatal("expected clean_jobs=true")
	}
	if len(job.MerkleBranch) != 1 {
		t.Fatalf("unexpected merkle branch length: %d", len(job.MerkleBranch))
	}
}

func TestParseDifficulty(t *testing.T) {
	msg := Message{
		Method: "mining.set_difficulty",
		Params: json.RawMessage(`[2.5]`),
	}

	got, err := ParseDifficulty(msg)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2.5 {
		t.Fatalf("got difficulty %v, want 2.5", got)
	}
}

func TestParseNotifyRejectsWrongParameterCount(t *testing.T) {
	msg := Message{
		Method: "mining.notify",
		Params: json.RawMessage(`["job-1"]`),
	}
	if _, err := ParseNotify(msg); err == nil {
		t.Fatal("expected error for incomplete notification")
	}
}
