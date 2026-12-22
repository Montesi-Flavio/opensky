package agenthost

import "context"

func (s *Supervisor) ListHarnesses(ctx context.Context) ([]HarnessSummary, error) {
	client, err := s.Ensure(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListHarnesses(ctx)
}

func (s *Supervisor) DetectHarnesses(ctx context.Context, harness string) ([]HarnessDetection, error) {
	client, err := s.Ensure(ctx)
	if err != nil {
		return nil, err
	}
	return client.DetectHarnesses(ctx, harness)
}

func (s *Supervisor) CreateOrAttach(ctx context.Context, params CreateOrAttachParams) (CreateOrAttachPayload, error) {
	client, err := s.Ensure(ctx)
	if err != nil {
		return CreateOrAttachPayload{}, err
	}
	return client.CreateOrAttach(ctx, params)
}

func (s *Supervisor) Kill(ctx context.Context, sessionID, incarnationID string) (KillPayload, error) {
	client, err := s.Ensure(ctx)
	if err != nil {
		return KillPayload{}, err
	}
	return client.Kill(ctx, sessionID, incarnationID)
}

func (s *Supervisor) SessionSnapshot(ctx context.Context, sessionID string) (SessionSnapshotPayload, error) {
	client, err := s.Ensure(ctx)
	if err != nil {
		return SessionSnapshotPayload{}, err
	}
	return client.SessionSnapshot(ctx, sessionID)
}

// Shutdown asks the host to stop cleanly. It is used for explicit cleanup;
// normal sidecar shutdown only closes the client so live detached sessions can
// survive an app restart.
func (s *Supervisor) Shutdown(ctx context.Context) error {
	client, err := s.Ensure(ctx)
	if err != nil {
		return err
	}
	return client.Shutdown(ctx)
}

// ShutdownIfIdle asks the currently connected host to shut down if it has no
// live sessions. It never starts a host just to stop it.
func (s *Supervisor) ShutdownIfIdle(ctx context.Context) (ShutdownIfIdlePayload, error) {
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client == nil || client.Closed() {
		return ShutdownIfIdlePayload{}, nil
	}
	return client.ShutdownIfIdle(ctx)
}
