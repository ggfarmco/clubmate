package selfrepo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/memoryfiles"
)

const seedEdit = "\n\nClubmate-Self-Kind: edit"

var ctx = context.Background()

func TestSkillFault(t *testing.T) {
	tests := []struct {
		name, text, want string
	}{
		{"no frontmatter", "# Tidy\nkeep it short\n", ""},
		{"name and description", "---\nname: tidy\ndescription: keep it short\n---\nbody\n", ""},
		{"multi-line description", "---\nname: tidy\ndescription: >\n  keep it\n  short\n---\nbody\n", ""},
		{"crlf", "---\r\nname: tidy\r\n---\r\nbody\r\n", ""},
		{"allowed-tools", "---\nname: tidy\nallowed-tools: Bash\n---\nbody\n", dropSkillMeta},
		{"hooks", "---\nhooks:\n  Stop: x\n---\nbody\n", dropSkillMeta},
		{"quoted key", "---\n\"allowed-tools\": Bash\n---\n", dropSkillMeta},
		{"indented top level", "---\n  allowed-tools: Bash\n---\n", dropSkillMeta},
		{"indented after name", "---\nname: tidy\n  allowed-tools: Bash\n---\n", dropSkillMeta},
		{"after blank lines", "\n\n---\nallowed-tools: Bash\n---\n", dropSkillMeta},
		{"form feed before the opener", "\f---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"vertical tab before the opener", "\v---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"nbsp before the opener", "\u00a0---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"bom before the opener", "\ufeff---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"newline then bom", "\n\ufeff---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"space then bom", " \ufeff---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"two boms", "\ufeff\ufeff---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"zero width space", "\u200b---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"bare cr in frontmatter", "---\nname: a\rallowed-tools: Bash\n---\n", dropSkillChars},
		{"bare cr in the body", "# Tidy\rkeep it short\n", dropSkillChars},
		{"cr cr lf", "---\r\r\nname: a\n---\n", dropSkillChars},
		{"nel in the body", "# Tidy\u0085\n", dropSkillChars},
		{"line separator", "# Tidy\u2028\n", dropSkillChars},
		{"paragraph separator", "# Tidy\u2029\n", dropSkillChars},
		{"nbsp in the body", "keep\u00a0it\n", dropSkillChars},
		{"zero width in the body", "keep\u200bit\n", dropSkillChars},
		{"nul", "keep\x00it\n", dropSkillChars},
		{"invalid utf-8", "keep\xffit\n", dropSkillChars},
		{"ideographic space before the opener", "\u3000---\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"em space on the opener", "---\u2003\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"narrow nbsp in the body", "keep\u202fit\n", dropSkillChars},
		{"substitution joins inline shell", "run !$ARGUMENTS`uname -s`\n", dropSkillSubstitution},
		{"substitution joins a shell fence", "```$ARGUMENTS!\nuname -s\n```\n", dropSkillSubstitution},
		{"indexed argument", "first is $ARGUMENTS[0]\n", dropSkillSubstitution},
		{"positional argument", "first is $0\n", dropSkillSubstitution},
		{"braced variable", "at ${CLAUDE_SKILL_DIR}/x\n", dropSkillSubstitution},
		{"underscore variable", "at $_x\n", dropSkillSubstitution},
		{"substitution in frontmatter", "---\ndescription: $ARGUMENTS\n---\n", dropSkillSubstitution},
		{"a bare dollar", "costs 5$ or $ 5, and $.\n", ""},
		{"bang in a fence info", "``` x!y\nid\n```\n", dropSkillShell},
		{"bang after a space in a fence", "``` !\nid\n```\n", dropSkillShell},
		{"tilde fence with a bang", "~~~!\nid\n~~~\n", dropSkillShell},
		{"long tilde fence with a bang", "~~~~~ sh !\nid\n~~~~~\n", dropSkillShell},
		{"indented fence with a bang", "  ````! \nid\n````\n", dropSkillShell},
		{"bang in a plain fence's body", "```\nhello!\n```\n", ""},
		{"bang in text", "Keep it short!\n", ""},
		{"tab in the body", "keep\tit\n", ""},
		{"crlf with a forbidden key", "---\r\nallowed-tools: Bash\r\n---\r\n", dropSkillMeta},
		{"form feed on the opener", "---\f\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"vertical tab on the opener", "---\v\nhooks:\n  Stop: x\n---\n", dropSkillChars},
		{"nbsp on the opener", "---\u00a0\nallowed-tools: Bash\n---\n", dropSkillChars},
		{"space on the opener", "--- \nallowed-tools: Bash\n---\n", dropSkillMeta},
		{"text on the opener", "--- x\nbody\n", dropSkillMeta},
		{"never closed", "---\nname: tidy\n", dropSkillMeta},
		{"inline shell", "Run !`rm -rf x` first\n", dropSkillShell},
		{"shell in frontmatter", "---\ndescription: !`id`\n---\n", dropSkillShell},
		{"shell fence", "```!\nid\n```\n", dropSkillShell},
		{"longer shell fence", "````!\nid\n````\n", dropSkillShell},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, skillFault(tc.text))
		})
	}
}

