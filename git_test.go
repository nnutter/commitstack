package commitstack

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nnutter/gittest"
	"github.com/stretchr/testify/require"
)

// Repository resolves Git through the process PATH. Fix that once, before any
// tests start; fixture commands and child environments are isolated separately.
func TestMain(m *testing.M) {
	path := environmentValue(gittest.WithEnviron(), "PATH")
	if path != os.Getenv("PATH") {
		if err := os.Setenv("PATH", path); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return gitTestEnv(t, dir, "", args...)
}

func gitTestEnv(t *testing.T, dir, override string, args ...string) string {
	t.Helper()
	cmd := gittest.Command(t, dir, args...)
	if override != "" {
		cmd.Env = append(cmd.Env, override)
	}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

func testRepo(t *testing.T, initArgs ...string) Repository {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	gitTest(t, dir, append([]string{"init", "-b", "main"}, initArgs...)...)
	gitTest(t, dir, "config", "user.name", "Test")
	gitTest(t, dir, "config", "user.email", "test@example.com")
	gitTest(t, dir, "commit", "--allow-empty", "-m", "Base")
	gitTest(t, dir, "checkout", "-b", "feature")
	gitTest(t, dir, "branch", "--set-upstream-to=main")
	return Repository{Dir: dir, Environment: append(gittest.WithEnviron(), "HOME="+dir, "XDG_DATA_HOME=")}
}

func emptyCommit(t *testing.T, r Repository, subject string) string {
	t.Helper()
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", subject)
	return gitTest(t, r.Dir, "rev-parse", "HEAD")
}

func requireSnapshotCommits(t *testing.T, r Repository, want ...[]string) {
	t.Helper()
	requireStackCommits(t, want, snapshot(t, r).Stacks)
}

func snapshot(t *testing.T, r Repository) Snapshot {
	t.Helper()
	view, err := r.Snapshot(t.Context())
	require.NoError(t, err)
	return view
}

func TestBranchViewAcceptsNonlinearHistory(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	gitTest(t, r.Dir, "branch", "side")
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Feature")
	gitTest(t, r.Dir, "switch", "side")
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Side")
	gitTest(t, r.Dir, "switch", "feature")
	gitTest(t, r.Dir, "merge", "--no-ff", "-m", "Merge side", "side")

	view, repo, err := r.BranchView(t.Context())
	require.NoError(t, err)
	require.Equal(t, "feature", view.Branch)
	require.Equal(t, "refs/heads/main", view.Target)
	require.Equal(t, r.Dir, repo)
}

func TestSnapshot(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	id := "I" + strings.Repeat("a", 40)
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Add feature\n\nChange-Id: "+id)
	first := gitTest(t, r.Dir, "rev-parse", "HEAD")
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "fixup! Add feature")
	tip := gitTest(t, r.Dir, "rev-parse", "HEAD")
	view, err := r.Snapshot(t.Context())
	require.NoError(t, err)
	require.Equal(t, "refs/heads/main", view.Target)
	require.Len(t, view.Stacks, 1)
	require.Equal(t, []string{first, tip}, view.Stacks[0].Commits)
	require.Equal(t, first+"-"+tip, view.Stacks[0].Key)
	require.Equal(t, id, view.Stacks[0].ChangeID)

	gitTest(t, r.Dir, "reset", "--hard", first)
	gitTest(t, r.Dir, "commit", "--amend", "--allow-empty", "-m", "Rewrite feature\n\nChange-Id: "+id)
	changed, err := r.Snapshot(t.Context())
	require.NoError(t, err)
	require.Equal(t, id, changed.Stacks[0].ChangeID)
	require.NotEqual(t, view.Stacks[0].Commits, changed.Stacks[0].Commits)
}

func TestSnapshotGroupsNativeFixupsTargetingStackTip(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Feature")
	commits := []string{gitTest(t, r.Dir, "rev-parse", "HEAD")}
	for _, kind := range []string{"", "amend:", "reword:"} {
		gitTestEnv(t, r.Dir, "GIT_EDITOR=true", "commit", "--allow-empty", "--fixup="+kind+commits[len(commits)-1])
		commits = append(commits, gitTest(t, r.Dir, "rev-parse", "HEAD"))
	}
	view, err := r.Snapshot(t.Context())
	require.NoError(t, err)
	require.Len(t, view.Stacks, 1)
	require.Equal(t, commits, view.Stacks[0].Commits)
	require.Equal(t, commits[0]+"-"+commits[len(commits)-1], view.Stacks[0].Key)
}

func TestSnapshotAttachesNestedFixupToNearestTarget(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Feature")
	first := gitTest(t, r.Dir, "rev-parse", "HEAD")
	gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "fixup! fixup! Feature")
	tip := gitTest(t, r.Dir, "rev-parse", "HEAD")
	view, err := r.Snapshot(t.Context())
	require.NoError(t, err)
	require.Len(t, view.Stacks, 1)
	require.Equal(t, []string{first, tip}, view.Stacks[0].Commits)
}

