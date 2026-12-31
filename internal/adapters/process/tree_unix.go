//go:build darwin || linux

package process

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const treePollInterval = 20 * time.Millisecond

type processIdentity struct {
	pid   int
	ppid  int
	pgid  int
	sid   int
	start string
}

type processTree struct {
	leader       int
	pgid         int
	mu           sync.Mutex
	known        map[int]processIdentity
	err          error
	stop         chan struct{}
	done         chan struct{}
	once         sync.Once
	leaderExited bool
	grace        time.Duration
}

func validateProcessTreeSupport() error { return nil }

func configureProcessTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func newProcessTree(pid int, grace time.Duration) (*processTree, error) {
	rows, err := processTable()
	if err != nil {
		return nil, fmt.Errorf("observe process tree: %w", err)
	}
	leader, ok := rows[pid]
	if !ok {
		return nil, fmt.Errorf("observe process tree: process %d disappeared", pid)
	}
	if grace <= 0 {
		grace = DefaultGracePeriod
	}
	t := &processTree{leader: pid, pgid: leader.pgid, grace: grace, known: map[int]processIdentity{pid: leader}, stop: make(chan struct{}), done: make(chan struct{})}
	go t.observe()
	return t, nil
}

func (t *processTree) observe() {
	defer close(t.done)
	for {
		select {
		case <-t.stop:
			return
		case <-time.After(treePollInterval):
		}
		rows, err := processTable()
		if err != nil {
			t.mu.Lock()
			if t.err == nil {
				t.err = err
			}
			t.mu.Unlock()
			_ = t.stopProcesses(true)
			return
		}
		leaderAlive := false
		t.mu.Lock()
		for pid, identity := range rows {
			if pid == t.leader && sameProcess(identity, t.known[pid]) {
				leaderAlive = true
			}
			if t.belongs(identity, rows) {
				t.known[pid] = identity
			}
		}
		t.mu.Unlock()
		// A leader that exits must not leave a child holding inherited pipes open.
		// Stop is deliberately done after observation has begun, so early exits
		// retain any descendants already discovered by the poller.
		if !leaderAlive {
			t.mu.Lock()
			t.leaderExited = true
			t.mu.Unlock()
			_ = t.stopDescendants()
			return
		}
	}
}

func (t *processTree) belongs(p processIdentity, rows map[int]processIdentity) bool {
	for _, parent := range t.known {
		if p.ppid == parent.pid || p.pgid == parent.pgid && p.pgid != 0 {
			return true
		}
		// A setsid child has a new session. Once it is observed, retain the
		// session identity even after it is reparented to init/launchd.
		if parent.sid != 0 && p.sid == parent.sid && parent.sid != t.known[t.leader].sid {
			return true
		}
	}
	return false
}

func (t *processTree) stopDescendants() error { return t.signalKnown(false, true) }

func (t *processTree) stopProcesses(waitGrace bool) error { return t.signalKnown(true, waitGrace) }

func (t *processTree) signalKnown(includeGroup, waitGrace bool) error {
	var stopErr error
	t.mu.Lock()
	if includeGroup && !t.leaderExited && t.pgid > 0 {
		if err := signalGroup(t.pgid, syscall.SIGTERM); err != nil {
			stopErr = err
		}
	}
	for _, p := range t.knownSnapshot() {
		if p.pid == t.leader && t.leaderExited {
			continue
		}
		if err := signalProcess(p, syscall.SIGTERM); err != nil && stopErr == nil {
			stopErr = err
		}
	}
	t.mu.Unlock()
	if waitGrace {
		deadline := time.Now().Add(t.grace)
		for t.hasTargets(includeGroup) {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			time.Sleep(min(remaining, treePollInterval))
		}
	}
	t.mu.Lock()
	if includeGroup && !t.leaderExited && t.pgid > 0 {
		if err := signalGroup(t.pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) && stopErr == nil {
			stopErr = err
		}
	}
	for _, p := range t.knownSnapshot() {
		if p.pid == t.leader && t.leaderExited {
			continue
		}
		if err := signalProcess(p, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) && stopErr == nil {
			stopErr = err
		}
	}
	t.mu.Unlock()
	return stopErr
}

// Only ESRCH proves absence. A detached child may outlive the original group.
func (t *processTree) hasTargets(includeGroup bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if includeGroup && !t.leaderExited && t.pgid > 0 && !errors.Is(syscall.Kill(-t.pgid, 0), syscall.ESRCH) {
		return true
	}
	for pid := range t.known {
		if pid == t.leader && t.leaderExited {
			continue
		}
		if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
	}
	return false
}

func (t *processTree) knownSnapshot() []processIdentity {
	out := make([]processIdentity, 0, len(t.known))
	for _, p := range t.known {
		out = append(out, p)
	}
	return out
}

func (t *processTree) stopProcessesOnce() error {
	var err error
	t.once.Do(func() {
		close(t.stop)
		<-t.done
		// Normal short-lived commands leave no process group. Do not spend
		// a full termination grace period on every successful invocation.
		if !t.hasTargets(true) {
			return
		}
		err = t.stopProcesses(true)
	})
	return err
}

func (t *processTree) observationError() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return fmt.Errorf("observe process tree: %w", t.err)
	}
	return nil
}

func sameProcess(a, b processIdentity) bool {
	if b.pid == 0 || a.pid != b.pid {
		return false
	}
	if a.start != "" && b.start != "" {
		return a.start == b.start
	}
	return a.ppid == b.ppid && a.pgid == b.pgid && a.sid == b.sid
}

func signalGroup(pgid int, signal syscall.Signal) error {
	if err := syscall.Kill(-pgid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("signal process group %d: %w", pgid, err)
	}
	return nil
}

func signalProcess(p processIdentity, signal syscall.Signal) error {
	rows, err := processTable()
	if err != nil {
		return err
	}
	current, ok := rows[p.pid]
	if !ok || !sameProcess(current, p) {
		return nil
	}
	if err := syscall.Kill(p.pid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("signal process %d: %w", p.pid, err)
	}
	return nil
}

func processTable() (map[int]processIdentity, error) {
	cmd := exec.Command("ps", "-axo", "pid=,ppid=,pgid=,sess=,lstart=")
	output, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	rows := make(map[int]processIdentity)
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		pid, e1 := strconv.Atoi(fields[0])
		ppid, e2 := strconv.Atoi(fields[1])
		pgid, e3 := strconv.Atoi(fields[2])
		sid, e4 := strconv.Atoi(fields[3])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			continue
		}
		rows[pid] = processIdentity{pid: pid, ppid: ppid, pgid: pgid, sid: sid, start: strings.Join(fields[4:], " ")}
	}
	return rows, nil
}
