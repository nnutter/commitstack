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

// Build history outside the measured operation. Fast-import keeps the fixture
// cost small enough to include large ranges in routine benchmark runs.
func benchmarkRepository(b *testing.B, commits int, fixups bool) Repository {
	b.Helper()
	dir, err := filepath.EvalSymlinks(b.TempDir())
	require.NoError(b, err)
	run := func(input string, args ...string) {
		b.Helper()
		cmd := gittest.Command(b, dir, args...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		require.NoError(b, err, "git %v: %s", args, out)
	}
	run("", "init", "-b", "main")
	var stream strings.Builder
	stream.WriteString("commit refs/heads/main\ncommitter Benchmark <bench@example.com> 1000000000 +0000\ndata 4\nBase\n\n")
	for i := range commits {
		subject := fmt.Sprintf("Feature %d", i)
		if fixups {
			if i%2 == 1 {
				subject = fmt.Sprintf("fixup! Feature %d", i-1)
			}
		}
		message := fmt.Sprintf("%s\n\nChange-Id: I%040x\n", subject, i)
		fmt.Fprintf(&stream, "commit refs/heads/feature\ncommitter Benchmark <bench@example.com> 1000000000 +0000\ndata %d\n%s", len(message), message)
		if i == 0 {
			stream.WriteString("from refs/heads/main\n")
		}
		fmt.Fprintf(&stream, "M 100644 inline file-%d\ndata 8\ncontent\n\n", i)
	}
	run(stream.String(), "fast-import", "--quiet")
	run("", "symbolic-ref", "HEAD", "refs/heads/feature")
	run("", "branch", "--set-upstream-to=main")
	return Repository{Dir: dir, Environment: gittest.WithEnviron()}
}

func benchmarkCacheModes(b *testing.B, r Repository, operation func() error) {
	b.Helper()
	for _, mode := range []string{"cold", "warm"} {
		b.Run(mode, func(b *testing.B) {
			_, err := r.Snapshot(b.Context())
			require.NoError(b, err)
			cacheDir, err := patchCacheDir(b.Context(), r)
			require.NoError(b, err)
			b.ReportAllocs()
			for b.Loop() {
				if mode == "cold" {
					b.StopTimer()
					require.NoError(b, os.RemoveAll(cacheDir))
					b.StartTimer()
				}
				require.NoError(b, operation())
			}
		})
	}
}

func BenchmarkSnapshot(b *testing.B) {
	for _, commits := range []int{10, 100, 1000} {
		b.Run(fmt.Sprintf("commits=%d", commits), func(b *testing.B) {
			r := benchmarkRepository(b, commits, false)
			benchmarkCacheModes(b, r, func() error {
				_, err := r.Snapshot(b.Context())
				return err
			})
		})
	}
}
