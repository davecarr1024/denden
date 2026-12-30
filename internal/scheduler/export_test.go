package scheduler

// KeepAtMost lowers the limit of what is kept, before anything is read.
func (s *Service) KeepAtMost(bytes int) { s.kept.limit = bytes }

// KeptBytes is how many bytes of records are kept.
func (s *Service) KeptBytes() int {
	s.kept.mu.Lock()
	defer s.kept.mu.Unlock()
	return s.kept.size
}
