package boardserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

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

func TestPublishTwiceIsOnce(t *testing.T) {
	nori := newRig(t).owner("Nori", boardA)
	args := nori.next([]boardwire.Record{nori.post(1, "one")})
	var first, second boardwire.PublishReply
	nori.must(boardwire.MethodPublish, args, &first)
	nori.must(boardwire.MethodPublish, args, &second)
	assert.Equal(t, args.Batch, first.Revision)
	assert.Equal(t, first, second)
}

func TestPublishRefusesOldStorage(t *testing.T) {
	nori := newRig(t).owner("Nori", boardA)
	nori.publish([]boardwire.Record{nori.post(1, "one")})
	copied := *nori
	nori.publish([]boardwire.Record{nori.post(1, "two")})

	late := copied.next([]boardwire.Record{nori.post(1, "old")})
	late.Batch.ID = "of the copy"
	failed := nori.call(boardwire.MethodPublish, late, nil)
	require.Equal(t, boardwire.CodeStaleStorage, codeOf(failed))
	assert.Equal(t, &nori.rev, failed.Revision)
	out, failed := nori.changes(0)
	require.Nil(t, failed)
	assert.Equal(t, []string{"two"}, texts(t, out))
}

func TestPublishAppliesAllOrNothing(t *testing.T) {
	nori := newRig(t).owner("Nori", boardA)
	absent := sumOf("never sent")
	failed := nori.call(boardwire.MethodPublish, nori.next([]boardwire.Record{nori.post(1, "one"), nori.withFile(absent)}), nil)
	require.Equal(t, boardwire.CodeBadRequest, codeOf(failed))
	assert.Equal(t, []string{absent}, failed.Missing)
	var left boardwire.ManifestReply
	nori.must(boardwire.MethodManifest, nori.me(), &left)
	assert.Equal(t, boardwire.ManifestReply{Records: map[string]string{}}, left)
}

func TestChangesComeInPagesAndThenOnlyTheDifference(t *testing.T) {
	nori := newRig(t).owner("Nori", boardA)
	nori.open()
	anna := nori.guest("Anna")
	big := strings.Repeat("x", 1<<20)
	for part := range 2 {
		var put []boardwire.Record
		for i := range 3 {
			put = append(put, nori.post(3*part+i, fmt.Sprint(3*part+i, big)))
		}
		nori.publish(put)
	}
	var all []string
	since, pages := int64(0), 0
	for more := true; more; pages++ {
		out, failed := anna.changes(since)
		require.Nil(t, failed)
		assert.Equal(t, pages == 0, out.Reset)
		all = append(all, texts(t, out)...)
		since, more = out.Seq, out.More
	}
	assert.Equal(t, 2, pages)
	assert.Equal(t, 6, len(all))

	nori.publish([]boardwire.Record{nori.post(1, "short")}, boardwire.EntryKey("fc_1", 2))
	out, failed := anna.changes(since)
	require.Nil(t, failed)
	assert.False(t, out.Reset)
	assert.Equal(t, []string{"short"}, texts(t, out))
	assert.Equal(t, []string{boardwire.EntryKey("fc_1", 2)}, out.Delete)
	ahead, failed := anna.changes(out.Seq + 1)
	require.Nil(t, failed)
	assert.True(t, ahead.Reset)
	assert.NotEmpty(t, ahead.Put)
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

func TestAQuietStreamStaysOpenOverHTTP2(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	r.server.streamWrite, r.server.keepAlive = 100*time.Millisecond, 400*time.Millisecond
	web := httptest.NewUnstartedServer(r.server.Handler())
	web.EnableHTTP2 = true
	web.Config.WriteTimeout = 200 * time.Millisecond
	web.StartTLS()
	defer web.Close()
	ctx, cancel := context.WithTimeout(t.Context(), patient)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, web.URL+boardwire.PathEvents, nil)
	require.NoError(t, err)
	req.Header.Set(boardwire.ProtocolHeader, "1")
	req.Header.Set("Authorization", "Bearer "+nori.Token)
	res, err := web.Client().Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 2, res.ProtoMajor)
	alive := 0
	for lines := bufio.NewScanner(res.Body); alive < 3; {
		require.True(t, lines.Scan(), "the stream ended after %d keep-alives: %v", alive, lines.Err())
		if lines.Text() == ": on" {
			alive++
		}
	}
}

