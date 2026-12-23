package main

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var notASetting = map[string]bool{
	"Board.ID": true, "Board.Title": true, "Board.Template": true, "Board.Repo": true, "Board.Base": true,
	"Board.Live": true, "Board.Version": true, "Board.Pending": true,
	"Board.Edit": true, "Board.Edited": true, "Board.PendingBy": true, "Board.OnAsk": true,
	"Board.Ends": true, "Board.EndsProposed": true,
}

func TestEveryBoardFieldIsInTheChangeList(t *testing.T) {
	agents := []string{"fa_1"}
	live := Board{
		Columns: []Column{{ID: "work", Title: "Work", Kind: columnProgress}},
		Steps: []Step{{ID: "dev", Title: "Dev", Role: "dev", Column: "work", Kind: "feature", SameAgentAs: "plan", Experts: []string{"legal"}, Gate: &Gate{
			Decider: userLocal, When: []string{"architecture"}, Fallback: &Fallback{After: time.Hour, To: "model:fable"}, Committee: &Committee{Roles: []string{"legal"}, Rule: ruleAll},
		}}},
		Moves:  []Move{{From: "dev", To: "qa", Cap: 2}, {From: "dev", To: "done"}},
		Roles:  []Role{{ID: "dev", Title: "Dev", Filler: userLocal, Agents: &agents}},
		Source: map[string]Source{"dev": {Kind: sourceWords, Words: "as we said"}},
		Risk:   []RiskRule{{Path: "secrets/", Label: "secrets"}},
	}
	next := live.clone()
	tried := 0
	eachChange(t, reflect.ValueOf(&next).Elem(), "Board", func(path string) {
		tried++
		assert.False(t, sameSetup(live, next), "%s is not in boardChanges: a pending change of it would remove itself", path)
		on := live.clone()
		applyPending(&on, next)
		assert.True(t, sameSetup(on, next), "%s is not in applyPending: a switch-on would lose it", path)
	})
	require.Greater(t, tried, 30)
	slices.Reverse(next.Moves)
	assert.False(t, sameSetup(live, next), "the first forward move is where a card goes after a gate")
}

func eachChange(t *testing.T, v reflect.Value, path string, try func(path string)) {
	old := reflect.New(v.Type()).Elem()
	old.Set(v)
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			name := v.Type().Name() + "." + v.Type().Field(i).Name
			if !notASetting[name] {
				eachChange(t, v.Field(i), name, try)
			}
		}
		return
	case reflect.Pointer:
		eachChange(t, v.Elem(), path, try)
		v.SetZero()
	case reflect.Slice:
		eachChange(t, v.Index(0), path, try)
		v.SetZero()
	case reflect.Map:
		for _, key := range v.MapKeys() {
			item := reflect.New(v.Type().Elem()).Elem()
			item.Set(v.MapIndex(key))
			eachChange(t, item, path, func(path string) {
				v.SetMapIndex(key, item)
				try(path)
			})
			v.SetMapIndex(key, item)
		}
		v.SetZero()
	case reflect.String:
		v.SetString(v.String() + "x")
	case reflect.Int, reflect.Int64:
		v.SetInt(v.Int() + int64(time.Minute))
	case reflect.Bool:
		v.SetBool(!v.Bool())
	default:
		t.Fatal(fmt.Sprintf("%s: teach this test the kind %s", path, v.Kind()))
	}
	try(path)
	v.Set(old)
}
