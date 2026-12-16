package main

import (
	"encoding/binary"
	"math"
)

const (
	tempoHop    = speechRate * 15 / 1000
	tempoSearch = speechRate * 9 / 1000
	tempoStep   = 4
)

type tempo struct {
	speed float64
	odd   []byte
	in    []float64
	pos   int
	next  float64
	begun bool
}

func newTempo(speed float64) *tempo {
	if speed == 1 || speed == 0 {
		return nil
	}
	return &tempo{speed: speed}
}

func (t *tempo) feed(pcm []byte) []byte {
	pcm = append(t.odd, pcm...)
	even := len(pcm) - len(pcm)%2
	for i := 0; i < even; i += 2 {
		t.in = append(t.in, float64(int16(binary.LittleEndian.Uint16(pcm[i:]))))
	}
	t.odd = append([]byte(nil), pcm[even:]...)
	var out []byte
	if !t.begun {
		if len(t.in) < 2*tempoHop {
			return nil
		}
		t.begun = true
		out = appendPCM(out, t.in[:tempoHop])
	}
	for {
		target := t.next + tempoHop*t.speed
		if len(t.in) < int(target)+tempoSearch+2*tempoHop || len(t.in) < t.pos+2*tempoHop {
			break
		}
		t.next = target
		tail := t.in[t.pos+tempoHop : t.pos+2*tempoHop]
		best := t.match(tail, int(target))
		mixed := make([]float64, tempoHop)
		for i := range mixed {
			w := 0.5 - 0.5*math.Cos(math.Pi*(float64(i)+0.5)/tempoHop)
			mixed[i] = tail[i]*(1-w) + t.in[best+i]*w
		}
		out = appendPCM(out, mixed)
		t.pos = best
		if drop := min(t.pos, int(t.next)-tempoSearch); drop > speechRate {
			t.in = append([]float64(nil), t.in[drop:]...)
			t.pos -= drop
			t.next -= float64(drop)
		}
	}
	return out
}

func (t *tempo) flush() []byte {
	if !t.begun {
		return appendPCM(nil, t.in)
	}
	return appendPCM(nil, t.in[min(len(t.in), t.pos+tempoHop):])
}

func (t *tempo) match(tail []float64, target int) int {
	lo, hi := max(0, target-tempoSearch), target+tempoSearch
	best := t.closest(tail, lo, hi, tempoStep)
	return t.closest(tail, max(lo, best-tempoStep), min(hi, best+tempoStep), 1)
}

func (t *tempo) closest(tail []float64, lo, hi, step int) int {
	best, score := lo, math.Inf(-1)
	for at := lo; at <= hi; at += step {
		var dot, energy float64
		for i, x := range tail {
			y := t.in[at+i]
			dot += x * y
			energy += y * y
		}
		if s := dot / math.Sqrt(energy+1); s > score {
			best, score = at, s
		}
	}
	return best
}

func appendPCM(out []byte, samples []float64) []byte {
	for _, x := range samples {
		out = binary.LittleEndian.AppendUint16(out, uint16(int16(min(max(math.Round(x), math.MinInt16), math.MaxInt16))))
	}
	return out
}