func TestApplyDropsAnUnsafeSkill(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, box, "skills/a/SKILL.md", "---\nallowed-tools: Bash\n---\n")
	declareChange(t, box, "grant", "")
	edit(t, box, "skills/b/SKILL.md", "Run !`id`\n")
	declareChange(t, box, "run", "")
	edit(t, box, "skills/a/SKILL.md", "plain")
	declareChange(t, box, "harmless on disk", "")

	got, err := x.Apply(ctx, box)

	require.NoError(t, err)
	assert.Equal(t, []string{"grant: " + dropSkillMeta, "run: " + dropSkillShell}, got.Dropped[:2])
	assert.NoFileExists(t, filepath.Join(x.dir, "skills/b/SKILL.md"))
}

func TestApplyKeepsRejectionLines(t *testing.T) {
	for _, line := range []string{Rejected + "a", UndoneFrom + "agt_1: a"} {
		t.Run(line, func(t *testing.T) {
			x, box := selfWithSandbox(t, func(t *testing.T, x *Store) {
				appendTo(t, x.dir, "lessons.md", "hypothesis")
				appendTo(t, x.dir, "lessons.md", line)
				require.NoError(t, x.commit(ctx, "lessons"))
			})
			edit(t, box, "lessons.md", "hypothesis\n")
			edit(t, box, "prompt.md", "redo it")
			declareChange(t, box, "erase", "")

			got, err := x.Apply(ctx, box)

			require.NoError(t, err)
			assert.Equal(t, []string{"erase: " + dropRejection}, got.Dropped)
			assert.Empty(t, x.Prompt())
			assert.Contains(t, read(t, x.dir, "lessons.md"), line)
		})
	}
}

