package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
)

const (
	typeNote      = "note"
	maxNotes      = 200
	maxNoteChars  = 1000
	maxNoteTitle  = 120
	maxApplyOps   = 600
	maxApplyMeta  = 256 << 10
	opPut         = "put"
	opRemove      = "remove"
	noteIDPattern = "fn_"
)

const keepApplied = 90 * 24 * time.Hour

var (
	errNoteText    = fmt.Errorf("invalid_params: a note is 1 to %d characters", maxNoteChars)
	errMemoryFull  = fmt.Errorf("memory is full (%d notes): remove a note first", maxNotes)
	errNoteMissing = errors.New("note not found")
	errNoteOp      = errors.New(`invalid_params: each op is {agent, op: "put", id, text, ...} or {agent, op: "remove", id}`)
	errNoteAgent   = errors.New("invalid_params: an agent id is letters, digits, _ and -")
)

type Note struct {
	ID         string    `json:"id"`
	Text       string    `json:"text"`
	Source     string    `json:"source,omitempty"`
	Run        string    `json:"run,omitempty"`
	At         time.Time `json:"at"`
	New        bool      `json:"new,omitempty"`
	Prev       string    `json:"prev,omitempty"`
	PrevSource string    `json:"prevSource,omitempty"`
	PrevRun    string    `json:"prevRun,omitempty"`
}

type noteOp struct {
	Agent string `json:"agent"`
	Op    string `json:"op"`
	Note
}

type notesArgs struct {
	Agents []string `json:"agents"`
	OpID   string   `json:"opId"`
}

type applyArgs struct {
	OpID string   `json:"opId"`
	Ops  []noteOp `json:"ops"`
	Meta string   `json:"meta,omitempty"`
}

type notesOut struct {
	Notes   map[string][]Note `json:"notes"`
	Applied *applyOut         `json:"applied,omitempty"`
}

type applyOut struct {
	Notes map[string][]Note `json:"notes"`
	Meta  string            `json:"meta,omitempty"`
}

func agentScope(agent string) string {
	return agentPrefix + agent
}

func validAgentID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (a *app) notesCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !pluginCaller(cmd, viaFactory) {
		return nil, errPluginOnly
	}
	var args notesArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return nil, err
	}
	for _, ag := range args.Agents {
		if !validAgentID(ag) {
			return nil, errNoteAgent
		}
	}
	out := notesOut{Notes: map[string][]Note{}}
	err := a.store.tx(ctx, func(tx *sql.Tx) error {
		for _, ag := range args.Agents {
			notes, err := notesOf(ctx, tx, ag)
			if err != nil {
				return err
			}
			out.Notes[ag] = notes
		}
		if args.OpID == "" {
			return nil
		}
		done, ok, err := appliedOp(ctx, tx, args.OpID)
		if ok {
			out.Applied = &done
		}
		return err
	})
	return out, err
}

