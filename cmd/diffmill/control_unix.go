//go:build unix

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/engine"
)

const controlLimit = 256

func canonicalWorkspace(workdir string) string {
	root, err := (gitadapter.Workspace{}).Root(context.Background(), workdir)
	if err == nil {
		return root
	}
	root, _ = filepath.Abs(workdir)
	return root
}

func controlPath(workdir string, id engine.RunID) (string, error) {
	// Unix socket paths are limited to 103 bytes on Darwin. HOME and TMPDIR
	// can both exceed that. Never follow or chmod a pre-existing shared path.
	d := fmt.Sprintf("/tmp/diffmill-control-%d", os.Geteuid())
	if err := os.Mkdir(d, 0700); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err := os.Lstat(d)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return "", fmt.Errorf("unsafe control directory")
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return "", fmt.Errorf("unexpected control directory owner")
	}
	h := sha256.Sum256([]byte(canonicalWorkspace(workdir) + "\x00" + string(id)))
	return filepath.Join(d, hex.EncodeToString(h[:])[:32]+".sock"), nil
}

func listenControl(workdir string, id engine.RunID, cancel func()) (func(), error) {
	p, err := controlPath(workdir, id)
	if err != nil {
		return nil, err
	}
	_ = os.Remove(p)
	ln, err := net.Listen("unix", p)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(p, 0600)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, e := ln.Accept()
			if e != nil {
				select {
				case <-stop:
					return
				default:
					continue
				}
			}
			go controlConnection(conn, id, cancel)
		}
	}()
	return func() {
		select {
		case <-stop:
		default:
			close(stop)
		}
		_ = ln.Close()
		<-done
		_ = os.Remove(p)
	}, nil
}

func controlConnection(c net.Conn, id engine.RunID, cancel func()) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(io.LimitReader(c, controlLimit+1)).ReadString('\n')
	if err == nil && len(line) <= controlLimit && strings.TrimSuffix(line, "\n") == "STOP "+string(id) {
		cancel()
		_, _ = fmt.Fprintln(c, "ACK")
		return
	}
	_, _ = fmt.Fprintln(c, "REJECT")
}

func requestStop(workdir string, id engine.RunID) error {
	p, err := controlPath(workdir, id)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", p, 2*time.Second)
	if err != nil {
		return fmt.Errorf("run is not active")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := fmt.Fprintf(conn, "STOP %s\n", id); err != nil {
		return err
	}
	line, err := bufio.NewReader(io.LimitReader(conn, controlLimit+1)).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ACK" {
		return fmt.Errorf("stop rejected")
	}
	return nil
}
