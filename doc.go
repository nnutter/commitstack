// Package commitstack tracks commit stacks on a feature branch.
//
// A stack is an original commit plus any attached autosquash feedback
// commits (fixup!, reword!, amend!). Stack detection walks the linear
// history in a commit range. The default range starts at the merge base of
// HEAD and the branch's upstream; a caller can select an explicit
// "<base>..<head>" range instead. Detection groups feedback commits onto
// their target, and fingerprints both the patch and the effective
// commit message so rewrites that keep content can be matched across
// revisions. A feedback commit names its target the way git rebase
// --autosquash does: by exact subject, abbreviated commit hash, or subject
// prefix, against the nearest earlier commit.
//
// A feedback commit that matches nothing, or that names a stack other than
// the newest one, cannot attach because a stack stays contiguous in the
// history. The snapshot lists those commits in Snapshot.Orphans with the
// reason and the resolved target, so callers can tell them apart from new
// work.
//
// Callers that persist branch state, approvals, or validation results own
// their own storage; commitstack only answers which stacks exist and what
// content they carry.
package commitstack
