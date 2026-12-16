package gitstatus

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// Status represents the git status of a file.
type Status string

const (
	StatusNone      Status = ""
	StatusModified  Status = "modified"  // changed in working tree
	StatusStaged    Status = "staged"    // staged for commit
	StatusUntracked Status = "untracked" // not tracked by git
	StatusAdded     Status = "added"     // new file staged
	StatusDeleted   Status = "deleted"   // deleted
	StatusConflict  Status = "conflict"  // merge conflict
)

// FileStatuses maps relative file paths to their git status. Paths are kept as
// git reports them, separated by slashes on every platform.
type FileStatuses map[string]Status

// Base identifies the commit a review is compared against.
// The zero value compares against the working tree's HEAD.
type Base struct {
	Rev    string // revision as given by the user, empty when comparing against HEAD
	Commit string // commit the diffs are taken from, empty when comparing against HEAD
}

// rev returns the revision to hand to git diff.
func (b Base) rev() string {
	if b.Commit == "" {
		return "HEAD"
	}
	return b.Commit
}

// ResolveBase determines the commit to compare a review against for a
// user-supplied revision such as a branch name, tag or commit ID. The merge
// base of that revision and HEAD is used, so commits made on the base branch
// after branching off are not reported as changes. Falls back to the revision
// itself when the two have no common ancestor. Returns an error if the
// directory is no git repository or the revision is unknown to it.
func ResolveBase(dir, rev string) (Base, error) {
	cmd := exec.Command("git", "rev-parse", "--git-dir")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return Base{}, fmt.Errorf("%s is not a git repository", dir)
	}

	cmd = exec.Command("git", "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return Base{}, fmt.Errorf("unknown revision %q", rev)
	}
	commit := strings.TrimSpace(string(out))

	cmd = exec.Command("git", "merge-base", commit, "HEAD")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		if mb := strings.TrimSpace(string(out)); mb != "" {
			commit = mb
		}
	}

	return Base{Rev: rev, Commit: commit}, nil
}

// Get returns the git status for all files in the given directory. With a base
// commit set, files are reported by how they differ from that commit instead of
// from HEAD. Returns nil if the directory is not a git repository.
func Get(dir string, base Base) FileStatuses {
	if base.Commit != "" {
		return statusesSince(dir, base)
	}

	// Get porcelain status. -z emits NUL-separated, unquoted paths, so names with
	// spaces or non-ASCII characters match the paths reported by the file tree.
	// Untracked files are listed individually because the file tree shows them
	// individually too; a collapsed directory entry would match none of them.
	// A directory that is no git repository fails here, which is the answer a
	// separate check would have given.
	cmd := exec.Command("git", "status", "--porcelain", "-z", "-uall")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	// Porcelain paths are relative to the repository root, which may lie above dir
	prefix, err := repoPrefix(dir)
	if err != nil {
		return nil
	}

	result := make(FileStatuses)
	entries := strings.Split(string(out), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}

		x := entry[0] // index (staging area) status
		y := entry[1] // working tree status

		// Renames and copies are followed by an entry holding the old path
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++
		}

		path, ok := strings.CutPrefix(entry[3:], prefix)
		if !ok {
			continue // outside of dir
		}

		status := classifyStatus(x, y)
		if status != StatusNone {
			result[path] = status
		}
	}

	return result
}

// repoPrefix returns the path of dir relative to the root of its repository,
// with a trailing slash. It is empty when dir is the root itself.
func repoPrefix(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-prefix")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// statusesSince reports how the working tree differs from the base commit,
// covering both committed and uncommitted changes. Untracked files are listed
// as well since they are part of what is under review.
func statusesSince(dir string, base Base) FileStatuses {
	result := make(FileStatuses)

	// core.quotepath=false keeps non-ASCII paths (e.g. umlauts) unquoted so they
	// match the paths reported by the file tree. --relative reports them relative
	// to dir, which may be a subdirectory of the repository.
	cmd := exec.Command("git", "-c", "core.quotepath=false", "diff", "--name-status", "--relative", base.Commit)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) < 2 || fields[0] == "" {
			continue
		}
		// Renames and copies report both the old and the new path
		path := fields[len(fields)-1]
		status := classifyDiffStatus(fields[0][0])
		if status != StatusNone {
			result[path] = status
		}
	}

	cmd = exec.Command("git", "-c", "core.quotepath=false", "ls-files", "--others", "--exclude-standard")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(out))
		for scanner.Scan() {
			if path := scanner.Text(); path != "" {
				result[path] = StatusUntracked
			}
		}
	}

	return result
}

// classifyDiffStatus maps a git diff --name-status letter to a Status.
func classifyDiffStatus(code byte) Status {
	switch code {
	case 'A':
		return StatusAdded
	case 'D':
		return StatusDeleted
	case 'M', 'R', 'C', 'T':
		return StatusModified
	}
	return StatusNone
}

func classifyStatus(x, y byte) Status {
	// Untracked
	if x == '?' && y == '?' {
		return StatusUntracked
	}
	// Conflicts
	if x == 'U' || y == 'U' || (x == 'A' && y == 'A') || (x == 'D' && y == 'D') {
		return StatusConflict
	}
	// Staged changes take priority display
	if x == 'A' {
		return StatusAdded
	}
	if x == 'D' {
		return StatusDeleted
	}
	if x == 'M' || x == 'R' || x == 'C' {
		// If also modified in working tree, show as modified (more urgent)
		if y == 'M' || y == 'D' {
			return StatusModified
		}
		return StatusStaged
	}
	// Working tree changes
	if y == 'M' {
		return StatusModified
	}
	if y == 'D' {
		return StatusDeleted
	}
	return StatusNone
}
