package services

import (
	"context"
	"fmt"
)

func (s *WalletEnrollment) AutoClaimPreference(ctx context.Context, userID int64) (bool, error) {
	var enabled bool
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT auto_claim FROM wallet_preferences WHERE user_id = ?), 0)`, userID).Scan(&enabled)
	if err != nil {
		return false, fmt.Errorf("read auto-claim preference: %w", err)
	}
	return enabled, nil
}

func (s *WalletEnrollment) SetAutoClaimPreference(ctx context.Context, userID int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO wallet_preferences (user_id, auto_claim) VALUES (?, ?)
		ON CONFLICT (user_id) DO UPDATE SET auto_claim = excluded.auto_claim`, userID, enabled)
	if err != nil {
		return fmt.Errorf("save auto-claim preference: %w", err)
	}
	return nil
}
