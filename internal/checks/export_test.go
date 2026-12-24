package checks

// SetSweepLimit lets a test reach the limit with a few runs.
func (s *Service) SetSweepLimit(n int) { s.limit = n }
