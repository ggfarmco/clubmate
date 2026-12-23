package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

var pairRule = RiskRule{Path: "plugins/remote/pair*", Label: "phone pairing"}

func (e *screenEnv) pending(b string, change func(*Board)) {
	_, err := e.a.store.mutateBoard(e.t.Context(), testWS, b, func(b *Board) error {
		next := b.clone()
		change(&next)
		b.Pending = &next
		return nil
	})
	require.NoError(e.t, err)
}

func TestMergeBlock(t *testing.T) {
	timer := Gate{Decider: userLocal, Fallback: &Fallback{After: time.Hour, To: opusModel}}
	for name, tt := range map[string]struct {
		gate    Gate
		risk    []RiskRule
		pending bool
		line    string
		more    string
	}{
		"nobody decides for you": {Gate{Decider: userLocal}, secretsRule, false, "At Merge, only you decide. A card there waits until you answer.", ""},
		"a decider":              {timer, nil, false, "At Merge, Opus decides if you don't answer for 1 hour. With “I'm away” on, at once.", "Every card at Merge can land without you."},
		"a decider and rules":    {timer, secretsRule, false, "At Merge, Opus decides if you don't answer for 1 hour. With “I'm away” on, at once.", "Always wait for you: secrets."},
		"no gate, a rule":        {Gate{}, secretsRule, false, "At Merge, nobody has to approve. A card lands when its checks pass.", "Always wait for you: secrets."},
		"a model decides":        {Gate{Decider: "model:fable"}, nil, false, "At Merge, Fable decides. A card does not wait for you.", ""},
		"a change waits":         {Gate{Decider: userLocal}, nil, true, "Now: at Merge, only you decide. A card there waits until you answer.", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newMergeScreens(t)
			b := e.finalGate(tt.gate)
			e.setRisk(b, tt.risk)
			if tt.pending {
				e.pending(b.ID, func(*Board) {})
			}
			b = e.boardNow(b.ID)
			id := howtoPage(b.ID)

			for _, mac := range []bool{true, false} {
				block, ok := e.a.mergeBlock(testWS, id, b, false, mac)

				require.True(t, ok)
				var words []any
				for _, n := range findNodes(block, func(n sdui.Node) bool { return n.Type == "text" }) {
					words = append(words, n.Props["text"])
				}
				want := []any{tt.line}
				if tt.more != "" {
					want = append(want, tt.more)
				}
				assert.Equal(t, want, words)
				assert.Contains(t, treeJSON(t, e.a.pageTreeFor(t.Context(), testWS, id, mac)), mergeLabel)
			}
		})
	}

	e, _ := newMergeScreens(t)
	b := e.board()
	b.Steps = b.Steps[:3]
	_, ok := e.a.mergeBlock(testWS, howtoPage(b.ID), b, false, true)
	assert.False(t, ok)
}

type mergeUser struct {
	*screenEnv
	id    string
	board Board
	mac   bool
}

func (u *mergeUser) does(action string, value any) {
	u.t.Helper()
	send := u.phoneEvent
	if u.mac {
		send = u.event
	}
	out, err := send(u.id, action, value)
	require.NoError(u.t, err)
	if open, ok := out.(map[string]any); ok {
		switch page := open["open"].(type) {
		case map[string]string:
			u.id = page["page"]
		case map[string]any:
			u.id = page["page"].(string)
		}
	}
	if u.mac {
		require.NoError(u.t, internalsdui.Validate(u.tree()))
	}
}

func (u *mergeUser) rule(name, path string) map[string]string {
	d := u.a.form(testWS, u.id).Merge
	return map[string]string{u.id + "/" + d.ruleField("name"): name, u.id + "/" + d.ruleField("path"): path}
}

func (u *mergeUser) tree() sdui.Node {
	return u.a.pageTreeFor(u.t.Context(), testWS, u.id, u.mac)
}

func (e *screenEnv) opensMerge(b Board, mac bool) *mergeUser {
	u := &mergeUser{screenEnv: e, id: howtoPage(b.ID), board: b, mac: mac}
	if mac {
		u.does(actionKey, "m")
	} else {
		u.does(actionMergeOpen, nil)
	}
	return u
}