func TestLinkWorksOnceForADay(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	use := func(code string) string {
		_, failed := r.join(code, "Anna", "", newKey(t), false)
		return codeOf(failed)
	}
	once := nori.invite().Code
	assert.Empty(t, use(once))
	assert.Equal(t, boardwire.CodeLinkUsed, use(once))

	gone := nori.invite()
	nori.must(boardwire.MethodInviteCancel, boardwire.InviteCancelArgs{Engine: nori.engine, Invite: gone.ID}, nil)
	assert.Equal(t, boardwire.CodeLinkCancelled, use(gone.Code))

	late := nori.invite()
	r.wait(boardwire.InviteLife - time.Minute)
	lastMinute := nori.invite()
	r.wait(time.Minute)
	_, failed := r.join(late.Code, "Anna", "", newKey(t), false)
	require.Equal(t, boardwire.CodeLinkExpired, codeOf(failed))
	assert.WithinDuration(t, late.Expires, *failed.At, time.Second)
	assert.Empty(t, use(lastMinute.Code))
}

func TestWrongCodesAreLimited(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	good := nori.invite().Code
	try := func(code string) string {
		_, failed := r.join(code, "Anna", "", newKey(t), false)
		return codeOf(failed)
	}
	for range triesAnHour {
		require.Equal(t, boardwire.CodeNotFound, try(boardwire.NewCode()))
	}
	assert.Equal(t, boardwire.CodeTooManyTries, try(good))
	r.wait(time.Hour)
	assert.Empty(t, try(good))
}

func TestTheAddressOfACallerIsForgedByNobody(t *testing.T) {
	req := &http.Request{RemoteAddr: "203.0.113.7:4000", Header: http.Header{"X-Forwarded-For": {"198.51.100.1, 192.0.2.9"}}}
	assert.Equal(t, "203.0.113.7", (&Server{}).address(req))
	behind := &Server{cfg: Config{BehindProxy: true}}
	assert.Equal(t, "192.0.2.9", behind.address(req))
	req.Header.Set("X-Forwarded-For", "2001:db8:1:2:3:4:5:6")
	assert.Equal(t, "2001:db8:1:2::/64", behind.address(req))
}

func TestOnlyTheKeyThatWaitsIsConfirmed(t *testing.T) {
	nori := newRig(t).owner("Nori", boardA)
	nori.open()
	anna := nori.waiting("Anna")
	answer := boardwire.JoinAnswerArgs{Engine: nori.engine, Join: anna.Join, Key: newKey(t)}
	assert.Equal(t, boardwire.CodeBadRequest, codeOf(nori.call(boardwire.MethodJoinConfirm, answer, nil)))
	_, failed := anna.changes(0)
	assert.Equal(t, boardwire.CodeNoAccess, codeOf(failed))
	nori.confirm(anna)
	_, failed = anna.changes(0)
	assert.Nil(t, failed)
}

func TestBlobOnlyThroughALiveRecord(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	nori.open()
	anna := nori.guest("Anna")
	sum, failed := nori.putFile("the text")
	require.Nil(t, failed)
	_, failed = anna.getFile(sum)
	require.Equal(t, boardwire.CodeNotFound, codeOf(failed), "no record names it")

	docs := nori.withFile(sum)
	nori.publish([]boardwire.Record{docs})
	got, failed := anna.getFile(sum)
	require.Nil(t, failed)
	assert.Equal(t, "the text", got)

	nori.publish(nil, docs.Key)
	_, failed = anna.getFile(sum)
	assert.Equal(t, boardwire.CodeNotFound, codeOf(failed))
	assert.NoFileExists(t, r.server.blobPath(boardA, sum))
}

func TestAPutBeforeItsPublishSurvivesTheSweep(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	sum, failed := nori.putFile("the text")
	require.Nil(t, failed)
	r.wait(unnamedLife - time.Minute)
	require.NoError(t, r.server.sweep(t.Context()))
	assert.FileExists(t, r.server.blobPath(boardA, sum))
	r.wait(2 * time.Minute)
	require.NoError(t, r.server.sweep(t.Context()))
	assert.NoFileExists(t, r.server.blobPath(boardA, sum))
	assert.Equal(t, []string{sum}, nori.call(boardwire.MethodPublish, nori.next([]boardwire.Record{nori.withFile(sum)}), nil).Missing)
}