func TestSnapshotResolvesAutosquashTargets(t *testing.T) {
	t.Parallel()
	t.Run("hash abbreviation", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "Feature")
		fixup := emptyCommit(t, r, "fixup! "+first[:7])
		requireSnapshotCommits(t, r, []string{first, fixup})
	})
	t.Run("short hash", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "Feature")
		fixup := emptyCommit(t, r, "fixup! "+first[:3])
		requireSnapshotCommits(t, r, []string{first}, []string{fixup})
	})
	t.Run("title prefix", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "Add feature")
		fixup := emptyCommit(t, r, "fixup! Add")
		requireSnapshotCommits(t, r, []string{first, fixup})
	})
	t.Run("exact subject before prefix", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "Add one")
		exact := emptyCommit(t, r, "Add")
		fixup := emptyCommit(t, r, "fixup! Add")
		requireSnapshotCommits(t, r, []string{first}, []string{exact, fixup})
	})
	t.Run("oldest prefix", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "Add one")
		second := emptyCommit(t, r, "Add two")
		fixup := emptyCommit(t, r, "fixup! Add")
		requireSnapshotCommits(t, r, []string{first}, []string{second}, []string{fixup})
	})
	t.Run("oldest duplicate subject", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "One")
		second := emptyCommit(t, r, "Two")
		third := emptyCommit(t, r, "One")
		fixup := emptyCommit(t, r, "fixup! One")
		requireSnapshotCommits(t, r, []string{first}, []string{second}, []string{third}, []string{fixup})
	})
	t.Run("hash of earlier stack", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		first := emptyCommit(t, r, "One")
		second := emptyCommit(t, r, "Two")
		fixup := emptyCommit(t, r, "fixup! "+first[:7])
		requireSnapshotCommits(t, r, []string{first}, []string{second}, []string{fixup})
	})
}

func TestSnapshotReportsUnattachedFeedback(t *testing.T) {
	t.Parallel()
	t.Run("missing target", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		emptyCommit(t, r, "Feature")
		tip := emptyCommit(t, r, "fixup! Nope")
		require.Equal(t, []Orphan{{
			Commit: tip, Subject: "fixup! Nope", Specifier: "Nope", Reason: OrphanTargetMissing,
		}}, snapshot(t, r).Orphans)
	})
	t.Run("forward reference", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		tip := emptyCommit(t, r, "fixup! Later")
		emptyCommit(t, r, "Later")
		require.Equal(t, []Orphan{{
			Commit: tip, Subject: "fixup! Later", Specifier: "Later", Reason: OrphanTargetMissing,
		}}, snapshot(t, r).Orphans)
	})
	t.Run("out of order", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		target := emptyCommit(t, r, "Feature")
		emptyCommit(t, r, "Other")
		tip := emptyCommit(t, r, "fixup! Feature")
		require.Equal(t, []Orphan{{
			Commit: tip, Subject: "fixup! Feature", Specifier: "Feature", Target: target, Reason: OrphanTargetOutOfOrder,
		}}, snapshot(t, r).Orphans)
	})
	t.Run("oldest duplicate subject", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		target := emptyCommit(t, r, "One")
		emptyCommit(t, r, "Two")
		emptyCommit(t, r, "One")
		tip := emptyCommit(t, r, "fixup! One")
		require.Equal(t, []Orphan{{
			Commit: tip, Subject: "fixup! One", Specifier: "One", Target: target, Reason: OrphanTargetOutOfOrder,
		}}, snapshot(t, r).Orphans)
	})
	t.Run("oldest title prefix", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		target := emptyCommit(t, r, "Add one")
		emptyCommit(t, r, "Add two")
		tip := emptyCommit(t, r, "fixup! Add")
		require.Equal(t, []Orphan{{
			Commit: tip, Subject: "fixup! Add", Specifier: "Add", Target: target, Reason: OrphanTargetOutOfOrder,
		}}, snapshot(t, r).Orphans)
	})
	t.Run("stripped exact subject before prefix", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		target := emptyCommit(t, r, "One")
		unrelated := emptyCommit(t, r, "fixup! One extra")
		tip := emptyCommit(t, r, "fixup! fixup! One")
		require.Equal(t, []Orphan{
			{Commit: unrelated, Subject: "fixup! One extra", Specifier: "One extra", Reason: OrphanTargetMissing},
			{Commit: tip, Subject: "fixup! fixup! One", Specifier: "fixup! One", Target: target, Reason: OrphanTargetOutOfOrder},
		}, snapshot(t, r).Orphans)
	})
	t.Run("hash of earlier stack", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		target := emptyCommit(t, r, "One")
		emptyCommit(t, r, "Two")
		tip := emptyCommit(t, r, "fixup! "+target[:7])
		require.Equal(t, []Orphan{{
			Commit: tip, Subject: "fixup! " + target[:7], Specifier: target[:7], Target: target, Reason: OrphanTargetOutOfOrder,
		}}, snapshot(t, r).Orphans)
	})
	t.Run("attached feedback", func(t *testing.T) {
		t.Parallel()
		r := testRepo(t)
		emptyCommit(t, r, "Feature")
		emptyCommit(t, r, "fixup! Feature")
		require.Empty(t, snapshot(t, r).Orphans)
	})
}

