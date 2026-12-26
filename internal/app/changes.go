package app

import "context"

// WithDiscChanges makes the service read the disc again each time changes
// receives a value, for example when a disc is inserted or the tray opens.
func WithDiscChanges(changes <-chan struct{}) Option {
	return func(s *Service) { s.changes = changes }
}

func (s *Service) changeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.changes:
			s.refresh()
		}
	}
}
