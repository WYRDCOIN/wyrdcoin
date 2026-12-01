// Package repositories contains database repositories for persisted models.
package repositories

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wyrdcoin/backend/internal/models"
)

// TransactionRepository provides persistence operations for transactions.
type TransactionRepository struct {
	db *sql.DB
}

// NewTransactionRepository creates a transaction repository backed by database.
func NewTransactionRepository(database *sql.DB) (*TransactionRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("database is required")
	}
	return &TransactionRepository{db: database}, nil
}

// GetTransactionsByUser returns a user's transactions ordered by ID ascending.
func (r *TransactionRepository) GetTransactionsByUser(ctx context.Context, userID int64) ([]models.Transaction, error) {
	if err := r.validate(); err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, fmt.Errorf("user ID must be positive")
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT id, user_id, hash FROM transactions WHERE user_id = ? ORDER BY id ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("get transactions for user: %w", err)
	}
	defer rows.Close()

	transactions := make([]models.Transaction, 0)
	for rows.Next() {
		var transaction models.Transaction
		if err := rows.Scan(&transaction.ID, &transaction.UserID, &transaction.Hash); err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}
		transactions = append(transactions, transaction)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions: %w", err)
	}
	return transactions, nil
}

// GetTransactionByID returns the transaction with the given ID, or sql.ErrNoRows if absent.
func (r *TransactionRepository) GetTransactionByID(ctx context.Context, id int64) (models.Transaction, error) {
	if err := r.validate(); err != nil {
		return models.Transaction{}, err
	}
	if id <= 0 {
		return models.Transaction{}, fmt.Errorf("transaction ID must be positive")
	}

	return scanTransaction(r.db.QueryRowContext(ctx, `
		SELECT id, user_id, hash FROM transactions WHERE id = ?`, id))
}

// CreateTransaction inserts a transaction and populates its generated ID.
func (r *TransactionRepository) CreateTransaction(ctx context.Context, transaction *models.Transaction) error {
	if err := r.validate(); err != nil {
		return err
	}
	if transaction == nil {
		return fmt.Errorf("transaction is required")
	}
	if transaction.UserID <= 0 {
		return fmt.Errorf("user ID must be positive")
	}
	hash := strings.TrimSpace(transaction.Hash)
	if hash == "" {
		return fmt.Errorf("transaction hash is required")
	}

	result, err := r.db.ExecContext(ctx, `INSERT INTO transactions (user_id, hash) VALUES (?, ?)`, transaction.UserID, hash)
	if err != nil {
		return fmt.Errorf("create transaction: %w", err)
	}
	transaction.ID, err = result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get created transaction ID: %w", err)
	}
	transaction.Hash = hash
	return nil
}

// GetTransactionByHash returns the transaction with the given hash, or sql.ErrNoRows if absent.
func (r *TransactionRepository) GetTransactionByHash(ctx context.Context, hash string) (models.Transaction, error) {
	if err := r.validate(); err != nil {
		return models.Transaction{}, err
	}
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return models.Transaction{}, fmt.Errorf("transaction hash is required")
	}

	return scanTransaction(r.db.QueryRowContext(ctx, `
		SELECT id, user_id, hash FROM transactions WHERE hash = ?`, hash))
}

func (r *TransactionRepository) validate() error {
	if r == nil || r.db == nil {
		return fmt.Errorf("transaction repository is not initialized")
	}
	return nil
}

func scanTransaction(row *sql.Row) (models.Transaction, error) {
	var transaction models.Transaction
	if err := row.Scan(&transaction.ID, &transaction.UserID, &transaction.Hash); err != nil {
		return models.Transaction{}, err
	}
	return transaction, nil
}
