package client_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/JaimeStill/capstone-bunrei/client"
)

func TestTally_Empty(t *testing.T) {
	var tally client.Tally
	empty := sha256.Sum256(nil)
	want := client.Manifest{Digest: hex.EncodeToString(empty[:])}
	if got := tally.Manifest(); got.Batches != 0 || got.Chunks != 0 || got.Digest != want.Digest || got.Attempts != nil {
		t.Errorf("Manifest = %+v, want %+v", got, want)
	}
}

func TestTally_KnownDigest(t *testing.T) {
	var tally client.Tally
	tally.Add("aa11", 4)
	tally.Add("b", 0)
	tally.Add("", 3)

	input := []byte{
		0, 0, 0, 0, 0, 0, 0, 4, 'a', 'a', '1', '1',
		0, 0, 0, 0, 0, 0, 0, 1, 'b',
		0, 0, 0, 0, 0, 0, 0, 0,
	}
	sum := sha256.Sum256(input)
	got := tally.Manifest()
	if got.Batches != 3 || got.Chunks != 7 || got.Digest != hex.EncodeToString(sum[:]) {
		t.Errorf("Manifest = %d batches, %d chunks, digest %s; want 3, 7, %x", got.Batches, got.Chunks, got.Digest, sum)
	}
}

func TestTally_CopiesCountApart(t *testing.T) {
	var first client.Tally
	first.Add("aa11", 4)
	second := first
	second.Add("bb22", 5)

	sum := sha256.Sum256([]byte{0, 0, 0, 0, 0, 0, 0, 4, 'a', 'a', '1', '1'})
	if got := first.Manifest(); got.Batches != 1 || got.Chunks != 4 || got.Digest != hex.EncodeToString(sum[:]) {
		t.Errorf("original after its copy added = %+v, want 1 batch, 4 chunks, digest %x", got, sum)
	}
	if got := second.Manifest(); got.Batches != 2 || got.Chunks != 9 {
		t.Errorf("copy = %+v, want 2 batches, 9 chunks", got)
	}
}
