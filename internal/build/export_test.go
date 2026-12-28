package build

// SetCommit does what the linker does, and returns how to undo it.
func SetCommit(to string) (undo func()) {
	before := commit
	commit = to
	return func() { commit = before }
}