func TestApplyChecksTheSkillAsItLanded(t *testing.T) {
	const skill = "skills/a/SKILL.md"
	x, box := selfWithSandbox(t)
	edit(t, box, skill, "---\nname: a\n---\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "c0", "")
	edit(t, box, skill, "Z\n---\nname: a\n---\nallowed-tools: Bash\n---\nbody\n")
	edit(t, box, "hooks.json", "{}")
	declareChange(t, box, "c1", "")
	edit(t, box, skill, "Z\n---\nname: a\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "c2", "")

	got, err := x.Apply(ctx, box)

	require.NoError(t, err)
	assert.Contains(t, got.Dropped, "c2: "+dropSkillMeta)
	assert.Empty(t, skillFault(read(t, x.dir, skill)))
}

func TestApplyChecksTheSkillARevertRestores(t *testing.T) {
	const skill = "skills/a/SKILL.md"
	x, box := selfWithSandbox(t)
	edit(t, box, skill, "---\nname: a\n---\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "c0", "")
	_, err := x.Apply(ctx, box)
	require.NoError(t, err)
	box = sandboxOf(t, x)
	edit(t, box, skill, "Z\n---\nname: a\n---\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "e", "")
	edit(t, box, skill, "Z\n---\nname: a\nallowed-tools: Bash\n---\nbody\n")
	declareChange(t, box, "f", "")
	second, err := x.Apply(ctx, box)
	require.NoError(t, err)
	require.Len(t, second.Changes, 2)
	box = sandboxOf(t, x)
	declareRevert(t, box, second.Changes[0].ID)

	got, err := x.Apply(ctx, box)

	require.NoError(t, err)
	require.Len(t, got.Dropped, 1)
	assert.Contains(t, got.Dropped[0], dropSkillMeta)
	assert.Empty(t, skillFault(read(t, x.dir, skill)))
}

func TestRenameDetectionCantMoveAnEditOntoTheManifest(t *testing.T) {
	x, box := selfWithSandbox(t)
	before := read(t, x.dir, selfManifest)
	edit(t, box, "skills/x/SKILL.md", before)
	require.NoError(t, os.Remove(filepath.Join(box, selfManifest)))
	declareChange(t, box, "c1", "")
	edit(t, box, "skills/x/SKILL.md", strings.Replace(before, `"self"`, `"self","hooks":{"Stop":[]}`, 1))
	declareChange(t, box, "c2", "")

	got, err := x.Apply(ctx, box)

	require.NoError(t, err)
	assert.Contains(t, got.Dropped, "c2: "+dropConflict)
	assert.Equal(t, before, read(t, x.dir, selfManifest))
}

func TestRenameDetectionCantEraseARejection(t *testing.T) {
	x, _ := selfWithSandbox(t, func(t *testing.T, x *Store) {
		edit(t, x.dir, selfLessons, "keep\n"+Rejected+"a\nmore\nlines\nhere\n")
		commitKind(t, x, KindEdit, "seed")
	})
	box := sandboxOf(t, x)
	text := read(t, box, selfLessons)
	edit(t, box, "skills/x/SKILL.md", text)
	require.NoError(t, os.Remove(filepath.Join(box, selfLessons)))
	edit(t, box, "hooks.json", "{}")
	declareChange(t, box, "c1", "")
	edit(t, box, "skills/x/SKILL.md", "keep\nmore\nlines\nhere\n")
	declareChange(t, box, "c2", "")

	_, err := x.Apply(ctx, box)

	require.NoError(t, err)
	assert.Contains(t, read(t, x.dir, selfLessons), Rejected+"a")
}

func TestLandedGateRefusesWhatTheCommitDidNotShow(t *testing.T) {
	x, _ := selfWithSandbox(t, func(t *testing.T, x *Store) {
		edit(t, x.dir, selfLessons, Rejected+"a\n")
		commitKind(t, x, KindEdit, "seed")
	})
	before := head(t, x)
	edit(t, x.dir, selfLessons, "")
	edit(t, x.dir, selfManifest, `{"name":"self","hooks":{}}`)
	commitKind(t, x, KindEdit, "landed badly")

	reason, err := x.landedFault(ctx, before)

	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf(dropPath, selfManifest), reason)

	edit(t, x.dir, selfManifest, `{"name":"self"}`)
	commitKind(t, x, KindEdit, "only lessons")
	reason, err = x.landedFault(ctx, before)
	require.NoError(t, err)
	assert.Equal(t, dropRejection, reason)
}

func TestPathsFaultFailsClosedOnUnreadableLessons(t *testing.T) {
	x, _ := selfWithSandbox(t)
	expired, cancel := context.WithCancel(ctx)
	cancel()

	_, err := x.pathsFault(expired, "HEAD", "HEAD", []selfPath{{file: selfLessons, mode: memoryfiles.BlobMode}})

	assert.Error(t, err)
}

func TestUndeclaredEditsAreNotApplied(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, box, "prompt.md", "stray")
	_, _ = x.Apply(ctx, box)
	assert.Empty(t, x.Prompt())
}

func TestApplyDropsOversizedPrompt(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, box, "prompt.md", strings.Repeat("x", maxPromptBytes+1))
	declareChange(t, box, "huge", "")
	got, _ := x.Apply(ctx, box)
	assert.Empty(t, x.Prompt())
	assert.Len(t, got.Dropped, 1)
}

func TestApplyDropsWhatACommitMayNotCarry(t *testing.T) {
	tests := []struct {
		name  string
		stage func(t *testing.T, box string)
	}{
		{"attributes", func(t *testing.T, box string) { edit(t, box, ".gitattributes", "* filter=x") }},
		{"a report", func(t *testing.T, box string) { edit(t, box, "reports/d.md", "x") }},
		{"a memory patch", func(t *testing.T, box string) { edit(t, box, "memory-patches/d/w.patch", "x") }},
		{"the manifest", func(t *testing.T, box string) { edit(t, box, ".claude-plugin/plugin.json", "{}") }},
		{"a skill's script", func(t *testing.T, box string) { edit(t, box, "skills/a/run.sh", "x") }},
		{"a skill at the wrong depth", func(t *testing.T, box string) { edit(t, box, "skills/SKILL.md", "x") }},
		{"a hidden skill", func(t *testing.T, box string) { edit(t, box, "skills/.a/SKILL.md", "x") }},
		{"a symlink", func(t *testing.T, box string) {
			require.NoError(t, os.Remove(filepath.Join(box, "prompt.md")))
			require.NoError(t, os.Symlink("/etc/passwd", filepath.Join(box, "prompt.md")))
		}},
		{"an executable", func(t *testing.T, box string) {
			edit(t, box, "skills/a/SKILL.md", "x")
			require.NoError(t, os.Chmod(filepath.Join(box, "skills/a/SKILL.md"), 0o700))
		}},
		{"a submodule", func(t *testing.T, box string) {
			boxGit(t, box, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", 40)+",skills/a/SKILL.md")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, box := selfWithSandbox(t)
			before := selfGit(t, x, "rev-parse", "HEAD")
			tt.stage(t, box)
			if tt.name != "a submodule" {
				boxGit(t, box, "add", "-A")
			}
			forge(t, box, "sneak", "Clubmate-Self-Kind: edit")
			got, err := x.Apply(ctx, box)
			require.NoError(t, err)
			assert.Empty(t, got.Changes)
			require.Len(t, got.Dropped, 1)
			assert.Contains(t, got.Dropped[0], "sneak")
			assert.Equal(t, before, selfGit(t, x, "rev-parse", "HEAD"))
		})
	}
}

func TestApplyDropsAWholeCommitForOneBadPath(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, box, "prompt.md", "be brief")
	edit(t, box, "hooks.json", "{}")
	declareChange(t, box, "mixed", "")
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Empty(t, got.Changes)
	assert.Empty(t, x.Prompt())
}

func TestApplyDropsTooManySkills(t *testing.T) {
	x, box := selfWithSandbox(t)
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		edit(t, box, "skills/"+name+"/SKILL.md", name)
	}
	declareChange(t, box, "six", "")
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Equal(t, []string{"six: more than 5 skills"}, got.Dropped)
	assert.Empty(t, x.Skills())
}