func (a *app) applyCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !pluginCaller(cmd, viaFactory) {
		return nil, errPluginOnly
	}
	var args applyArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return nil, err
	}
	if err := checkApply(args); err != nil {
		return nil, err
	}
	texts := []*string{&args.Meta}
	for i := range args.Ops {
		texts = append(texts, &args.Ops[i].Text, &args.Ops[i].Prev)
	}
	if err := a.maskTexts(ctx, texts...); err != nil {
		return nil, err
	}
	var out applyOut
	err := a.store.tx(ctx, func(tx *sql.Tx) error {
		if args.OpID != "" {
			done, ok, err := appliedOp(ctx, tx, args.OpID)
			if err != nil || ok {
				out = done
				return err
			}
		}
		now := a.store.now()
		touched := map[string]bool{}
		for _, op := range args.Ops {
			touched[op.Agent] = true
			var err error
			if op.Op == opPut {
				err = putNote(ctx, tx, op.Agent, op.Note, now)
			} else {
				err = removeNote(ctx, tx, op.Agent, op.ID, now)
			}
			if err != nil {
				return err
			}
		}
		out = applyOut{Notes: map[string][]Note{}, Meta: args.Meta}
		for ag := range touched {
			notes, err := notesOf(ctx, tx, ag)
			if err != nil {
				return err
			}
			if len(notes) > maxNotes {
				return errMemoryFull
			}
			out.Notes[ag] = notes
		}
		if args.OpID == "" {
			return nil
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM applied_ops WHERE at < ? AND op NOT LIKE 'migrate:%'`, ms(now.Add(-keepApplied))); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO applied_ops(op, result, at) VALUES (?, ?, ?)`, args.OpID, string(raw), ms(now))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func checkApply(args applyArgs) error {
	if len(args.Ops) > maxApplyOps || len(args.Meta) > maxApplyMeta {
		return fmt.Errorf("invalid_params: at most %d ops and %d bytes of meta", maxApplyOps, maxApplyMeta)
	}
	for _, op := range args.Ops {
		if !validAgentID(op.Agent) {
			return errNoteAgent
		}
		switch {
		case op.Op == opPut:
			n := op.Note
			if !strings.HasPrefix(n.ID, noteIDPattern) || !validAgentID(n.ID) {
				return fmt.Errorf("invalid_params: a note id starts with %s", noteIDPattern)
			}
			if strings.TrimSpace(n.Text) == "" || utf8.RuneCountInString(n.Text) > maxNoteChars || !utf8.ValidString(n.Text) || utf8.RuneCountInString(n.Prev) > maxNoteChars {
				return errNoteText
			}
		case op.Op == opRemove && op.ID != "":
		default:
			return errNoteOp
		}
	}
	return nil
}

func notesOf(ctx context.Context, q querier, agent string) ([]Note, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, body, author, run, updated, new, prev, prev_source, prev_run FROM facts WHERE scope=? AND type=? AND deleted=0 ORDER BY rowid`, agentScope(agent), typeNote)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		var at int64
		if err := rows.Scan(&n.ID, &n.Text, &n.Source, &n.Run, &at, &n.New, &n.Prev, &n.PrevSource, &n.PrevRun); err != nil {
			return nil, err
		}
		n.At = fromMS(at)
		out = append(out, n)
	}
	return out, rows.Err()
}

func noteTitle(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if r := []rune(line); len(r) > maxNoteTitle {
		line = string(r[:maxNoteTitle])
	}
	return line
}

func putNote(ctx context.Context, q querier, agent string, n Note, now time.Time) error {
	at := n.At
	if at.IsZero() {
		at = now
	}
	_, err := q.ExecContext(ctx, `INSERT INTO facts(id, scope, key, type, title, body, author, created, updated, run, new, prev, prev_source, prev_run)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(scope, key) DO UPDATE SET type=excluded.type, title=excluded.title, body=excluded.body, author=excluded.author, updated=excluded.updated, run=excluded.run, new=excluded.new, prev=excluded.prev, prev_source=excluded.prev_source, prev_run=excluded.prev_run, deleted=0, deleted_reason=''`,
		newFactID(now), agentScope(agent), n.ID, typeNote, noteTitle(n.Text), n.Text, n.Source, ms(at), ms(at), n.Run, n.New, n.Prev, n.PrevSource, n.PrevRun)
	return err
}

func removeNote(ctx context.Context, q querier, agent, id string, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE facts SET deleted=1, deleted_reason='removed in the Factory', updated=? WHERE scope=? AND key=? AND deleted=0`, ms(now), agentScope(agent), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", errNoteMissing, id)
	}
	return nil
}

func appliedOp(ctx context.Context, q querier, op string) (applyOut, bool, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT result FROM applied_ops WHERE op=?`, op).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return applyOut{}, false, nil
	}
	if err != nil {
		return applyOut{}, false, err
	}
	var out applyOut
	return out, true, json.Unmarshal([]byte(raw), &out)
}
