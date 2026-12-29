package domain

import "errors"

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
	return r.Validate() == nil
}

// Validate checks the semantic agreement between a verdict and its findings.
// It intentionally operates on domain values, independent of any wire format.
func (r Review) Validate() error {
	switch r.Verdict {
	case Approve:
		if len(r.Findings) != 0 {
			return errors.New("approve requires no findings")
		}
	case RequestChanges:
		if len(r.Findings) == 0 {
			return errors.New("request-changes requires findings")
		}
	default:
		return errors.New("unknown verdict")
	}
	return nil
}
