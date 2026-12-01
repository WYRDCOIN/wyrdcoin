package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestUserJSONRoundTrip(t *testing.T) {
	createdAt := time.Date(2025, time.January, 2, 3, 4, 5, 0, time.UTC)
	updatedAt := createdAt.Add(time.Hour)
	want := User{
		ID:          42,
		DiscordID:   "discord-123",
		Email:       "user@example.com",
		NanoAccount: "nano_1useraccount",
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}

	var got User
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal user: %v", err)
	}
	if got != want {
		t.Errorf("user round trip mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestDiscordUserJSONRoundTrip(t *testing.T) {
	createdAt := time.Date(2025, time.April, 5, 6, 7, 8, 0, time.UTC)
	want := DiscordUser{
		DiscordID:    "discord-456",
		Username:     "wyrd",

		Verified:     true,
		CreatedAt:    createdAt,
		SessionToken: "sensitive-session-token",
		TokenExpiry:  createdAt.Add(time.Hour),
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal Discord user: %v", err)
	}
	if strings.Contains(string(data), want.SessionToken) {
		t.Error("marshaled Discord user exposes its session token")
	}
	if strings.Contains(string(data), "token_expiry") {
		t.Error("marshaled Discord user exposes its token expiry")
	}

	var got DiscordUser
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal Discord user: %v", err)
	}
	if got.DiscordID != want.DiscordID || got.Username != want.Username || got.Verified != want.Verified || !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("Discord user profile round trip mismatch:\n got: %#v\nwant: %#v", got, want)
	}
	if got.SessionToken != "" || !got.TokenExpiry.IsZero() {
		t.Errorf("Discord user credentials should not be restored from JSON: got session=%q expiry=%v", got.SessionToken, got.TokenExpiry)
	}
}

func TestTransactionJSONRoundTrip(t *testing.T) {
	want := Transaction{
		ID:     7,
		UserID: 42,
		Hash:   "block-hash",
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal transaction: %v", err)
	}

	var got Transaction
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal transaction: %v", err)
	}
	if got != want {
		t.Errorf("transaction round trip mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestWalletJSONRoundTrip(t *testing.T) {
	createdAt := time.Date(2025, time.March, 4, 5, 6, 7, 0, time.UTC)
	want := Wallet{
		ID:        9,
		UserID:    42,
		Name:      "Savings",
		Address:   "nano_1walletaddress",
		CreatedAt: createdAt,
		UpdatedAt: createdAt.Add(time.Hour),
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal wallet: %v", err)
	}

	var got Wallet
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal wallet: %v", err)
	}
	if got != want {
		t.Errorf("wallet round trip mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}