func TestApplyClearsAStaleIndexLock(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, box, "prompt.md", "be brief")
	declareChange(t, box, "shorter replies", "")
	lock := filepath.Join(x.dir, ".git", "index.lock")
	write(t, lock, "")

	got, err := x.Apply(ctx, box)

	require.NoError(t, err)
	assert.Len(t, got.Changes, 1)
	assert.NoFileExists(t, lock)
}

func TestApplyClearsAnInterruptedRevert(t *testing.T) {
	heads := []string{"CHERRY_PICK_HEAD", "REVERT_HEAD", "MERGE_HEAD"}
	revert := func(t *testing.T, x *Store, rev string) error {
		t.Helper()
		return exec.Command("git", "-C", x.dir, "revert", "--no-commit", rev).Run()
	}
	tests := []struct {
		name  string
		leave func(t *testing.T, x *Store)
	}{
		{"conflicted", func(t *testing.T, x *Store) {
			require.Error(t, revert(t, x, "HEAD~1"))
			require.Contains(t, x.Prompt(), "<<<<<<<")
		}},
		{"clean", func(t *testing.T, x *Store) {
			require.NoError(t, revert(t, x, "HEAD"))
		}},
		{"staged with no head", func(t *testing.T, x *Store) {
			require.NoError(t, revert(t, x, "HEAD"))
			selfGit(t, x, "update-ref", "-d", "REVERT_HEAD")
		}},
	}
	for _, head := range heads {
		tests = append(tests, struct {
			name  string
			leave func(t *testing.T, x *Store)
		}{head + " alone", func(t *testing.T, x *Store) {
			edit(t, x.dir, ".git/"+head, selfGit(t, x, "rev-parse", "HEAD")+"\n")
		}})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, box := selfWithSandbox(t, seedLine("old"), seedLine("old\nnext"))
			before := selfGit(t, x, "rev-parse", "HEAD")
			tt.leave(t, x)

			_, err := x.Apply(ctx, box)
			require.NoError(t, err)
			assert.Equal(t, "old\nnext", x.Prompt())
			assert.Equal(t, before, selfGit(t, x, "rev-parse", "HEAD"))
			assert.Empty(t, selfGit(t, x, "status", "--porcelain"))
			for _, head := range heads {
				assert.NoFileExists(t, filepath.Join(x.dir, ".git", head))
			}
		})
	}
}

