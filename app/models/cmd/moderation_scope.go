package cmd

// SetModerationScope replaces the whole tag scope of one collaborator.
// An empty TagIDs slice clears the scope, turning the user back into a
// tenant-wide moderator. Only administrators may dispatch this command.
type SetModerationScope struct {
	UserID int
	TagIDs []int
}
