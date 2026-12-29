package domain

type Policy struct{ MaxFixes int }

func DefaultPolicy() Policy           { return Policy{MaxFixes: 2} }
func (p Policy) CanFix(used int) bool { return used < p.MaxFixes }