func TestMergeFormApplies(t *testing.T) {
	for name, mac := range map[string]bool{"mac": true, "phone": false} {
		t.Run(name, func(t *testing.T) {
			e, _ := newMergeScreens(t)
			b := e.mergeGate(time.Hour, "")
			e.setRisk(b, append([]RiskRule{{Label: "deletes user data"}}, secretsRule...))
			before := mergeOf(e.boardNow(b.ID))

			u := e.opensMerge(b, mac)
			assert.Contains(t, treeJSON(t, u.tree()), "Your 2 rules stay saved.")
			u.does(actionMergeWho, string(opusModel))
			u.does(actionMergeAfter, "7200")
			u.does(actionChoose, ruleChoice(RiskRule{Label: "deletes user data"}))
			u.does(actionChoose, choiceAddRule)
			u.does(actionRuleAdd, u.rule("phone pairing", "../remote/"))
			assert.Contains(t, treeJSON(t, u.tree()), errTextRule)
			u.does(actionRuleAdd, u.rule("phone pairing", pairRule.Path))
			text := treeJSON(t, u.tree())
			assert.Contains(t, text, "when an agent marks the card · off when you apply")
			assert.Contains(t, text, pairRule.Path+" · new")
			assert.Equal(t, before, mergeOf(e.boardNow(b.ID)))
			u.does(actionApply, nil)

			assert.Equal(t, mergeSettings{After: 7200, To: opusModel, Risk: append(secretsRule[:1:1], pairRule)}, mergeOf(e.boardNow(b.ID)))
			assert.Equal(t, howtoPage(b.ID), u.id)
			assert.NotContains(t, treeJSON(t, u.tree()), headingAlways)
		})
	}
}

func TestMergeFormSwitchesTheDeciderOff(t *testing.T) {
	for name, mac := range map[string]bool{"mac": true, "phone": false} {
		t.Run(name, func(t *testing.T) {
			e, _ := newMergeScreens(t)
			b := e.mergeGate(time.Hour, opusModel)
			e.setRisk(b, secretsRule)

			u := e.opensMerge(b, mac)
			u.does(actionMergeWho, "")
			assert.Contains(t, treeJSON(t, u.tree()), "Your 1 rule stays saved.")
			u.does(actionApply, nil)

			assert.Equal(t, mergeSettings{Risk: secretsRule}, mergeOf(e.boardNow(b.ID)))
		})
	}
}

func TestClickOnTheMergeStepOpensTheMergeForm(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, opusModel)
	id := howtoPage(b.ID)

	_, err := e.event(id, actionOpen, "merge")
	require.NoError(t, err)
	assert.Equal(t, formMerge, e.a.form(testWS, id).Kind)
	assert.Equal(t, mergeKeyLine, e.a.keyLine(testWS, id))

	_, err = e.event(id, actionKey, "esc")
	require.NoError(t, err)
	assert.Empty(t, e.a.form(testWS, id).Kind)
}

func TestEachNewRuleHasFieldsOfItsOwn(t *testing.T) {
	e, clk := newMergeScreens(t)
	u := e.opensMerge(e.mergeGate(time.Hour, opusModel), true)
	field := func() string {
		u.does(actionChoose, choiceAddRule)
		return u.a.form(testWS, u.id).Merge.ruleField("name")
	}
	first := field()
	u.does(actionCloseForm, nil)
	clk.advance(time.Second)

	assert.NotEqual(t, first, field())
	assert.Contains(t, treeJSON(t, u.tree()), u.a.form(testWS, u.id).Merge.ruleField("name"))
}

func TestMergeFormRefusesStaleValues(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, opusModel)
	u := e.opensMerge(b, true)
	u.does(actionMergeAfter, "7200")
	e.setFallback(b, &Fallback{After: 4 * time.Hour, To: opusModel})

	u.does(actionApply, nil)

	assert.Equal(t, int64(4*3600), mergeOf(e.boardNow(b.ID)).After)
	assert.Contains(t, treeJSON(t, u.tree()), textChanged)
	assert.Equal(t, "14400", nodeByID(t, u.tree(), u.id+"/form/after").Props["value"])
	u.does(actionMergeAfter, "7200")
	u.does(actionApply, nil)
	assert.Equal(t, int64(7200), mergeOf(e.boardNow(b.ID)).After)
}

func TestMergeFormKeepsATimeOfItsOwn(t *testing.T) {
	e, _ := newMergeScreens(t)
	u := e.opensMerge(e.mergeGate(45*time.Minute, "model:opus"), true)
	e.a.warmRuntimes(t.Context(), testWS)

	who := nodeByID(t, u.tree(), u.id+"/form/who").Props["options"].([]sdui.Option)
	after := nodeByID(t, u.tree(), u.id+"/form/after").Props["options"].([]sdui.Option)

	assert.Contains(t, after, sdui.Option{Value: "2700", Label: "45 min"})
	opus := 0
	for _, o := range who {
		if o.Label == "Opus" {
			opus++
		}
	}
	assert.Equal(t, 1, opus)
}

