#!/usr/bin/env bash
# Probe for docs/2027-01-01-no-trust-analysis.md (section 3).
# Runs a HEAD-built diffmill against a throwaway repository with an isolated $HOME,
# so the real trust store and Git configuration are never touched.
#
#   go build -o /tmp/diffmill-probe ./cmd/diffmill && bash docs/2027-01-01-no-trust-analysis-probe.sh
#
# No agent or project command is ever started: every scenario stops at configuration
# or trust validation, except the interactive "diffmill trust" confirmations.
set -u
BIN=${BIN:-/tmp/diffmill-probe}
[ -x "$BIN" ] || { echo "build first: go build -o $BIN ./cmd/diffmill" >&2; exit 2; }
PTY=$(mktemp /tmp/dm-pty.XXXXXX)
cat > "$PTY" <<'PY'
import os, pty, sys, time, select
pid, fd = pty.fork()
if pid == 0:
    os.environ["TERM"] = "dumb"; os.execvp(sys.argv[1], sys.argv[1:])
out = b""; time.sleep(1.5); os.write(fd, b"y\n")
while True:
    r, _, _ = select.select([fd], [], [], 6)
    if not r: break
    try: data = os.read(fd, 4096)
    except OSError: break
    if not data: break
    out += data
_, status = os.waitpid(pid, 0)
keys = [l for l in out.decode(errors="replace").splitlines() if l.startswith(("trust:", "state:", "error_code:"))]
print("   " + " | ".join(keys) if keys else "   (no summary line)")
PY

T=$(mktemp -d /tmp/dm-probe.XXXXXX)
export HOME="$T/home"; mkdir -p "$HOME" XDG_CONFIG_HOME="$HOME/.config"
export GIT_CONFIG_GLOBAL="$HOME/.gitconfig" GIT_AUTHOR_NAME=probe GIT_AUTHOR_EMAIL=p@x GIT_COMMITTER_NAME=probe GIT_COMMITTER_EMAIL=p@x
R="$T/repo"; mkdir -p "$R"; cd "$R"; git init -q; echo a > a.txt; git add .; git commit -q -m init
cat > diffmill.yaml <<'YAML'
version: 1
agents:
  planner: {engine: pi, model: openai-codex/gpt-6.3-astra}
  developer: {engine: pi, model: openai-codex/gpt-5.6-luna}
  reviewer: {engine: pi, model: zai-coding-cn/glm-5.3-flash}
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [git, diff, --check]
      - agent: reviewer
YAML
git add diffmill.yaml; git commit -q -m cfg

show(){ /usr/bin/python3 -c 'import json,sys; d=json.load(sys.stdin); print("   ok=%s error_code=%s%s%s" % (d.get("ok"), d.get("error_code","-"), ("  next="+d["next_action"][:95]) if d.get("next_action") else "", ("  worktree="+d["worktree_path"]) if d.get("worktree_path") else ""))'; }
ttytrust(){ /usr/bin/python3 "$PTY" "$BIN" trust; }
WORKTREE=""

echo "### 1. preflight --json, never trusted";                     $BIN preflight --json | show
echo "### 2. run --isolated --json (non-interactive)";            WORKTREE=$($BIN run feature "do nothing" --isolated --json | tee /dev/stderr | /usr/bin/python3 -c 'import json,sys; print(json.load(sys.stdin).get("worktree_path",""))' 2>/dev/null | tail -1); echo
echo "### 3. run --json (non-interactive, no isolation)";         $BIN run feature "do nothing" --json | show
echo "### 4. 'echo y | diffmill trust --json' (piped consent)";   printf 'y\n' | $BIN trust --json | show
echo "### 5. human on a TTY: diffmill trust";                     ttytrust
echo "### 6. preflight --json after trust";                       $BIN preflight --json | show
echo "### 7. comment-only change to diffmill.yaml + commit";      echo "# just a comment" >> diffmill.yaml; git commit -qam comment
echo "### 8. preflight --json after comment-only change";         $BIN preflight --json | show
echo "### 9. re-trust on TTY, then unrelated new commit";         ttytrust; echo b > b.txt; git add .; git commit -q -m unrelated
echo "### 10. preflight --json after unrelated commit (no processors)"; $BIN preflight --json | show
echo "### 11. add a processor to the check, commit";              sed -i '' 's/run: \[git, diff, --check\]/run: [git, diff, --check]\
        processor: [cat]/' diffmill.yaml; git commit -qam processor
echo "### 12. preflight --json (processor config, new tree)";     $BIN preflight --json | show
echo "### 13. trust on TTY, then unrelated commit c.txt";         ttytrust; echo c > c.txt; git add .; git commit -q -m unrelated2
echo "### 14. preflight --json after unrelated commit (processors)"; $BIN preflight --json | show
echo "### 15. trust again, then second worktree of the same repo"; ttytrust; git worktree add -q "$T/wt2" HEAD 2>/dev/null; (cd "$T/wt2" && echo "   (in wt2)" && $BIN preflight --json | show)
echo "### trust record:"; cat "$HOME/Library/Application Support/diffmill/trust/"*.json 2>/dev/null || cat "$HOME/.config/diffmill/trust/"*.json 2>/dev/null

# Remove only what this probe created.
[ -n "$WORKTREE" ] && git -C "$R" worktree remove --force "$WORKTREE" 2>/dev/null; [ -n "$WORKTREE" ] && rm -rf "$(dirname "$WORKTREE")"
rm -rf "$T" "$PTY"
