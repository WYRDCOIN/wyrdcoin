package bot

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

// sendTestAccount is a well-formed WYRD account address (shape only; the
// send flow never verifies the checksum, the web wallet does).
const sendTestAccount = "wyrd_111111111111111111111111111111111111111111111111111111111111"

type fakeSendClient struct {
	accounts map[string]wyrdcoin.Account // Discord user ID -> account
	err      error                       // forced error for ResolveAccount
	calls    []string                    // Discord user IDs ResolveAccount was called with
	watchIDs []string
	statuses chan string
}

func (f *fakeSendClient) ResolveAccount(_ context.Context, discordUserID string) (wyrdcoin.Account, error) {
	f.calls = append(f.calls, discordUserID)
	if f.err != nil {
		return wyrdcoin.Account{}, f.err
	}
	if account, ok := f.accounts[discordUserID]; ok {
		return account, nil
	}
	return wyrdcoin.Account{}, wyrdcoin.ErrUserNotFound
}

func (*fakeSendClient) GetUserBalance(context.Context, string) (wyrdcoin.UserBalance, error) {
	return wyrdcoin.UserBalance{}, wyrdcoin.ErrNotImplemented
}

func (f *fakeSendClient) WatchSendRequest(_ context.Context, id string) (<-chan string, error) {
	f.watchIDs = append(f.watchIDs, id)
	if f.statuses != nil {
		return f.statuses, nil
	}
	return make(chan string), nil
}

func sendCommand(client wyrdcoin.Client, webWalletURL string) *SendCommand {
	return NewSendCommand(client, webWalletURL, nil)
}

func sendInvocation(options ...Option) Invocation {
	return Invocation{UserID: "sender-1", CommandName: "send", Options: options}
}

func TestSendCommandAccountAddressRecipient(t *testing.T) {
	client := &fakeSendClient{}
	res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: sendTestAccount}, Option{Name: "amount", Value: "1.5"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ephemeral {
		t.Error("send reply should be ephemeral")
	}
	// The only backend call is the best-effort self-send check for the
	// invoking user; the account address recipient itself is never looked up.
	for _, call := range client.calls {
		if call == sendTestAccount || call != "sender-1" {
			t.Errorf("account address recipient should not query the backend, got %v", client.calls)
		}
	}
	link, query := parseReplyLink(t, res.Content)
	if query.Get("to") != sendTestAccount {
		t.Errorf("link recipient = %q, want %q", query.Get("to"), sendTestAccount)
	}
	if query.Get("amount") != "1.5" {
		t.Errorf("link amount = %q, want 1.5", query.Get("amount"))
	}
	requestID := query.Get("send_request_id")
	if len(requestID) != 32 || len(client.watchIDs) != 1 || client.watchIDs[0] != requestID {
		t.Errorf("send request ID %q was not registered with watcher %v", requestID, client.watchIDs)
	}
	_ = link
	if !strings.Contains(res.Content, "1.5 WYRD") {
		t.Errorf("reply = %q, want it to echo the amount", res.Content)
	}
	// The reply must make clear nothing was sent yet.
	if !strings.Contains(res.Content, "Nothing is sent until") {
		t.Errorf("reply = %q, want an explicit not-yet-sent warning", res.Content)
	}
}

func TestSendCommandBeginWaitsForBackendSubmissionStatus(t *testing.T) {
	client := &fakeSendClient{statuses: make(chan string, 1)}
	client.statuses <- "submitted"
	cmd := sendCommand(client, "https://wallet.example")
	execution, err := cmd.Begin(context.Background(), sendInvocation(
		Option{Name: "recipient", Value: sendTestAccount}, Option{Name: "amount", Value: "2"}))
	if err != nil {
		t.Fatal(err)
	}
	defer execution.Cancel()
	if !execution.Initial.Ephemeral || !strings.Contains(execution.Initial.Content, "send_request_id=") {
		t.Fatalf("initial response = %+v, want private confirmation link with request ID", execution.Initial)
	}
	final, public, err := execution.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !public || final.Ephemeral || !strings.Contains(final.Content, "sent **2 WYRD** to `"+sendTestAccount+"`") {
		t.Errorf("final response/public = %+v/%v, want public success with the account address", final, public)
	}
}

func TestSendCommandSuccessMentionsMentionedRecipient(t *testing.T) {
	const recipientID = "123456789012345678"
	client := &fakeSendClient{
		accounts: map[string]wyrdcoin.Account{recipientID: {ID: sendTestAccount}},
		statuses: make(chan string, 1),
	}
	client.statuses <- "submitted"
	execution, err := sendCommand(client, "https://wallet.example").Begin(context.Background(), sendInvocation(
		Option{Name: "recipient", Value: "<@!" + recipientID + ">"}, Option{Name: "amount", Value: "2"}))
	if err != nil {
		t.Fatal(err)
	}
	defer execution.Cancel()
	final, public, err := execution.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !public || final.Ephemeral || !strings.Contains(final.Content, "to <@"+recipientID+">.") {
		t.Errorf("final response/public = %+v/%v, want success mentioning recipient <@%s>", final, public, recipientID)
	}
	if strings.Contains(final.Content, sendTestAccount) {
		t.Errorf("success response should show the mentioned user instead of the address: %q", final.Content)
	}
}

func TestSendCommandMentionRecipientResolvesViaBackend(t *testing.T) {
	client := &fakeSendClient{accounts: map[string]wyrdcoin.Account{
		"123456789012345678": {ID: sendTestAccount},
	}}
	res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: "<@!123456789012345678>"}, Option{Name: "amount", Value: "2"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(client.calls) == 0 || client.calls[0] != "123456789012345678" {
		t.Fatalf("ResolveAccount calls = %v, want the mention ID resolved first", client.calls)
	}
	_, query := parseReplyLink(t, res.Content)
	if query.Get("to") != sendTestAccount {
		t.Errorf("link recipient = %q, want the resolved account", query.Get("to"))
	}
}