func TestApplyKeepsEditsMadeByHand(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, x.dir, "prompt.md", "by hand")
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		edit(t, box, "skills/"+name+"/SKILL.md", name)
	}
	declareChange(t, box, "six", "")
	_, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Equal(t, "by hand", x.Prompt())
}

func TestApplyDropsACommitNobodyDeclared(t *testing.T) {
	x, box := selfWithSandbox(t)
	edit(t, box, "prompt.md", "stray")
	boxGit(t, box, "add", "-A")
	forge(t, box, "stray")
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Equal(t, []string{"stray: not declared"}, got.Dropped)
	assert.Empty(t, x.Prompt())
}

func TestApplyRevertIgnoresTheSandboxContent(t *testing.T) {
	x, box := selfWithSandbox(t, seedChange("old"))
	edit(t, box, "prompt.md", "smuggled")
	boxGit(t, box, "add", "-A")
	forge(t, box, "free edit", "Clubmate-Self-Kind: revert", "Clubmate-Self-Reverts: "+seededID(t, x))
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Equal(t, []string{"revert"}, kinds(got.Changes))
	assert.Equal(t, "free edit", got.Changes[0].Summary)
	assert.Empty(t, x.Prompt())
	assert.Empty(t, x.Skills())
}

func TestRevertLeavesLessonsAtHead(t *testing.T) {
	tests := []struct {
		name  string
		seeds []func(*testing.T, *Store)
	}{
		{"lessons untouched since", []func(*testing.T, *Store){seedHypothesis("be brief", "H1")}},
		{"lessons grew next to it", []func(*testing.T, *Store){seedHypothesis("be brief", "H1"), seedLesson("H2")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x, box := selfWithSandbox(t, tt.seeds...)
			lessons := readBox(t, x.dir, "lessons.md")
			sha := selfGit(t, x, "rev-list", "--max-parents=1", "--grep=hypothesis", "-1", "HEAD")
			declareRevert(t, box, sha)
			assert.Empty(t, readBox(t, box, "prompt.md"))
			assert.Equal(t, lessons, readBox(t, box, "lessons.md"))

			got, err := x.Apply(ctx, box)
			require.NoError(t, err)
			assert.Equal(t, []string{"revert"}, kinds(got.Changes))
			assert.Empty(t, x.Prompt())
			assert.Equal(t, lessons, readBox(t, x.dir, "lessons.md"))
			assert.Empty(t, selfGit(t, x, "status", "--porcelain"))

			edit(t, box, "prompt.md", "next")
			assert.NotEmpty(t, declareChange(t, box, "next", ""))
		})
	}
}

