package boardserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/boardwire"
)

func TestEveryMethodForEveryCaller(t *testing.T) {
	callers := []string{"no token", "waits here", "removed", "watches", "engine", "moved engine", "engine of another board", "watches another board", "waits here, in on another"}
	const (
		onlyEngine = "- - - - + m - - -"
		reader     = "- - - + + m - - -"
		anyIn      = "- - - + + + + + +"
	)
	want := map[string]string{
		"me":            "- + + + + + + + +",
		"leave":         "- + + + + + - - +",
		"boards":        anyIn,
		"changes":       reader,
		"connect":       onlyEngine,
		"publish":       onlyEngine,
		"manifest":      onlyEngine,
		"people":        onlyEngine,
		"people.sync":   onlyEngine,
		"ping":          onlyEngine,
		"blobs.have":    onlyEngine,
		"board.open":    onlyEngine,
		"board.close":   onlyEngine,
		"board.retire":  onlyEngine,
		"invite.new":    onlyEngine,
		"invite.cancel": onlyEngine,
		"join.confirm":  onlyEngine,
		"join.refuse":   onlyEngine,
		"person.set":    onlyEngine,
		"person.remove": onlyEngine,
		"engine.take":   "- - - - + + - - -",
		"board.create":  "- - - - + + + - -",
		"no.such":       "- - - - - - - - -",
		"blob GET":      reader,
		"blob PUT":      onlyEngine,
		"events":        anyIn,
	}
	for name := range methods {
		require.Contains(t, want, name, "a new method needs its line here")
	}
	for name, line := range want {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, server started again %v", name, again), func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				old := r.owner("Nori", boardA)
				other := r.owner("Petr", boardB)
				old.open()
				other.open()
				removed := old.guest("Rita")
				old.remove(removed.Person)
				both := other.guest("Boris")
				seat, failed := r.join(old.invite().Code, "Boris", both.Token, both.key, false)
				require.Nil(t, failed)
				require.Equal(t, both.Person, seat.Person)
				engine := old.take()
				sum, failed := engine.putFile("a file")
				require.Nil(t, failed)
				engine.publish([]boardwire.Record{engine.withFile(sum)})
				who := []*mac{{rig: r}, engine.waiting("Willi"), removed, engine.guest("Anna"), engine, old, other, other.guest("Wanda"), both}
				if again {
					r.stop()
					r.start()
				}
				got := make([]string, len(who))
				for i, m := range who {
					m.board = boardA
					var failed *boardwire.Error
					switch name {
					case "blob GET":
						_, failed = m.getFile(sum)
					case "blob PUT":
						_, failed = m.putFile("another file")
					case "events":
						ctx, cancel := context.WithTimeout(t.Context(), patient)
						res := r.send(ctx, http.MethodGet, boardwire.PathEvents, m.Token, nil)
						if res.StatusCode != http.StatusOK {
							var reply boardwire.Reply
							require.NoError(t, json.NewDecoder(res.Body).Decode(&reply))
							failed = reply.Error
						}
						res.Body.Close()
						cancel()
					case "board.create":
						m.board = fmt.Sprintf("fb_%016d", i)
						failed = m.call(name, nil, nil)
					default:
						failed = m.call(name, engine.me(), nil)
					}
					switch codeOf(failed) {
					case boardwire.CodeNoAccess:
						got[i] = "-"
					case boardwire.CodeEngineMoved:
						got[i] = "m"
					case boardwire.CodeServerError, boardwire.CodeServerFull:
						got[i] = failed.Code
					default:
						got[i] = "+"
					}
				}
				for i, mark := range strings.Fields(line) {
					assert.Equal(t, mark, got[i], callers[i])
				}
			})
		}
	}
}

func TestRemovedPersonLosesStreamAndRecords(t *testing.T) {
	nori := newRig(t).owner("Nori", boardA)
	nori.open()
	anna := nori.guest("Anna")
	next := anna.listen()
	require.True(t, next(func(e boardwire.Event) bool { return e.Board == boardA }))
	nori.publish([]boardwire.Record{nori.post(1, "one")})
	require.True(t, next(func(e boardwire.Event) bool { return e.Seq > 1 }), "a publish reaches the stream")

	nori.remove(anna.Person)
	_, failed := anna.changes(0)
	assert.Equal(t, boardwire.CodeNoAccess, codeOf(failed))
	assert.False(t, next(func(boardwire.Event) bool { return false }), "the stream ends")
}
