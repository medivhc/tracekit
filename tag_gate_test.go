package tracekit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// gitForTagTest runs git in dir with a deterministic identity and signing off,
// so the tag-gate tests do not depend on the developer's global git config.
func gitForTagTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{
		"-c", "commit.gpgsign=false",
		"-c", "tag.gpgSign=false",
	}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=tag-gate",
		"GIT_AUTHOR_EMAIL=tag-gate@example.com",
		"GIT_COMMITTER_NAME=tag-gate",
		"GIT_COMMITTER_EMAIL=tag-gate@example.com",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func newTagTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitForTagTest(t, dir, "init", "-q")
	if err := os.MkdirAll(filepath.Join(dir, "sdk"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sdk", "VERSION"), []byte("0.5.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitForTagTest(t, dir, "add", ".")
	gitForTagTest(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func runVerifyTag(t *testing.T, repo string, tag string) (string, error) {
	t.Helper()
	script := filepath.Join(repoRoot(t), "scripts", "verify-tag.sh")
	var cmd *exec.Cmd
	if tag == "" {
		cmd = exec.Command("bash", script)
	} else {
		cmd = exec.Command("bash", script, tag)
	}
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "TRACEKIT_TAG_REPO="+repo)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func skipWithoutShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("scripts/verify-tag.sh requires bash")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
}

func TestVerifyTagAcceptsAnnotatedTag(t *testing.T) {
	skipWithoutShell(t)
	repo := newTagTestRepo(t)
	gitForTagTest(t, repo, "tag", "-a", "v0.5.0", "-m", "tracekit v0.5.0")

	out, err := runVerifyTag(t, repo, "")
	if err != nil {
		t.Fatalf("verify-tag.sh rejected an annotated tag: %v\n%s", err, out)
	}
	if !strings.Contains(out, "annotated at") {
		t.Fatalf("verify-tag.sh output = %q, want annotated confirmation", out)
	}
}

func TestVerifyTagRejectsLightweightTag(t *testing.T) {
	skipWithoutShell(t)
	repo := newTagTestRepo(t)
	gitForTagTest(t, repo, "tag", "v0.5.0")

	out, err := runVerifyTag(t, repo, "")
	if err == nil {
		t.Fatalf("verify-tag.sh accepted a lightweight tag:\n%s", out)
	}
	if !strings.Contains(out, "not an annotated tag") {
		t.Fatalf("verify-tag.sh output = %q, want lightweight-tag error", out)
	}
}

func TestVerifyTagRejectsMissingTag(t *testing.T) {
	skipWithoutShell(t)
	repo := newTagTestRepo(t)

	out, err := runVerifyTag(t, repo, "")
	if err == nil {
		t.Fatalf("verify-tag.sh accepted a missing tag:\n%s", out)
	}
	if !strings.Contains(out, "does not exist") {
		t.Fatalf("verify-tag.sh output = %q, want missing-tag error", out)
	}
}

func TestVerifyTagRejectsVersionMismatch(t *testing.T) {
	skipWithoutShell(t)
	repo := newTagTestRepo(t)
	gitForTagTest(t, repo, "tag", "-a", "v0.5.1", "-m", "tracekit v0.5.1")

	out, err := runVerifyTag(t, repo, "v0.5.1")
	if err == nil {
		t.Fatalf("verify-tag.sh accepted a tag that does not match sdk/VERSION:\n%s", out)
	}
	if !strings.Contains(out, "does not match sdk/VERSION") {
		t.Fatalf("verify-tag.sh output = %q, want version-mismatch error", out)
	}
}

func TestVerifyTagRejectsNonAncestorCommit(t *testing.T) {
	skipWithoutShell(t)
	repo := newTagTestRepo(t)

	gitForTagTest(t, repo, "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(repo, "side.txt"), []byte("side\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitForTagTest(t, repo, "add", ".")
	gitForTagTest(t, repo, "commit", "-q", "-m", "side")
	gitForTagTest(t, repo, "tag", "-a", "v0.5.0", "-m", "tracekit v0.5.0")
	gitForTagTest(t, repo, "checkout", "-q", "--detach", "HEAD~1")

	out, err := runVerifyTag(t, repo, "")
	if err == nil {
		t.Fatalf("verify-tag.sh accepted a tag outside HEAD's history:\n%s", out)
	}
	if !strings.Contains(out, "not an ancestor of HEAD") {
		t.Fatalf("verify-tag.sh output = %q, want non-ancestor error", out)
	}
}
