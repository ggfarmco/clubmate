package boardserver

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"clubmate/pkg/boardwire"
)

const (
	maxBatchID  = 100
	maxChanges  = 4 << 20
	recordFrame = 256
)

func parsePublish(raw json.RawMessage) (action, error) {
	args, err := decodeArgs[boardwire.PublishArgs](raw)
	if err != nil {
		return nil, err
	}
	if args.Batch.N <= 0 || args.Batch.ID == "" || len(args.Batch.ID) > maxBatchID {
		return nil, badRequest("A publish needs its number and its id.")
	}
	named := make(map[string]bool, len(args.Put)+len(args.Delete))
	for _, rec := range args.Put {
		if err := rec.CheckSeal(); err != nil {
			return nil, badRequest(err.Error())
		}
		if named[rec.Key] {
			return nil, badRequest("A record is named twice in one publish.")
		}
		named[rec.Key] = true
	}
	for _, key := range args.Delete {
		if named[key] {
			return nil, badRequest("A record is named twice in one publish.")
		}
		named[key] = true
	}
	return func(v *visit) (any, error) {
		if args.Engine != v.board.engineNo {
			return nil, engineMoved()
		}
		return v.publish(args)
	}, nil
}

func (v *visit) connect(boardwire.EngineArgs) (any, error) {
	return boardwire.ConnectReply{State: v.board.state, Restored: v.board.restored, Revision: v.board.rev}, v.seen()
}

func (v *visit) ping(boardwire.EngineArgs) (any, error) {
	return nil, v.seen()
}

func (v *visit) seen() error {
	v.wake = v.wake || !present(v.board.seenAt, v.now)
	return v.exec(`UPDATE boards SET seen_at = ? WHERE id = ?`, v.now.UnixMilli(), v.board.id)
}

func (v *visit) manifest(boardwire.EngineArgs) (any, error) {
	type pair struct{ key, hash string }
	list, err := each(v.tx, func(r *sql.Rows, p *pair) error { return r.Scan(&p.key, &p.hash) },
		`SELECT key, hash FROM records WHERE board = ? AND deleted = 0`, v.board.id)
	out := boardwire.ManifestReply{Revision: v.board.rev, Records: make(map[string]string, len(list))}
	for _, p := range list {
		out.Records[p.key] = p.hash
	}
	return out, err
}

