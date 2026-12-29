package domain

type Verdict string

const (
	Approve        Verdict = "approve"
	RequestChanges Verdict = "request-changes"
)

type Review struct {
	Verdict  Verdict
	Findings []string
}

func (r Review) Valid() bool {
	if r.Verdict == Approve {
		return len(r.Findings) == 0
	}
	if r.Verdict == RequestChanges {
		return len(r.Findings) > 0
	}
	return false
}
