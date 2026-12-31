package domain

type State string

const (
	Accepted             State = "accepted"
	AcceptedWithBaseline State = "accepted_with_baseline"
	Rejected             State = "rejected"
	Failed               State = "failed"
	Unverified           State = "unverified"
	Interrupted          State = "interrupted"
)
