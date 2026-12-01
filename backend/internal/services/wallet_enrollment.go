package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/wyrdcoin/backend/internal/blockchain"
	apperrors "github.com/wyrdcoin/backend/internal/errors"
)

const enrollmentTTL = 5 * time.Minute

// WalletEnrollment persists public account IDs and opaque encrypted backups.
type WalletEnrollment struct {
	db *sql.DB
}

func NewWalletEnrollment(db *sql.DB) *WalletEnrollment { return &WalletEnrollment{db: db} }

type EncryptedWalletKey struct {
	Version    int    `json:"version"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type EnrollmentStatus struct {
	AccountID    string              `json:"account_id"`
	EncryptedKey *EncryptedWalletKey `json:"encrypted_key,omitempty"`
}

type EnrollmentChallenge struct {
	Challenge string    `json:"challenge"`
	ExpiresAt time.Time `json:"expires_at"`
}

type EnrollmentRequest struct {
	AccountID    string             `json:"account_id"`
	Challenge    string             `json:"challenge"`
	Proof        string             `json:"proof"`
	EncryptedKey EncryptedWalletKey `json:"encrypted_key"`
}

func (s *WalletEnrollment) Status(ctx context.Context, userID int64) (EnrollmentStatus, error) {
	var status EnrollmentStatus
	var backup sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT u.nano_account, b.encrypted_key
		FROM users u LEFT JOIN wallet_key_backups b ON b.user_id = u.id AND b.account_id = u.nano_account
		WHERE u.id = ?`, userID).Scan(&status.AccountID, &backup)
	if err != nil {
		return EnrollmentStatus{}, fmt.Errorf("read enrollment: %w", err)
	}
	if backup.Valid {
		status.EncryptedKey = new(EncryptedWalletKey)
		if err := json.Unmarshal([]byte(backup.String), status.EncryptedKey); err != nil {
			return EnrollmentStatus{}, fmt.Errorf("decode stored wallet key backup: %w", err)
		}
	}
	return status, nil
}

func (s *WalletEnrollment) Issue(ctx context.Context, userID int64) (EnrollmentChallenge, error) {
	challenge := make([]byte, 32)
	if _, err := rand.Read(challenge); err != nil {
		return EnrollmentChallenge{}, fmt.Errorf("generate enrollment challenge: %w", err)
	}
	expiry := time.Now().UTC().Add(enrollmentTTL).Truncate(time.Second)
	result, err := s.db.ExecContext(ctx, `INSERT INTO wallet_enrollment_challenges (user_id, challenge, expires_at)
		SELECT id, ?, ? FROM users WHERE id = ? AND nano_account = ''
		ON CONFLICT (user_id) DO UPDATE SET challenge = excluded.challenge, expires_at = excluded.expires_at`, challenge, expiry.Unix(), userID)
	if err = checkEnrollmentWrite(result, err, "account is already assigned"); err != nil {
		return EnrollmentChallenge{}, err
	}
	return EnrollmentChallenge{Challenge: base64.StdEncoding.EncodeToString(challenge), ExpiresAt: expiry}, nil
}

func (s *WalletEnrollment) Complete(ctx context.Context, userID int64, request EnrollmentRequest) error {
	challenge, proof := enrollmentBytes(request.Challenge, 32), enrollmentBytes(request.Proof, 64)
	backup := request.EncryptedKey
	if backup.Version != 1 || enrollmentBytes(backup.Salt, 16) == nil ||
		enrollmentBytes(backup.Nonce, 12) == nil || enrollmentBytes(backup.Ciphertext, 48) == nil {
		return apperrors.New("invalid encrypted wallet key", http.StatusBadRequest)
	}
	if !blockchain.VerifyEnrollmentProof(request.AccountID, challenge, proof) {
		return apperrors.New("invalid enrollment proof", http.StatusBadRequest)
	}
	encoded, err := json.Marshal(backup)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The first statement is a write, so concurrent completions serialize.
	// If any subsequent write fails, the challenge consumption is rolled back.
	result, err := tx.ExecContext(ctx, `DELETE FROM wallet_enrollment_challenges
		WHERE user_id = ? AND challenge = ? AND expires_at > unixepoch()`, userID, challenge)
	if err = checkEnrollmentWrite(result, err, "enrollment challenge is no longer active"); err != nil {
		return err
	}
	// Compare payloads to include existing assignments using the legacy prefix.
	result, err = tx.ExecContext(ctx, `UPDATE users SET nano_account = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND nano_account = '' AND NOT EXISTS (
			SELECT 1 FROM users WHERE lower(substr(trim(nano_account), instr(trim(nano_account), '_') + 1)) = substr(?, 6)
		)`, request.AccountID, userID, request.AccountID)
	if err = checkEnrollmentWrite(result, err, "account is already assigned"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO wallet_key_backups (user_id, account_id, encrypted_key) VALUES (?, ?, ?)`,
		userID, request.AccountID, string(encoded)); err != nil {
		return fmt.Errorf("store encrypted wallet key: %w", err)
	}
	return tx.Commit()
}

func enrollmentBytes(value string, size int) []byte {
	if len(value) != base64.StdEncoding.EncodedLen(size) {
		return nil
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(decoded) != size || base64.StdEncoding.EncodeToString(decoded) != value {
		return nil
	}
	return decoded
}

func checkEnrollmentWrite(result sql.Result, err error, conflict string) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return apperrors.New(conflict, http.StatusConflict)
	}
	if n != 1 {
		return errors.New("unexpected enrollment write result")
	}
	return nil
}
