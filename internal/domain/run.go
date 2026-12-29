package domain

type State string

const (
	Accepted    State = "accepted"
	Rejected    State = "rejected"
	Failed      State = "failed"
	Unverified  State = "unverified"
	Interrupted State = "interrupted"
)
