package selection

import "sync"

type Store struct {
	mu      sync.Mutex
	tracker Tracker
}

func NewStore(tracker Tracker) *Store { return &Store{tracker: tracker} }

func (s *Store) Update(change func(Tracker) Tracker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tracker = change(s.tracker)
}

func (s *Store) Tracker() Tracker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tracker
}