func TestSendCommandRejectsRawSnowflakeRecipient(t *testing.T) {
	client := &fakeSendClient{accounts: map[string]wyrdcoin.Account{
		"123456789012345678": {ID: sendTestAccount},
	}}
	res, err := sendCommand(client, "http://localhost:8000/").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: "123456789012345678"}, Option{Name: "amount", Value: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(client.calls) != 0 {
		t.Errorf("raw snowflake ID should not be resolved; use a mention instead, got calls %v", client.calls)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "Mention the user") {
		t.Errorf("reply = %+v, want an ephemeral prompt to use a mention", res)
	}
}

func TestSendCommandRecipientWithoutAccount(t *testing.T) {
	client := &fakeSendClient{}
	res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: "<@999999999999999999>"}, Option{Name: "amount", Value: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "doesn't have a WYRDCOIN account") {
		t.Errorf("reply = %+v, want an ephemeral no-account message", res)
	}
}

func TestSendCommandUnresolvableHandleIsRejected(t *testing.T) {
	client := &fakeSendClient{}
	res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: "@alice"}, Option{Name: "amount", Value: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(client.calls) != 0 {
		t.Errorf("unresolvable handle should not query the backend, got %v", client.calls)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "Mention the user") {
		t.Errorf("reply = %+v, want an ephemeral helpful rejection", res)
	}
}

func TestSendCommandInvalidAmount(t *testing.T) {
	for _, amount := range []string{"", "0", "0.0", "-1", "abc", "1.5.5", "1e5", "0." + strings.Repeat("0", 31) + "1"} {
		client := &fakeSendClient{}
		res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
			sendInvocation(Option{Name: "recipient", Value: sendTestAccount}, Option{Name: "amount", Value: amount}))
		if err != nil {
			t.Fatalf("amount %q: unexpected error %v", amount, err)
		}
		if strings.Contains(res.Content, "http") {
			t.Errorf("amount %q: reply should not contain a link: %q", amount, res.Content)
		}
		if !res.Ephemeral || !strings.Contains(res.Content, "positive WYRD amount") {
			t.Errorf("amount %q: reply = %+v, want an ephemeral amount error", amount, res)
		}
	}
}

func TestSendCommandMissingOptions(t *testing.T) {
	res, err := sendCommand(&fakeSendClient{}, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: sendTestAccount}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "Usage:") {
		t.Errorf("reply = %+v, want an ephemeral usage message", res)
	}
}

func TestSendCommandUnconfiguredWebWalletURL(t *testing.T) {
	client := &fakeSendClient{}
	res, err := sendCommand(client, "").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: sendTestAccount}, Option{Name: "amount", Value: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(client.calls) != 0 {
		t.Errorf("unconfigured web wallet should not query the backend, got %v", client.calls)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "WYRDCOIN_WEB_WALLET_URL") {
		t.Errorf("reply = %+v, want an ephemeral misconfiguration message", res)
	}
}

func TestSendCommandSelfSendRejected(t *testing.T) {
	client := &fakeSendClient{accounts: map[string]wyrdcoin.Account{
		"sender-1": {ID: sendTestAccount},
	}}
	res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: sendTestAccount}, Option{Name: "amount", Value: "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Content, "http") {
		t.Errorf("self-send reply should not contain a link: %q", res.Content)
	}
	if !res.Ephemeral || !strings.Contains(res.Content, "your own account") {
		t.Errorf("reply = %+v, want an ephemeral self-send message", res)
	}
}

func TestSendCommandBackendFailurePropagates(t *testing.T) {
	client := &fakeSendClient{err: errors.New("backend down")}
	res, err := sendCommand(client, "http://localhost:8000").Execute(context.Background(),
		sendInvocation(Option{Name: "recipient", Value: "<@123456789012345678>"}, Option{Name: "amount", Value: "1"}))
	if err == nil {
		t.Fatal("expected the backend error to propagate to the dispatcher")
	}
	if res.Content != "" {
		t.Errorf("reply = %q, want no content on failure", res.Content)
	}
}

func TestSendLinkPreservesBasePathAndEncodes(t *testing.T) {
	cmd := sendCommand(&fakeSendClient{}, "http://wallet.example/wallet/")
	base, err := parseWebWalletBaseURL(cmd.webWalletURL)
	if err != nil {
		t.Fatal(err)
	}
	link, err := buildSendLink(base, sendTestAccount, "1.5")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/wallet/" {
		t.Errorf("link path = %q, want /wallet/", parsed.Path)
	}
	want := url.Values{"to": []string{sendTestAccount}, "amount": []string{"1.5"}}
	if parsed.RawQuery != want.Encode() {
		t.Errorf("link query = %q, want to/amount parameters", parsed.RawQuery)
	}
}

// parseReplyLink extracts the first URL from a command reply and parses its
// query parameters.
func parseReplyLink(t *testing.T, content string) (string, url.Values) {
	t.Helper()
	fields := strings.Fields(content)
	var raw string
	for _, field := range fields {
		if strings.HasPrefix(field, "http://") || strings.HasPrefix(field, "https://") {
			raw = field
			break
		}
	}
	if raw == "" {
		t.Fatalf("reply %q contains no link", content)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("reply link %q does not parse: %v", raw, err)
	}
	return raw, parsed.Query()
}
