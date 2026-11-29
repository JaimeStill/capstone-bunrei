package client

import (
	"crypto/sha256"
	"encoding"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
)

// Tally counts a job's batches into a [Manifest]'s Batches, Chunks, and Digest, one batch at a
// time in sequence order, from each batch event's batchdigest and batchchunks. The zero value
// has counted no batch. A Tally is a value: a copy counts on from where the original stood, and
// adding to one leaves the other as it was.
type Tally struct {
	batches int
	chunks  int
	state   []byte
}

// Add counts one batch: its batchdigest and its batchchunks.
func (t *Tally) Add(digest string, chunks int) {
	h := t.resume()
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(digest))))
	h.Write([]byte(digest))
	state, err := h.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		panic(fmt.Sprintf("client: tally state: %v", err))
	}
	t.batches++
	t.chunks += chunks
	t.state = state
}

// Manifest returns the counts of the batches added so far: the [Manifest]'s Batches, Chunks, and
// Digest, its Attempts nil.
func (t Tally) Manifest() Manifest {
	return Manifest{
		Batches: t.batches,
		Chunks:  t.chunks,
		Digest:  hex.EncodeToString(t.resume().Sum(nil)),
	}
}

func (t Tally) resume() hash.Hash {
	h := sha256.New()
	if t.state != nil {
		if err := h.(encoding.BinaryUnmarshaler).UnmarshalBinary(t.state); err != nil {
			panic(fmt.Sprintf("client: tally state: %v", err))
		}
	}
	return h
}
