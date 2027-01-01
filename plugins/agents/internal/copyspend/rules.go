package copyspend

import (
	"maps"
	"slices"
	"time"

	"clubmate/plugins/agents/harness"
)

// Piece is what one message spent.
type Piece struct {
	Message string    `json:"message"`
	From    time.Time `json:"from"`
	At      time.Time `json:"at"`
	USD     float64   `json:"usd"`
}

// Record is the spend of all copies of one author.
type Record struct {
	// Totals has the running total that each copy reported last. A new copy counts from zero and not from what its author spent.
	Totals map[string]float64 `json:"totals"`
	Pieces []Piece            `json:"pieces,omitempty"`
	// Writes grows with each change, also when a piece only grew.
	Writes int64 `json:"writes"`
}

// Report says that a copy of the author came to this total while it answered the message.
type Report struct {
	Copy    string
	Message string
	From    time.Time
	At      time.Time
	Total   harness.Cost
}

// charge puts what a copy spent since its last report into the piece of the message.
func charge(r Record, rep Report) (Record, float64) {
	last := r.Totals[rep.Copy]
	if last == rep.Total.Amount {
		return r, 0
	}
	usd := rep.Total.Since(last)
	r = r.with(rep.Copy, rep.Total.Amount)
	if i := slices.IndexFunc(r.Pieces, func(p Piece) bool { return p.Message == rep.Message }); i >= 0 {
		r.Pieces[i].USD += usd
		r.Pieces[i].At = rep.At
		return r, usd
	}
	r.Pieces = append(r.Pieces, Piece{Message: rep.Message, From: rep.From, At: rep.At, USD: usd})
	return r, usd
}

func (r Record) with(thread string, total float64) Record {
	next := Record{Totals: maps.Clone(r.Totals), Pieces: slices.Clone(r.Pieces), Writes: r.Writes + 1}
	if next.Totals == nil {
		next.Totals = map[string]float64{}
	}
	next.Totals[thread] = total
	return next
}
