package bot

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

type fakeBalanceClient struct {
	balance wyrdcoin.UserBalance
	err     error
	gotID   string
	calls   int
}

func (f *fakeBalanceClient) GetUserBalance(_ context.Context, discordUserID string) (wyrdcoin.UserBalance, error) {
	f.calls++
	f.gotID = discordUserID
	if f.err != nil {
		return wyrdcoin.UserBalance{}, f.err
	}
	return f.balance, nil
}

func (*fakeBalanceClient) ResolveAccount(context.Context, string) (wyrdcoin.Account, error) {
	return wyrdcoin.Account{}, wyrdcoin.ErrNotImplemented
}

func (*fakeBalanceClient) CreateSendIntent(context.Context, string, wyrdcoin.SendRequest) (wyrdcoin.SendIntent, error) {
	return wyrdcoin.SendIntent{}, wyrdcoin.ErrNotImplemented
}

func TestBalanceCommandQueriesInvokingUser(t *testing.T) {
	client := &fakeBalanceClient{balance: wyrdcoin.UserBalance{
		AccountID: "wyrd_public",
		Balance:   "1000000000000000000000000000000",
		Incoming:  "40",
		Total:     "1000000000000000000000000000040",
	}}
	cmd := NewBalanceCommand(client, nil)

	res, err := cmd.Execute(context.Background(), Invocation{UserID: "123456789", CommandName: "balance"})
	if err != nil {
		t.Fatal(err)
	}
	if client.gotID != "123456789" || client.calls != 1 {
		t.Fatalf("client queried %q %d time(s), want 123456789 once", client.gotID, client.calls)
	}
	if !res.Ephemeral {
		t.Error("balance reply should be ephemeral so only the requester sees it")
	}
	for _, want := range []string{"1 WYRD", "0.00000000000000000000000000004 WYRD", "1.00000000000000000000000000004 WYRD"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("reply = %q, want it to contain %q", res.Content, want)
		}
	}
}

func TestBalanceCommandUnregisteredUser(t *testing.T) {
	cmd := NewBalanceCommand(&fakeBalanceClient{err: wyrdcoin.ErrUserNotFound}, nil)
	res, err := cmd.Execute(context.Background(), Invocation{UserID: "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "don't have a WYRDCOIN account") {
		t.Errorf("reply = %+v, want an ephemeral not-registered message", res)
	}
}

func TestBalanceCommandBackendFailure(t *testing.T) {
	cmd := NewBalanceCommand(&fakeBalanceClient{err: errors.New("backend down")}, nil)
	res, err := cmd.Execute(context.Background(), Invocation{UserID: "123"})
	if err == nil {
		t.Fatal("expected the backend error to propagate to the dispatcher")
	}
	if res.Content != "" {
		t.Errorf("reply = %q, want no content on failure", res.Content)
	}
}

func TestBalanceCommandRejectsMalformedAmounts(t *testing.T) {
	cmd := NewBalanceCommand(&fakeBalanceClient{balance: wyrdcoin.UserBalance{
		AccountID: "wyrd_public",
		Balance:   "abc",
		Incoming:  "0",
		Total:     "abc",
	}}, nil)
	if _, err := cmd.Execute(context.Background(), Invocation{UserID: "123"}); err == nil {
		t.Error("expected an error for malformed balance amounts")
	}
}

func TestFormatWYRD(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"0", "0 WYRD"},
		{"1000000000000000000000000000000", "1 WYRD"},
		{"1000000000000000000000000000040", "1.00000000000000000000000000004 WYRD"},
		{"40", "0.00000000000000000000000000004 WYRD"},
		{"123456789012345678901234567890", "0.12345678901234567890123456789 WYRD"},
		{"100000000000000000000000000000000000000", "100000000 WYRD"},
	} {
		got, err := formatWYRD(tc.raw)
		if err != nil {
			t.Errorf("formatWYRD(%q) error = %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("formatWYRD(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	for _, bad := range []string{"", "-1", "1.5", "abc", "1e5"} {
		if _, err := formatWYRD(bad); err == nil {
			t.Errorf("formatWYRD(%q) succeeded, want error", bad)
		}
	}
}
