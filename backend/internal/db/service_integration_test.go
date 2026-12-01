package db_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/wyrdcoin/backend/internal/auth"
	"github.com/wyrdcoin/backend/internal/db"
	"github.com/wyrdcoin/backend/internal/models"
)

func TestIntegrationSQLitePersistsAcrossReopen(t *testing.T) {
	cfg := db.DatabaseConfig{DSN: filepath.Join(t.TempDir(), "integration.db")}
	open := func(t *testing.T) (*db.Service, *auth.SQLiteSessionStore) {
		t.Helper()
		service, err := db.NewService(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := service.Close(); err != nil {
				t.Errorf("close SQLite: %v", err)
			}
		})
		store, err := auth.NewSQLiteSessionStore(service.Connection().DB())
		if err != nil {
			t.Fatal(err)
		}
		return service, store
	}

	user := models.User{DiscordID: "persistent-user", Email: "wallet@example.test"}
	var transaction models.Transaction
	var session models.DiscordUser
	if !t.Run("write", func(t *testing.T) {
		service, store := open(t)
		if err := service.Users().CreateUser(t.Context(), &user); err != nil {
			t.Fatal(err)
		}
		transaction = models.Transaction{UserID: user.ID, Hash: "persistent-transaction"}
		if err := service.Transactions().CreateTransaction(t.Context(), &transaction); err != nil {
			t.Fatal(err)
		}
		var err error
		session, err = store.Create(models.DiscordUser{DiscordID: user.DiscordID, Username: "persistent"}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
	}) {
		return
	}

	// Open a fresh pool and rerun the startup migrations against the same file.
	service, store := open(t)
	gotUser, err := service.Users().GetUserByDiscordID(t.Context(), user.DiscordID)
	if err != nil || gotUser.ID != user.ID || gotUser.Email != user.Email {
		t.Fatalf("reopened user = %+v (%v), want ID %d and email %q", gotUser, err, user.ID, user.Email)
	}
	transactions, err := service.Transactions().GetTransactionsByUser(t.Context(), gotUser.ID)
	if err != nil || len(transactions) != 1 || transactions[0] != transaction {
		t.Fatalf("reopened transactions = %+v (%v), want [%+v]", transactions, err, transaction)
	}
	gotSession, ok := store.Get(session.SessionToken)
	if !ok || gotSession.DiscordID != user.DiscordID || gotSession.Username != session.Username || !gotSession.TokenExpiry.Equal(session.TokenExpiry) {
		t.Fatal("session did not survive reopening SQLite")
	}
}
