package models

import (
	"encoding/json"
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