func TestARetiredBoardKeepsOnlyItsState(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	nori.open()
	anna := nori.guest("Anna")
	sum, failed := nori.putFile("the text")
	require.Nil(t, failed)
	nori.publish([]boardwire.Record{nori.withFile(sum), nori.post(1, "one two three")})
	before, failed := anna.changes(0)
	require.Nil(t, failed)
	nori.must(boardwire.MethodBoardClose, nori.me(), nil)
	for range 2 {
		nori.must(boardwire.MethodBoardRetire, nori.me(), nil)
	}
	out, failed := anna.changes(before.Seq)
	require.Nil(t, failed)
	assert.Equal(t, boardwire.BoardRetired, out.State)
	assert.False(t, out.StateAt.IsZero())
	assert.Empty(t, out.Put)
	assert.NoFileExists(t, r.server.blobPath(boardA, sum))
	for _, name := range []string{dbName, dbName + "-wal"} {
		left, err := os.ReadFile(filepath.Join(r.dir, name))
		require.NoError(t, err)
		assert.NotContains(t, string(left), "one two three", name)
	}

	old := nori.engine
	nori.create()
	assert.Greater(t, nori.engine, old)
	nori.open()
	_, failed = anna.changes(0)
	assert.Equal(t, boardwire.CodeNoAccess, codeOf(failed), "a new board starts with no people")
	now, failed := nori.changes(before.Seq)
	require.Nil(t, failed)
	assert.True(t, now.Reset)
}

func TestTakeOverLeavesTheOtherBoardsAlone(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	second := *nori
	second.board = boardB
	second.create()
	next := nori.take()
	next.publish([]boardwire.Record{next.post(1, "from the new Mac")})
	second.publish([]boardwire.Record{second.post(1, "still here")})
	number := nori.me()
	number.Engine = next.engine
	assert.Equal(t, boardwire.CodeEngineMoved, codeOf(nori.call(boardwire.MethodPing, number, nil)), "the old device with the new number")
	assert.Equal(t, boardwire.CodeEngineMoved, codeOf(next.call(boardwire.MethodPing, nori.me(), nil)), "the new device with the old number")
}

func TestARestoredBoardOpensOnlyBySync(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	nori.open()
	anna, rita := nori.guest("Anna"), nori.guest("Rita")
	petr := nori.waiting("Petr")
	sum, failed := nori.putFile("the text")
	require.Nil(t, failed)
	nori.publish([]boardwire.Record{nori.withFile(sum), nori.post(1, "one")})
	seen, failed := anna.changes(0)
	require.Nil(t, failed)
	open := nori.invite().Code
	hostLink, err := r.server.HostLink(t.Context())
	require.NoError(t, err)
	backup := filepath.Join(t.TempDir(), "boards.tar.gz")
	require.NoError(t, r.server.Backup(t.Context(), backup))
	nori.remove(rita.Person)
	require.NoError(t, r.server.Restore(t.Context(), backup))

	var at boardwire.ConnectReply
	nori.must(boardwire.MethodConnect, nori.me(), &at)
	assert.Equal(t, boardwire.ConnectReply{State: boardwire.BoardLive, Restored: true, Revision: nori.rev}, at)
	for _, m := range []*mac{anna, rita} {
		_, failed := m.changes(0)
		assert.Equal(t, boardwire.CodeNoAccess, codeOf(failed))
	}
	assert.Equal(t, boardwire.CodeStaleStorage, codeOf(nori.call(boardwire.MethodPing, nori.me(), nil)))
	_, failed = r.join(open, "Eve", "", newKey(t), false)
	assert.Equal(t, boardwire.CodeLinkCancelled, codeOf(failed))
	_, failed = r.join(hostLink[strings.Index(hostLink, "#")+1:], "Eve", "", newKey(t), true)
	assert.Equal(t, boardwire.CodeLinkCancelled, codeOf(failed))

	var synced boardwire.PeopleSyncReply
	nori.must(boardwire.MethodPeopleSync, boardwire.PeopleSyncArgs{Engine: nori.engine, People: []boardwire.Member{
		{Person: anna.Person, Level: boardwire.LevelWatches, State: boardwire.MemberIn, Key: anna.key},
		{Person: rita.Person, State: boardwire.MemberRemoved, Key: rita.key},
		{Person: "fp_ffffffffffffffff", Level: boardwire.LevelWatches, State: boardwire.MemberIn},
	}}, &synced)
	assert.Equal(t, []string{"fp_ffffffffffffffff"}, synced.Unknown)
	for _, m := range []*mac{rita, petr} {
		_, failed := m.changes(0)
		assert.Equal(t, boardwire.CodeNoAccess, codeOf(failed))
	}
	again, failed := anna.changes(seen.Seq)
	require.Nil(t, failed)
	assert.True(t, again.Reset, "what a viewer has may be newer than the backup")
	assert.Equal(t, []string{"one"}, texts(t, again))
	text, failed := anna.getFile(sum)
	require.Nil(t, failed)
	assert.Equal(t, "the text", text)
}

