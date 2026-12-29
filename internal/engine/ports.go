package engine

import "context"

type Planner interface {
	Plan(context.Context, PlanRequest) (PlanResult, error)
}
type Developer interface {
	Develop(context.Context, DeveloperRequest) (DeveloperResult, error)
}
type Reviewer interface {
	Review(context.Context, ReviewRequest) (ReviewResult, error)
}
type Checker interface {
	Check(context.Context, CheckRequest) ([]CheckResult, error)
}
type Workspace interface {
	Baseline(context.Context, string) (Baseline, error)
	Verify(context.Context, string, Baseline) error
	Snapshot(context.Context, string, Baseline) (Snapshot, error)
	Diff(context.Context, string, Baseline) (string, error)
	Unchanged(context.Context, string, Baseline) (bool, error)
}
type Dependencies struct {
	Planner   Planner
	Developer Developer
	Reviewer  Reviewer
	Checker   Checker
	Workspace Workspace
}