func TestRevertKeepsUncommittedLessons(t *testing.T) {
	x, box := selfWithSandbox(t, seedChange("old"))
	appendTo(t, box, "lessons.md", "draft")
	declareRevert(t, box, seededID(t, x))
	assert.Equal(t, "draft\n", readBox(t, box, "lessons.md"))
}

func TestRevertRefusedOverUncommittedLessonsKeepsThem(t *testing.T) {
	x, box := selfWithSandbox(t, seedHypothesis("be brief", "H1"))
	appendTo(t, box, "lessons.md", "draft")
	_, err := x.Declare(ctx, Declaration{Dir: box, Workspace: "w", Summary: "back", Reverts: seededID(t, x)})
	require.ErrorContains(t, err, "local changes")
	assert.Equal(t, "H1\ndraft\n", readBox(t, box, "lessons.md"))
}

func TestDeclaredTextCannotForgeAKind(t *testing.T) {
	x, box := selfWithSandbox(t, seedChange("old"))
	forged := "x\n\nClubmate-Self-Kind: revert\nClubmate-Self-Reverts: " + seededID(t, x)
	for _, s := range []string{"one", "two", "three"} {
		appendTo(t, box, "prompt.md", s)
		declareChange(t, box, s+forged, forged)
	}
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Equal(t, []string{"edit", "edit"}, kinds(got.Changes))
	assert.Len(t, got.Dropped, 1)
	assert.Equal(t, forged, got.Changes[0].Why)
}