func TestSyncKeepsTheStateOfARestoredBoard(t *testing.T) {
	for _, state := range []string{boardwire.BoardHidden, boardwire.BoardRetired} {
		t.Run(state, func(t *testing.T) {
			r := newRig(t)
			nori := r.owner("Nori", boardA)
			if state == boardwire.BoardRetired {
				nori.must(boardwire.MethodBoardRetire, nori.me(), nil)
			}
			backup := filepath.Join(t.TempDir(), "boards.tar.gz")
			require.NoError(t, r.server.Backup(t.Context(), backup))
			require.NoError(t, r.server.Restore(t.Context(), backup))
			nori.must(boardwire.MethodPeopleSync, boardwire.PeopleSyncArgs{Engine: nori.engine}, nil)
			var at boardwire.ConnectReply
			nori.must(boardwire.MethodConnect, nori.me(), &at)
			assert.Equal(t, boardwire.ConnectReply{State: state}, at)
		})
	}
}

func TestTheHostDeletesABoard(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	sum, failed := nori.putFile("the text")
	require.Nil(t, failed)
	list, err := r.server.Boards(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "Nori", list[0].Owner)
	assert.EqualValues(t, len("the text"), list[0].Bytes)
	require.NoError(t, r.server.DeleteBoard(t.Context(), boardA))
	assert.NoFileExists(t, r.server.blobPath(boardA, sum))
	assert.Equal(t, boardwire.CodeNoAccess, codeOf(nori.call(boardwire.MethodPing, nori.me(), nil)))
	assert.Error(t, r.server.DeleteBoard(t.Context(), boardA))
}

func TestFullDiskKeepsTheOldState(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	nori.publish([]boardwire.Record{nori.post(1, "one")})
	limit := func(pages int) {
		_, err := r.server.store.writer.Exec(fmt.Sprintf(`PRAGMA max_page_count = %d`, pages))
		require.NoError(t, err)
	}
	limit(1)
	args := nori.next([]boardwire.Record{nori.post(1, "two"), nori.post(2, strings.Repeat("x", 1<<20))})
	assert.Equal(t, boardwire.CodeServerFull, codeOf(nori.call(boardwire.MethodPublish, args, nil)))
	out, failed := nori.changes(0)
	require.Nil(t, failed)
	assert.Equal(t, []string{"one"}, texts(t, out))
	limit(1 << 20)
	nori.must(boardwire.MethodPublish, args, nil)
	assert.True(t, full(&fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}))
}

func TestABoardHasALimitOfSpace(t *testing.T) {
	r := newRig(t)
	nori := r.owner("Nori", boardA)
	nori.publish([]boardwire.Record{nori.post(1, "one")})
	r.server.mostBoard = 4 << 10

	_, failed := nori.putFile(strings.Repeat("a", 8<<10))
	assert.Equal(t, boardwire.CodeServerFull, codeOf(failed))
	assert.Equal(t, boardwire.CodeServerFull, codeOf(nori.call(boardwire.MethodPublish, nori.next([]boardwire.Record{nori.post(2, strings.Repeat("x", 8<<10))}), nil)))
	out, failed := nori.changes(0)
	require.Nil(t, failed)
	assert.Equal(t, []string{"one"}, texts(t, out))
	_, failed = nori.putFile("small")
	assert.Nil(t, failed)
}

func TestAnOldClubmateIsToldToUpdate(t *testing.T) {
	r := newRig(t)
	res, err := http.Post(r.web.URL+boardwire.PathRPC, "application/json", strings.NewReader(`{"method":"me"}`))
	require.NoError(t, err)
	defer res.Body.Close()
	var reply boardwire.Reply
	require.NoError(t, json.NewDecoder(res.Body).Decode(&reply))
	assert.Equal(t, boardwire.CodeTooOldClient, codeOf(reply.Error))
}

func TestHelloIsPlainAndAsksForNothing(t *testing.T) {
	res, err := http.Get(newRig(t).web.URL + boardwire.PathHello)
	require.NoError(t, err)
	defer res.Body.Close()
	var hi boardwire.Hello
	require.NoError(t, json.NewDecoder(res.Body).Decode(&hi))
	assert.Equal(t, boardwire.Hello{Protocol: boardwire.Protocol, Min: boardwire.MinProtocol}, hi)
}
