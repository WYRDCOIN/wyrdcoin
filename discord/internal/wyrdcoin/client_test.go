package wyrdcoin

import (
	"context"
	"errors"
	"testing"
)

func TestStubClientImplementsClient(t *testing.T) {
	var c Client = NewStubClient()
	_ = c
}

func TestStubClientReturnsNotImplemented(t *testing.T) {
	ctx := context.Background()
	c := NewStubClient()

	if _, err := c.ResolveAccount(ctx, "user"); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("ResolveAccount err = %v, want ErrNotImplemented", err)
	}
	if _, err := c.GetUserBalance(ctx, "user"); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("GetUserBalance err = %v, want ErrNotImplemented", err)
	}
	if _, err := c.CreateSendIntent(ctx, "user", SendRequest{Recipient: "x", Amount: "1"}); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("CreateSendIntent err = %v, want ErrNotImplemented", err)
	}
}
