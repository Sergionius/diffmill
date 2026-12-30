package engine

import (
	"context"

	"github.com/Sergionius/diffmill/internal/domain"
)

// Resume continues a durable run through the same sequential engine. The
// persistence adapter supplies the immutable checkpoint; no saved command or
// provider path is executed by this entry point.
func Resume(ctx context.Context, req RunRequest, deps Dependencies) Result {
	if !req.RunID.Valid() {
		return Result{State: domain.Failed, Reason: "invalid run ID"}
	}
	return Run(ctx, req, deps)
}
