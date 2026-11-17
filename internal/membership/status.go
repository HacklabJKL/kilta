package membership

// Status is derived from membership intervals and never stored.
type Status string

const (
	Active    Status = "active"
	Paused    Status = "paused"
	Unpaid    Status = "unpaid"
	Former    Status = "former"
	Applicant Status = "applicant"
)

// StatusOf: an open interval means active, no intervals means not a member
// yet, otherwise it is why the latest interval ended.
func StatusOf(intervals []Interval) Status {
	if len(intervals) == 0 {
		return Applicant
	}
	latest := intervals[0]
	for _, iv := range intervals {
		if iv.EndedOn == nil {
			return Active
		}
		if iv.StartedOn > latest.StartedOn {
			latest = iv
		}
	}
	switch latest.Reason {
	case "unpaid":
		return Unpaid
	case "resigned":
		return Former
	default:
		return Paused
	}
}
