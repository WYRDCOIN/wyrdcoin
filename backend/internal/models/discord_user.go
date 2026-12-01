package models

import "time"

// DiscordUser represents a Discord profile and its associated application session.
type DiscordUser struct {
	DiscordID    string    `json:"discord_id"`
	Username     string    `json:"username"`

	Verified     bool      `json:"verified"`
	CreatedAt    time.Time `json:"created_at"`
	SessionToken string    `json:"-"`
	TokenExpiry  time.Time `json:"-"`
}