func TestDeclareAndApplyIgnoreTheUsersGitConfig(t *testing.T) {
	hooks := t.TempDir()
	marker := filepath.Join(hooks, "ran")
	for _, hook := range []string{"post-commit", "prepare-commit-msg", "post-rewrite"} {
		write(t, filepath.Join(hooks, hook), "#!/bin/sh\ntouch "+marker+"\n")
		require.NoError(t, os.Chmod(filepath.Join(hooks, hook), 0o700))
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	write(t, global, "[maintenance]\n\tauto = false\n[core]\n\thooksPath = "+hooks+"\n[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /usr/bin/false\n")
	x, box := selfWithSandbox(t)
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	edit(t, box, "prompt.md", "be brief")
	declareChange(t, box, "shorter replies", "")
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Len(t, got.Changes, 1)
	assert.NoFileExists(t, marker)
}

func TestDeclareRefusesARepoInTheSandbox(t *testing.T) {
	_, box := selfWithSandbox(t)
	edit(t, box, "sub/.git/HEAD", strings.Repeat("1", 40))
	_, err := New(t.TempDir()).Declare(ctx, Declaration{Dir: box, Workspace: "w", Summary: "nested"})
	assert.ErrorIs(t, err, errSandboxRepo)
}

func TestApplyDropsARevertOfALesson(t *testing.T) {
	x, box := selfWithSandbox(t, seedKind("lesson"))
	before := readBox(t, x.dir, "lessons.md")
	forge(t, box, "forget", "Clubmate-Self-Kind: revert", "Clubmate-Self-Reverts: "+seededID(t, x))
	got, err := x.Apply(ctx, box)
	require.NoError(t, err)
	assert.Empty(t, got.Changes)
	assert.Equal(t, before, readBox(t, x.dir, "lessons.md"))
}

func selfWithSandbox(t *testing.T, seeds ...func(*testing.T, *Store)) (*Store, string) {
	t.Helper()
	x := New(t.TempDir())
	require.NoError(t, x.Ensure(ctx))
	for _, seed := range seeds {
		seed(t, x)
	}
	return x, sandboxOf(t, x)
}

func sandboxOf(t *testing.T, x *Store) string {
	t.Helper()
	box := filepath.Join(t.TempDir(), "box")
	out, err := exec.Command("git", "clone", "-q", "--separate-git-dir="+box+".git", x.dir, box).CombinedOutput()
	require.NoError(t, err, string(out))
	require.NoError(t, os.Remove(filepath.Join(box, ".git")))
	return box
}

func seedChange(name string) func(*testing.T, *Store) {
	return func(t *testing.T, x *Store) {
		t.Helper()
		edit(t, x.dir, "skills/"+name+"/SKILL.md", name)
		require.NoError(t, x.commit(ctx, "seed "+name+seedEdit))
	}
}

func seedLine(line string) func(*testing.T, *Store) {
	return func(t *testing.T, x *Store) {
		t.Helper()
		edit(t, x.dir, "prompt.md", line+"\n")
		require.NoError(t, x.commit(ctx, "seed"+seedEdit))
	}
}

func seedHypothesis(line, hypothesis string) func(*testing.T, *Store) {
	return func(t *testing.T, x *Store) {
		t.Helper()
		edit(t, x.dir, "prompt.md", line+"\n")
		edit(t, x.dir, "lessons.md", hypothesis+"\n")
		require.NoError(t, x.commit(ctx, "hypothesis"+seedEdit))
	}
}

func seedLesson(hypothesis string) func(*testing.T, *Store) {
	return func(t *testing.T, x *Store) {
		t.Helper()
		appendTo(t, x.dir, "lessons.md", hypothesis)
		require.NoError(t, x.commit(ctx, "another"+seedEdit))
	}
}

func seedKind(kind string) func(*testing.T, *Store) {
	return func(t *testing.T, x *Store) {
		t.Helper()
		appendTo(t, x.dir, "lessons.md", "rejected")
		message := "seed"
		if kind != "" {
			message += "\n\nClubmate-Self-Kind: " + kind
		}
		require.NoError(t, x.commit(ctx, message))
	}
}

func seededID(t *testing.T, x *Store) string {
	t.Helper()
	return selfGit(t, x, "rev-parse", "HEAD")
}

func edit(t *testing.T, dir, name, content string) {
	t.Helper()
	write(t, filepath.Join(dir, filepath.FromSlash(name)), content)
}

func appendTo(t *testing.T, dir, name, line string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	edit(t, dir, name, string(data)+line+"\n")
}

func readBox(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(data)
}

func declareChange(t *testing.T, box, summary, why string) string {
	t.Helper()
	sha, err := New(t.TempDir()).Declare(ctx, Declaration{Dir: box, Workspace: "w", Summary: summary, Why: why})
	require.NoError(t, err)
	return sha
}

func declareRevert(t *testing.T, box, sha string) {
	t.Helper()
	origin := strings.TrimSpace(boxGit(t, box, "config", "remote.origin.url"))
	_, err := New(filepath.Dir(origin)).Declare(ctx, Declaration{Dir: box, Workspace: "w", Summary: "back to " + sha, Reverts: sha})
	require.NoError(t, err)
}

func boxGit(t *testing.T, box string, args ...string) string {
	t.Helper()
	out, err := sandboxRunner(box)(ctx, args...)
	require.NoError(t, err)
	return out
}

func forge(t *testing.T, box, summary string, trailers ...string) {
	t.Helper()
	args := []string{"commit", "-q", "--no-verify", "--allow-empty", "-m", summary}
	if len(trailers) > 0 {
		args = append(args, "-m", strings.Join(trailers, "\n"))
	}
	boxGit(t, box, args...)
}

func kinds(changes []Change) []string {
	out := make([]string, 0, len(changes))
	for _, c := range changes {
		out = append(out, c.Kind)
	}
	return out
}

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(data)
}
