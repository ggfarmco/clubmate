package metrics

import "math"

const MaxBucket = 136

type Hist [MaxBucket + 1]float64

func Bucket(ms float64) int {
	return min(MaxBucket, max(0, int(math.Ceil(8*math.Log2(max(1, ms))))))
}

func (h *Hist) Add(buckets map[int]int) {
	for i, n := range buckets {
		if i >= 0 && i < len(h) {
			h[i] += float64(n)
		}
	}
}

func (h *Hist) Merge(other Hist) {
	for i, n := range other {
		h[i] += n
	}
}

func (h *Hist) N() float64 {
	sum := 0.0
	for _, n := range h {
		sum += n
	}
	return sum
}

func (h *Hist) Quantile(p float64) float64 {
	rank, below := p*h.N(), 0.0
	for i, n := range h {
		if n > 0 && below+n >= rank {
			return math.Exp2((float64(i) - 1 + (rank-below)/n) / 8)
		}
		below += n
	}
	return 0
}
