package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	promptDecisions = 8
	promptWords     = 300
	dossierAsk      = "Name in factory_step_done the documents you made (docs) and the choices that later steps must keep (decisions); replaces takes the fd_ id of a decision that yours replaces."
)

type toldDecision struct {
	at   time.Time
	line string
}

func (a *app) dossierLines(ctx context.Context, ws string, c Card) string {
	var told []toldDecision
	var papers []string
	read := func(c Card, of string) {
		b, _ := a.store.board(ws, c.Board)
		f := a.decidedFacts(ws, b, c)
		f.You = "The user"
		for _, r := range decidedRows(f) {
			if r.current() {
				told = append(told, toldDecision{at: r.At, line: r.toldLine(of)})
			}
		}
		for _, d := range documentRowsOf(f) {
			if at := a.dossiers.Path(ws, c.ID, d.Version); d.Newest && at != "" {
				papers = append(papers, "- "+joinRow(of+d.Label, d.Came)+": "+at)
			}
		}
	}
	if parent, ok := a.store.parentOf(ws, c); ok {
		if err := a.tl.load(ctx, ws, parent.ID); err != nil {
			fmt.Fprintf(os.Stderr, "factory: read the decisions of card #%s: %v\n", cardNo(parent), err)
		}
		read(parent, "#"+cardNo(parent)+" ")
	}
	read(c, "")
	slices.SortStableFunc(told, func(x, y toldDecision) int { return x.at.Compare(y.at) })
	var p strings.Builder
	p.WriteString("## Decisions and documents\n")
	if len(told) > 0 {
		p.WriteString("What was decided on this card, newest last:\n")
		if older := len(told) - promptDecisions; older > 0 {
			fmt.Fprintf(&p, "- %d older: factory_card shows them (decisions and requests)\n", older)
		}
		for _, d := range told[max(0, len(told)-promptDecisions):] {
			p.WriteString(d.line + "\n")
		}
	}
	if len(papers) > 0 {
		p.WriteString("The newest version of each document, in copies that Clubmate keeps:\n" + strings.Join(papers, "\n") + "\n")
	}
	p.WriteString(dossierAsk + "\n")
	return p.String()
}

func (r decidedRow) toldLine(of string) string {
	line := "- " + of + r.At.UTC().Format(entryLayout) + " "
	if r.Decision != "" && of == "" {
		line += "(" + r.Decision + ") "
	}
	about, words := r.Detail, r.Words
	if r.Question != "" {
		about = "“" + clip(excerptLines(plain(r.Question)), promptWords) + "”"
	}
	if r.told != "" {
		words = r.told
	}
	line += strings.TrimSpace(r.label() + " " + about)
	if words != "" {
		line += ": " + clip(words, promptWords)
	}
	if r.Why != "" {
		line = strings.TrimSuffix(line, ".") + ". Why: " + clip(excerptLines(plain(r.Why)), promptWords)
	}
	return strings.Join(strings.Fields(line), " ")
}
