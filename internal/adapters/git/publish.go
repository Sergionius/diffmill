package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Sergionius/diffmill/internal/engine"
)

// Publisher pins the upstream before any agent runs. Never fall back to origin,
// push.default, or an implicit branch on a detached worktree.
type Publisher struct{ root, branch, remote, ref, url string }

func NewPublisher(ctx context.Context, root string, push bool) (*Publisher, error) {
	p := &Publisher{root: root}
	if !push {
		return p, nil
	}
	branch, err := currentBranch(ctx, root)
	if err != nil || branch == "" {
		return nil, errors.New("auto_push requires a branch with a configured upstream")
	}
	out, _, err := command(ctx, root, nil, "for-each-ref", "--format=%(upstream:remotename)%00%(upstream:remoteref)", "refs/heads/"+branch)
	remote, ref, ok := strings.Cut(strings.TrimSuffix(out, "\n"), "\x00")
	if err != nil || !ok || remote == "" || remote == "." || strings.HasPrefix(remote, "-") || !strings.HasPrefix(ref, "refs/heads/") || strings.ContainsAny(ref, "\x00\n") {
		return nil, errors.New("auto_push requires a branch with a configured upstream")
	}
	urls, _, err := command(ctx, root, nil, "remote", "get-url", "--push", "--all", remote)
	url := strings.TrimSuffix(urls, "\n")
	if err != nil || url == "" || strings.ContainsAny(url, "\r\n") {
		return nil, errors.New("auto_push requires a single push URL")
	}
	p.branch, p.remote, p.ref, p.url = branch, remote, ref, url
	return p, nil
}

func (p *Publisher) PushEnabled() bool { return p.remote != "" }

func (p *Publisher) Commit(ctx context.Context, b engine.Baseline, s engine.Snapshot, paths []string, id engine.RunID) (string, error) {
	w := Workspace{}
	if b.Root != p.root || s.ID == b.Index || len(paths) == 0 || (p.PushEnabled() && b.Branch != p.branch) {
		return "", errors.New("unexpected baseline")
	}
	if err := w.Verify(ctx, p.root, b); err != nil {
		return "", err
	}
	actual, err := w.Snapshot(ctx, p.root, b)
	if err != nil || actual != s {
		return "", errors.New("workspace changed before commit")
	}
	// Build the reviewed tree in Git's index lock. A vetoing hook or failed
	// commit leaves the user's index intact; never stage the mutable worktree.
	raw, _, err := command(ctx, p.root, nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	index := filepath.Join(strings.TrimSuffix(raw, "\n"), "index")
	lock := index + ".lock"
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	locked := true
	defer func() {
		if locked {
			_ = os.Remove(lock)
		}
	}()
	if err := f.Close(); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + lock, "GIT_TERMINAL_PROMPT=0"}
	if _, _, err := command(ctx, p.root, env, "read-tree", s.ID); err != nil {
		return "", err
	}
	// write-tree would try to take index.lock again. Compare the original
	// index read-only while the lock protects it from another Git writer.
	if _, _, err := command(ctx, p.root, nil, "diff-index", "--quiet", "--cached", b.Index, "--"); err != nil {
		return "", err
	}
	base, _, err := command(ctx, p.root, nil, "rev-parse", "--verify", "HEAD")
	current, branchErr := currentBranch(ctx, p.root)
	if err != nil || branchErr != nil || current != b.Branch || strings.TrimSpace(base) != b.Head {
		return "", errors.New("HEAD changed before commit")
	}
	if err := operationInProgress(ctx, p.root); err != nil {
		return "", err
	}
	subject := "diffmill: update " + filepath.Base(paths[0])
	if len(paths) == 2 {
		subject += " and " + filepath.Base(paths[1])
	} else if len(paths) > 2 {
		subject += fmt.Sprintf(" and %d more files", len(paths)-1)
	}
	subject = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '-'
		}
		return r
	}, subject)
	if _, _, err := command(ctx, p.root, env, "commit", "-m", subject, "-m", "Diffmill-Run: "+string(id)); err != nil {
		return "", err
	}
	// A hook can edit the index. Do not push an unreviewed tree, unexpected
	// parent, or a commit made on a different branch.
	head, _, err := command(ctx, p.root, env, "log", "-1", "--no-show-signature", "--format=%H %T %P")
	fields := strings.Fields(head)
	if err != nil || len(fields) != 3 || fields[1] != s.ID || fields[2] != b.Head {
		return "", errors.New("unexpected committed tree")
	}
	tree, _, err := command(ctx, p.root, env, "write-tree")
	if err != nil || strings.TrimSpace(tree) != s.ID {
		return "", errors.New("commit hook changed index")
	}
	branch, err := currentBranch(ctx, p.root)
	if err != nil || branch != b.Branch {
		return "", errors.New("branch changed")
	}
	if err := os.Rename(lock, index); err != nil {
		return "", err
	}
	locked = false
	return fields[0], nil
}

func (p *Publisher) Push(ctx context.Context, sha string) error {
	current, err := NewPublisher(ctx, p.root, true)
	if err != nil || !p.PushEnabled() || *current != *p {
		return errors.New("upstream changed")
	}
	head, _, err := command(ctx, p.root, nil, "rev-parse", "--verify", "HEAD")
	if err != nil || strings.TrimSpace(head) != sha {
		return errors.New("HEAD changed")
	}
	_, _, err = command(ctx, p.root, []string{"GIT_TERMINAL_PROMPT=0"}, "push", "--no-follow-tags", "--recurse-submodules=no", "--", p.remote, sha+":"+p.ref)
	return err
}
