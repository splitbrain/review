package gitstatus

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// initRepo creates a git repository with one committed file.
func initRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v failed: %v: %s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")

	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")

	return root
}

// TestGet_UntrackedInNewDirectory verifies that files in a directory git does
// not know about yet are reported individually, the way the file tree lists
// them.
func TestGet_UntrackedInNewDirectory(t *testing.T) {
	root := initRepo(t)

	if err := os.MkdirAll(filepath.Join(root, "newdir", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"newdir/a.go", "newdir/sub/b.go"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	statuses := Get(root, Base{})
	if statuses == nil {
		t.Fatal("expected a status map")
	}
	for _, rel := range []string{"newdir/a.go", "newdir/sub/b.go"} {
		if got := statuses[rel]; got != StatusUntracked {
			t.Errorf("expected %q to be untracked, got %q (map: %v)", rel, got, statuses)
		}
	}
}

// TestGet_WorkingTreeStates covers the ordinary statuses of tracked files.
func TestGet_WorkingTreeStates(t *testing.T) {
	root := initRepo(t)

	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	statuses := Get(root, Base{})
	if got := statuses["tracked.txt"]; got != StatusModified {
		t.Errorf("expected tracked.txt to be modified, got %q", got)
	}
}

// TestGet_SinceBaseInSubdirectory verifies that tracked and untracked files
// below the root are reported with slash-separated paths when comparing against
// a base commit.
func TestGet_SinceBaseInSubdirectory(t *testing.T) {
	root := initRepo(t)
	base, err := ResolveBase(root, "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"sub/deep/added.go", "sub/deep/untracked.go"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "add", "sub/deep/added.go")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add failed: %v: %s", err, out)
	}

	statuses := Get(root, base)
	for rel, want := range map[string]Status{
		"sub/deep/added.go":     StatusAdded,
		"sub/deep/untracked.go": StatusUntracked,
	} {
		if got := statuses[rel]; got != want {
			t.Errorf("expected %q to be %q, got %q (map: %v)", rel, want, got, statuses)
		}
	}
}

// TestGet_FromSubdirectory verifies that a review started below the repository
// root reports paths relative to the reviewed directory and leaves out changes
// made elsewhere in the repository.
func TestGet_FromSubdirectory(t *testing.T) {
	root := initRepo(t)
	dir := filepath.Join(root, "sub")
	if err := os.MkdirAll(filepath.Join(dir, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "deep", "f.go"), "x\n")
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "add sub"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v: %s", args, err, out)
		}
	}
	base, err := ResolveBase(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	write(filepath.Join(root, "tracked.txt"), "changed\n")
	write(filepath.Join(dir, "deep", "f.go"), "changed\n")
	write(filepath.Join(dir, "new.go"), "x\n")

	want := FileStatuses{"deep/f.go": StatusModified, "new.go": StatusUntracked}
	for name, b := range map[string]Base{"HEAD": {}, "base": base} {
		if got := Get(dir, b); !maps.Equal(got, want) {
			t.Errorf("%s: expected %v, got %v", name, want, got)
		}
	}
}

// TestGet_PathsWithSpaces verifies that paths containing spaces are reported
// verbatim, for renamed files under their new name only, and also when the
// reviewed directory itself has a space in its path.
func TestGet_PathsWithSpaces(t *testing.T) {
	root := initRepo(t)
	dir := filepath.Join(root, "my dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ä new.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "mv", "tracked.txt", "my dir/moved file.txt")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git mv failed: %v: %s", err, out)
	}

	for reviewed, want := range map[string]FileStatuses{
		root: {"my dir/moved file.txt": StatusStaged, "my dir/ä new.go": StatusUntracked},
		dir:  {"moved file.txt": StatusStaged, "ä new.go": StatusUntracked},
	} {
		if got := Get(reviewed, Base{}); !maps.Equal(got, want) {
			t.Errorf("%s: expected %v, got %v", reviewed, want, got)
		}
	}
}