func TestSnapshotTreatsOrphanFeedbackAsNormalCommit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		subjects     []string
		want         []string
		firstCommits int
	}{
		{"non-adjacent fixup", []string{"One", "Two", "fixup! One"}, []string{"One", "Two", "fixup! One"}, 1},
		{"non-adjacent amend", []string{"One", "Two", "amend! One"}, []string{"One", "Two", "amend! One"}, 1},
		{"non-adjacent reword", []string{"One", "Two", "reword! One"}, []string{"One", "Two", "reword! One"}, 1},
		{"ambiguous subject", []string{"One", "One", "fixup! One"}, []string{"One", "One", "fixup! One"}, 1},
		{"missing target", []string{"One", "fixup! fixup! Nope"}, []string{"One", "fixup! fixup! Nope"}, 1},
		{"forward reference", []string{"One", "fixup! Two", "Three"}, []string{"One", "fixup! Two", "Three"}, 1},
		{"non-adjacent nested fixup", []string{"One", "fixup! One", "Two", "fixup! fixup! One"}, []string{"One", "Two", "fixup! fixup! One"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := testRepo(t)
			for _, s := range tc.subjects {
				gitTest(t, r.Dir, "commit", "--allow-empty", "-m", s)
			}
			view, err := r.Snapshot(t.Context())
			require.NoError(t, err)
			require.Len(t, view.Stacks, len(tc.want))
			for i, subject := range tc.want {
				require.Equal(t, subject, view.Stacks[i].Subject)
				count := 1
				if i == 0 {
					count = tc.firstCommits
				}
				require.Len(t, view.Stacks[i].Commits, count)
			}
		})
	}
}

func TestSnapshotRejectsUnsafeHistory(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		setup   func(*testing.T, Repository) Repository
		target  error
		message string
	}{
		{"outside repo", func(t *testing.T, r Repository) Repository {
			r.Dir = t.TempDir()
			return r
		}, ErrNotRepository, "not inside a Git repository"},
		{"no upstream", func(t *testing.T, r Repository) Repository {
			gitTest(t, r.Dir, "branch", "--unset-upstream")
			return r
		}, nil, "requires a configured Git upstream"},
		{"detached", func(t *testing.T, r Repository) Repository {
			gitTest(t, r.Dir, "checkout", "--detach")
			return r
		}, ErrDetachedHEAD, "not detached HEAD"},
		{"duplicate change id", func(t *testing.T, r Repository) Repository {
			for i := range 2 {
				gitTest(t, r.Dir, "commit", "--allow-empty", "-m", fmt.Sprintf("Feature %d\n\nChange-Id: I%s", i, strings.Repeat("b", 40)))
			}
			return r
		}, nil, "duplicate Change-Id"},
		{"multiple trailers", func(t *testing.T, r Repository) Repository {
			gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Feature\n\nChange-Id: I"+strings.Repeat("a", 40)+"\nChange-Id: I"+strings.Repeat("b", 40))
			return r
		}, nil, "one valid Change-Id"},
		{"merge", func(t *testing.T, r Repository) Repository {
			gitTest(t, r.Dir, "checkout", "-b", "other")
			gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Other")
			gitTest(t, r.Dir, "checkout", "feature")
			gitTest(t, r.Dir, "commit", "--allow-empty", "-m", "Feature")
			gitTest(t, r.Dir, "merge", "--no-ff", "other", "-m", "Merge")
			return r
		}, ErrNonLinearHistory, "linear history"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.setup(t, testRepo(t))
			_, err := r.Snapshot(t.Context())
			require.ErrorContains(t, err, tc.message)
			if tc.target != nil {
				require.ErrorIs(t, err, tc.target)
			}
		})
	}
}
