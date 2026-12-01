// Package models contains data models.
package models

// Transaction records an app-initiated Nano block. The Nano node is the source
// of truth for block details such as the sender, recipient, amount, and
// confirmation state; those values can be derived from the block hash.
type Transaction struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Hash   string `json:"hash"`
}