func TestMergeEffect(t *testing.T) {
	opus := func(after int64, rules ...RiskRule) mergeSettings {
		return mergeSettings{After: after, To: opusModel, Risk: rules}
	}
	secrets := secretsRule[0]
	for name, tt := range map[string]struct {
		gate     Gate
		was, set mergeSettings
		away     bool
		pending  int64
		want     []string
	}{
		"a decider":  {Gate{Decider: userLocal}, mergeSettings{}, opus(3600), false, 0, []string{"#1 and #2 wait at Merge; their hour starts when you apply."}},
		"two hours":  {Gate{Decider: userLocal}, mergeSettings{}, opus(7200), false, 0, []string{"#1 and #2 wait at Merge; their 2 hours start when you apply."}},
		"nobody":     {Gate{Decider: userLocal}, opus(3600), mergeSettings{}, false, 0, []string{"#1 and #2 stay with you."}},
		"away":       {Gate{Decider: userLocal}, mergeSettings{}, opus(3600), true, 0, []string{"“I'm away” is on, so Opus decides #1 and #2 as soon as you apply."}},
		"a rule off": {Gate{Decider: userLocal}, opus(3600, secrets), opus(3600), false, 0, []string{"Opus may then decide on cards that change " + secrets.Path + "."}},
		"new rules":  {Gate{Decider: userLocal}, opus(3600), opus(3600, secrets, pairRule), false, 0, []string{"2 rules are new."}},
		"new rule and time": {Gate{Decider: userLocal}, opus(3600), opus(7200, secrets), false, 0, []string{
			"#1 and #2 wait at Merge; their 2 hours start when you apply. One that changes " + secrets.Path + " keeps waiting for you.", "1 rule is new."}},
		"no gate": {Gate{}, mergeSettings{}, mergeSettings{Risk: secretsRule}, false, 0, []string{"1 rule is new.", "Other cards still land by themselves."}},
		"a change waits": {Gate{Decider: userLocal}, opus(1800), opus(7200), false, 3600, []string{
			"#1 and #2 wait at Merge; their 2 hours start when you apply.", "The change that waits to be switched on says 1 hour. Applying sets 2 hours there too."}},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newMergeScreens(t)
			b := e.finalGate(tt.gate)
			for _, title := range []string{"One", "Two"} {
				e.toMerge(b, title)
			}
			_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error { tt.was.set(b); return nil })
			require.NoError(t, err)
			if tt.pending > 0 {
				e.pending(b.ID, func(b *Board) { opus(tt.pending).set(b) })
			}
			if tt.away {
				e.goAway()
			}
			b = e.boardNow(b.ID)
			m, _ := e.a.mergeAtOf(b)

			assert.Equal(t, tt.want, e.a.mergeEffect(testWS, b, m, mergeDraft{Base: tt.was, Now: tt.set}))
		})
	}
}

func TestMergeEffectLeavesOutCardsHeldForTheirFiles(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, opusModel)
	e.setRisk(b, secretsRule)
	e.fx.changes(e.toMerge(b, "Read").ID, "tip1", "docs/a.md")
	e.tick()
	_, err := e.a.store.mutateCard(t.Context(), testWS, e.toMerge(b, "Gone").ID, func(c *Card) error {
		c.Risk = &CardRisk{Rules: rulesHash(secretsRule), Err: unreadGone}
		return nil
	})
	require.NoError(t, err)
	e.toMerge(b, "New")
	b = e.boardNow(b.ID)
	m, _ := e.a.mergeAtOf(b)

	for want, set := range map[string]mergeSettings{
		"#1 waits at Merge; its 2 hours start when you apply.":             {After: 7200, To: opusModel, Risk: secretsRule},
		"#1, #2 and #3 wait at Merge; their 2 hours start when you apply.": {After: 7200, To: opusModel},
		"#1, #2 and #3 stay with you.":                                     {Risk: secretsRule},
	} {
		assert.Equal(t, want, e.a.mergeEffect(testWS, b, m, mergeDraft{Base: mergeOf(b), Now: set})[0])
	}
}

func TestPendingChangeShowsMergeSettings(t *testing.T) {
	e, _ := newMergeScreens(t)
	b := e.mergeGate(time.Hour, "")
	e.toMerge(b, "Ship")
	e.pending(b.ID, func(b *Board) { mergeSettings{After: 3600, To: opusModel, Risk: secretsRule}.set(b) })
	id := howtoPage(b.ID)

	for _, mac := range []bool{true, false} {
		page := e.a.pageTreeFor(t.Context(), testWS, id, mac)

		text := treeJSON(t, page)
		for _, want := range []string{
			"If you don't answer at Merge", "the card waits for you", "Opus decides after 1 hour",
			headingAlways, "every card", "those that change " + secretsRule[0].Path,
			"#1 waits at Merge. Its hour starts when you switch this on. One that changes " + secretsRule[0].Path + " keeps waiting for you.",
			tagNotOn, "Now: at Merge, only you decide.",
		} {
			assert.Contains(t, text, want)
		}
		assert.NotContains(t, text, "Cards on the board now")
		assert.Len(t, findNodes(page, func(n sdui.Node) bool { return n.ID == id+"/on" }), 1)
	}

	e.pending(b.ID, func(b *Board) { b.Risk = secretsRule })
	text := treeJSON(t, e.a.pageTreeFor(t.Context(), testWS, id, true))
	assert.Contains(t, text, "none")
	assert.Contains(t, text, "those that change "+secretsRule[0].Path)
}
