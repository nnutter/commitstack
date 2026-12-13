package commitstack

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapshotRangeSelectsExplicitRange(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	base := gitTest(t, r.Dir, "rev-parse", "HEAD")
	first := emptyCommit(t, r, "First")
	fixup := emptyCommit(t, r, "fixup! First")
	second := emptyCommit(t, r, "Second")

	view, err := r.SnapshotRange(t.Context(), "main..HEAD")
	require.NoError(t, err)
	require.Equal(t, "main", view.Target)
	require.Equal(t, base, view.Base)
	require.Equal(t, second, view.Head)
	requireStackCommits(t, [][]string{{first, fixup}, {second}}, view.Stacks)

	view, err = r.SnapshotRange(t.Context(), "main..HEAD~1")
	require.NoError(t, err)
	require.Equal(t, fixup, view.Head)
	requireStackCommits(t, [][]string{{first, fixup}}, view.Stacks)
}

func TestSnapshotRangeDoesNotRequireUpstream(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	gitTest(t, r.Dir, "branch", "--unset-upstream")
	tip := emptyCommit(t, r, "Feature")
	_, err := r.Snapshot(t.Context())
	require.ErrorContains(t, err, "requires a configured Git upstream")

	view, err := r.SnapshotRange(t.Context(), "main..HEAD")
	require.NoError(t, err)
	require.Equal(t, "main", view.Target)
	require.Equal(t, tip, view.Head)
	require.Len(t, view.Stacks, 1)
	require.Equal(t, []string{tip}, view.Stacks[0].Commits)
}

func TestSnapshotRangeAllowsDetachedHEAD(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	first := emptyCommit(t, r, "First")
	fixup := emptyCommit(t, r, "fixup! First")
	gitTest(t, r.Dir, "checkout", "--detach")

	_, err := r.Snapshot(t.Context())
	require.ErrorIs(t, err, ErrDetachedHEAD)

	checkout, err := r.CheckoutView(t.Context())
	require.NoError(t, err)
	require.Equal(t, r.Dir, checkout.Repo)
	require.Empty(t, checkout.Branch)

	view, err := r.SnapshotRange(t.Context(), "main..HEAD")
	require.NoError(t, err)
	require.Empty(t, view.Branch)
	require.Equal(t, "main", view.Target)
	require.Equal(t, fixup, view.Head)
	requireStackCommits(t, [][]string{{first, fixup}}, view.Stacks)
}

func TestSnapshotRangeRejectsInvalidRanges(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	emptyCommit(t, r, "Feature")
	cases := []struct{ name, revision, wantError string }{
		{"missing separator", "main", "<base>..<head>"},
		{"missing base", "..HEAD", "<base>..<head>"},
		{"missing head", "main..", "<base>..<head>"},
		{"symmetric difference", "main...HEAD", "<base>..<head>"},
		{"extra separator", "main..HEAD..HEAD", "<base>..<head>"},
		{"missing base ref", "missing..HEAD", "rev-parse"},
		{"missing head ref", "main..missing", "rev-parse"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.SnapshotRange(t.Context(), tc.revision)
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestSnapshotRangeRejectsNonAncestorBase(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	gitTest(t, r.Dir, "branch", "side")
	emptyCommit(t, r, "Feature")
	gitTest(t, r.Dir, "switch", "side")
	emptyCommit(t, r, "Side")
	gitTest(t, r.Dir, "switch", "feature")

	_, err := r.SnapshotRange(t.Context(), "side..HEAD")
	require.ErrorContains(t, err, "ancestor")
}

func TestSnapshotRangeRejectsMergeHistory(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	gitTest(t, r.Dir, "branch", "side")
	emptyCommit(t, r, "Feature")
	gitTest(t, r.Dir, "switch", "side")
	emptyCommit(t, r, "Side")
	gitTest(t, r.Dir, "switch", "feature")
	gitTest(t, r.Dir, "merge", "--no-ff", "-m", "Merge side", "side")

	_, err := r.SnapshotRange(t.Context(), "main..HEAD")
	require.ErrorContains(t, err, "linear")
}

func TestSnapshotRangeAcceptsEmptyRange(t *testing.T) {
	t.Parallel()
	r := testRepo(t)
	base := gitTest(t, r.Dir, "rev-parse", "main")
	view, err := r.SnapshotRange(t.Context(), "main..main")
	require.NoError(t, err)
	require.Equal(t, base, view.Base)
	require.Equal(t, base, view.Head)
	require.Empty(t, view.Stacks)
	require.Empty(t, view.Orphans)
}