func (v *visit) publish(args boardwire.PublishArgs) (any, error) {
	b := v.board
	if b.state == boardwire.BoardRetired {
		return nil, badRequest("This board was taken back.")
	}
	if args.Batch == b.rev {
		return boardwire.PublishReply{Revision: b.rev, Seq: b.seq}, v.seen()
	}
	if args.Follows != b.rev || args.Batch.N <= b.rev.N {
		return nil, &boardwire.Error{Code: boardwire.CodeStaleStorage, Message: "The server has another state of this board.", Revision: &b.rev}
	}
	for _, rec := range args.Put {
		if rec.Board != b.id {
			return nil, badRequest("A record belongs to another board.")
		}
	}
	missing, err := v.missing(func(yield func(string) bool) {
		for _, rec := range args.Put {
			for _, sum := range rec.Blobs {
				if !yield(sum) {
					return
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, &boardwire.Error{Code: boardwire.CodeBadRequest, Message: "The server does not have a file that a record names.", Missing: missing}
	}
	unnamed := map[string]bool{}
	for _, rec := range args.Put {
		if err := v.put(rec, unnamed); err != nil {
			return nil, err
		}
	}
	for _, key := range args.Delete {
		if err := v.remove(key, unnamed); err != nil {
			return nil, err
		}
	}
	if err := v.freeFiles(unnamed); err != nil {
		return nil, err
	}
	v.wake = true
	return boardwire.PublishReply{Revision: args.Batch, Seq: b.seq},
		v.exec(`UPDATE boards SET rev_n = ?, rev_id = ?, seq = ?, seen_at = ? WHERE id = ?`, args.Batch.N, args.Batch.ID, b.seq, v.now.UnixMilli(), b.id)
}

func (v *visit) put(rec boardwire.Record, unnamed map[string]bool) error {
	var hash string
	err := v.row(`SELECT hash FROM records WHERE board = ? AND key = ? AND deleted = 0`, v.board.id, rec.Key).Scan(&hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if hash == rec.Hash {
		return nil
	}
	if err := v.dropNames(rec.Key, unnamed); err != nil {
		return err
	}
	v.board.seq++
	if err := v.exec(`INSERT OR REPLACE INTO records(board, key, kind, card, hash, to_person, open, body, seq) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.board.id, rec.Key, rec.Kind, rec.Card, rec.Hash, rec.To, rec.Open, []byte(rec.Body), v.board.seq); err != nil {
		return err
	}
	for n, sum := range rec.Blobs {
		if err := v.exec(`INSERT OR IGNORE INTO record_blobs(board, key, sha256, n) VALUES (?, ?, ?, ?)`, v.board.id, rec.Key, sum, n); err != nil {
			return err
		}
	}
	return nil
}

func (v *visit) remove(key string, unnamed map[string]bool) error {
	there, err := v.has(`SELECT 1 FROM records WHERE board = ? AND key = ? AND deleted = 0`, v.board.id, key)
	if err != nil || !there {
		return err
	}
	if err := v.dropNames(key, unnamed); err != nil {
		return err
	}
	v.board.seq++
	return v.exec(`UPDATE records SET deleted = 1, body = NULL, hash = '', to_person = '', open = 0, seq = ? WHERE board = ? AND key = ?`, v.board.seq, v.board.id, key)
}

func (v *visit) dropNames(key string, unnamed map[string]bool) error {
	sums, err := column[string](v.tx, `SELECT sha256 FROM record_blobs WHERE board = ? AND key = ?`, v.board.id, key)
	if err != nil {
		return err
	}
	for _, sum := range sums {
		unnamed[sum] = true
	}
	return v.exec(`DELETE FROM record_blobs WHERE board = ? AND key = ?`, v.board.id, key)
}

func (v *visit) freeFiles(unnamed map[string]bool) error {
	for sum := range unnamed {
		named, err := v.has(`SELECT 1 FROM record_blobs WHERE board = ? AND sha256 = ?`, v.board.id, sum)
		if err != nil {
			return err
		}
		if named {
			continue
		}
		if err := v.exec(`DELETE FROM blobs WHERE board = ? AND sha256 = ?`, v.board.id, sum); err != nil {
			return err
		}
		v.gone = append(v.gone, sum)
	}
	return nil
}

func (v *visit) changes(args boardwire.ChangesArgs) (any, error) {
	b := v.board
	out := &boardwire.ChangesReply{
		Seq: b.seq, State: b.state, StateAt: moment(b.stateAt), Level: v.level, LastSeen: moment(b.seenAt), Now: v.now.UTC(),
		Reset: args.Since <= 0 || args.Since < b.floor || args.Since > b.seq,
	}
	if b.state == boardwire.BoardRetired {
		return out, nil
	}
	since := args.Since
	if out.Reset {
		since = 0
	}
	return out, v.readChanges(out, since)
}

func (v *visit) readChanges(out *boardwire.ChangesReply, since int64) error {
	rows, err := v.sql.QueryContext(v.ctx, `SELECT r.key, r.kind, r.card, r.hash, r.to_person, r.open, r.body, r.seq, r.deleted,
			(SELECT coalesce(group_concat(n.sha256, ',' ORDER BY n.n), '') FROM record_blobs n WHERE n.board = r.board AND n.key = r.key)
		FROM records r WHERE r.board = ? AND r.seq > ? AND (r.deleted = 0 OR ?) ORDER BY r.seq`, v.board.id, since, !out.Reset)
	if err != nil {
		return err
	}
	defer rows.Close()
	size, last := 0, since
	for rows.Next() {
		var (
			rec     boardwire.Record
			body    []byte
			seq     int64
			deleted bool
			blobs   string
		)
		if err := rows.Scan(&rec.Key, &rec.Kind, &rec.Card, &rec.Hash, &rec.To, &rec.Open, &body, &seq, &deleted, &blobs); err != nil {
			return err
		}
		more := recordFrame + len(body) + len(blobs)
		if size > 0 && size+more > maxChanges {
			out.Seq, out.More = last, true
			return nil
		}
		size, last = size+more, seq
		if deleted {
			out.Delete = append(out.Delete, rec.Key)
			continue
		}
		if blobs != "" {
			rec.Blobs = strings.Split(blobs, ",")
		}
		rec.Board, rec.Body = v.board.id, body
		out.Put = append(out.Put, rec)
	}
	return rows.Err()
}

func present(seenAt int64, now time.Time) bool {
	return now.UnixMilli()-seenAt < awayAfter.Milliseconds()
}
