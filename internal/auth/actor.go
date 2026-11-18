package auth

// Actor names the viewer in a member's change log: their name and the
// provider's subject, which stays the same if they change their name.
func (v *Viewer) Actor() string {
	switch {
	case v == nil:
		return "unknown"
	case v.Subject == "":
		return v.Name
	case v.Name == "":
		return v.Subject
	}
	return v.Name + " (" + v.Subject + ")"
}
