// Package models contains data models.
package models

import "time"

// User represents a WYRDCOIN user linked to a Discord account.
type User struct {
	ID          int64  `json:"id"`
	DiscordID   string `json:"discord_id"`
	Email       string `json:"email"`
	NanoAccount string `json:"nano_account"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
