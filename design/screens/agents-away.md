# Agents · Away

Source: plugins/agents/away_view.go, away_events.go, rules_away.go

The page is the owner's. Another person has no entry of it in the list and cannot open it.

| Today | Place |
|---|---|
| Absence intervals, last read, empty state, Mark all read (Shift M), waiting item and Open it | Report header on Mac and phone |
| Groups, days, time, expand and collapse, select and open | Mac tree with keys and action bar. Phone has actions under each item |
| Landing with no card: ↩ or "Open diff" / "Open ‹editor›" in the bar | Mac |
| Landing with no card: title and time only; the row takes no tap and has no chevron. With other actions it unfolds them, without "Open diff" | iPhone, iPad |
| Landing of a card: a tap opens the card | all |
| Open session, run, card, cron, diff or report, apply item actions, back to session | Selected row. Destination depends on source and available editor. Stale actions require a refresh |
