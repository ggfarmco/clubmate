package council

import (
	"context"
	"strconv"
)

const talkPrefix = "talk/"

type Texts struct {
	h Storage
}

func NewTexts(h Storage) Texts {
	return Texts{h: h}
}

func (t Texts) Put(ctx context.Context, ws, council string, round int, seat string, a Answer) error {
	return t.h.StorageSet(ctx, textKey(ws, council, round, seat), a)
}

func (t Texts) Get(ctx context.Context, ws, council string, round int, seat string) (Answer, bool, error) {
	var a Answer
	ok, err := t.h.StorageGet(ctx, textKey(ws, council, round, seat), &a)
	return a, ok, err
}

func (t Texts) Round(ctx context.Context, ws string, c Council, round int) (map[string]Answer, error) {
	out := make(map[string]Answer, len(c.Seats))
	for _, s := range c.Seats {
		a, ok, err := t.Get(ctx, ws, c.ID, round, s.Role)
		if err != nil {
			return nil, err
		}
		if ok {
			out[s.Role] = a
		}
	}
	return out, nil
}

func (t Texts) Drop(ctx context.Context, ws, council string) error {
	return t.h.StorageDeletePrefix(ctx, textPrefix(ws, council))
}

func textPrefix(ws, council string) string {
	return talkPrefix + ws + "/" + council + "/"
}

func textKey(ws, council string, round int, seat string) string {
	return textPrefix(ws, council) + strconv.Itoa(round) + "/" + seat
}
