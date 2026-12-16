package main

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTempoShortensSpeechAndKeepsItsPitch(t *testing.T) {
	const pitch = 140
	var in []byte
	for i := range 2 * speechRate {
		in = binary.LittleEndian.AppendUint16(in, uint16(int16(8000*math.Sin(2*math.Pi*pitch*float64(i)/speechRate))))
	}
	tm := newTempo(1.25)
	var out []byte
	for at := 0; at < len(in); at += 1501 {
		out = append(out, tm.feed(in[at:min(len(in), at+1501)])...)
	}
	out = append(out, tm.flush()...)

	seconds := float64(len(out)) / 2 / speechRate
	assert.InDelta(t, 2/1.25, seconds, 0.05)
	rises := 0
	prev := int16(0)
	for i := 0; i+1 < len(out); i += 2 {
		x := int16(binary.LittleEndian.Uint16(out[i:]))
		if prev < 0 && x >= 0 {
			rises++
		}
		prev = x
	}
	assert.InDelta(t, pitch, float64(rises)/seconds, 3)
}
