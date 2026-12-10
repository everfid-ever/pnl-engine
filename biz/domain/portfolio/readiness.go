package portfolio

import "context"

type IReadinessRepository interface{ Check(context.Context) error }

func (s *PortfolioDomain) Ready(ctx context.Context) error {
	storage, ok := s.storage.(IReadinessRepository)
	if !ok {
		return problem("UNAVAILABLE", "READINESS_UNSUPPORTED", "", "")
	}
	if err := storage.Check(ctx); err != nil {
		return classify(err)
	}
	accounts, err := s.ListAccounts(ctx)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		if _, err := s.snapshot(ctx, a.ID); err != nil {
			return err
		}
	}
	return ctx.Err()
}
