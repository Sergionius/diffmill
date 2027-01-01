package storage

import (
	"context"
	"errors"
	"io"
	"os"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/engine"
	"golang.org/x/sys/unix"
)

var errPlanUnavailable = errors.New("saved plan missing, unsafe or invalid")

// ReadRepositoryPlan resolves the current checkout without preparing storage.
func ReadRepositoryPlan(ctx context.Context, workdir string, id engine.RunID) (engine.PlanArtifact, error) {
	root, err := (gitadapter.Workspace{}).Root(ctx, workdir)
	if err != nil {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	return ReadPlan(root, id)
}

// ReadPlan opens only the selected artifact, without preparing storage or
// opening the run database. Each lookup is relative to a pinned directory.
func ReadPlan(repo string, id engine.RunID) (engine.PlanArtifact, error) {
	if !id.Valid() || id == "." || id == ".." {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	layout, err := NewLayout(repo)
	if err != nil {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	const flags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	dir, err := unix.Open(layout.Root, flags|unix.O_DIRECTORY, 0)
	if err != nil {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	defer unix.Close(dir)
	for _, name := range []string{DiffmillDirName, RunsDirName, string(id)} {
		dir, err = unix.Openat(dir, name, flags|unix.O_DIRECTORY, 0)
		if err != nil {
			return engine.PlanArtifact{}, errPlanUnavailable
		}
		defer unix.Close(dir)
		var st unix.Stat_t
		if unix.Fstat(dir, &st) != nil || st.Uid != uint32(os.Getuid()) || st.Mode&07777 != 0700 {
			return engine.PlanArtifact{}, errPlanUnavailable
		}
	}
	// Nonblocking open avoids waiting on a FIFO substituted for the file.
	fd, err := unix.Openat(dir, "plan.json", flags|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	file := os.NewFile(uintptr(fd), "plan.json")
	defer file.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Uid != uint32(os.Getuid()) || st.Mode != unix.S_IFREG|0600 || st.Nlink != 1 {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	const maxPlanBytes = 16 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxPlanBytes+1))
	if err != nil || len(data) > maxPlanBytes {
		return engine.PlanArtifact{}, errPlanUnavailable
	}
	return engine.DecodePlanArtifact(data, layout.Root)
}
