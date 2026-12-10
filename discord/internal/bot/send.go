package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"

	"github.com/wyrdcoin/discord/internal/wyrdcoin"
)

// Recipient recognition patterns.
//
// The recipient option accepts either a WYRDCOIN account address or a
// Discord user reference (a mention or a raw snowflake ID). Human-readable
// Discord usernames are not resolvable by the bot: the backend only exposes
// account lookup by Discord user ID, so a @handle cannot be mapped to an
// account without a username directory the backend does not have.
var (
	// accountAddressPattern mirrors the web wallet's account ID shape:
	// the "wyrd_" prefix followed by 60 characters of the WYRD base32
	// alphabet, starting with 1 or 3. The wallet re-validates the
	// checksum when the send link is opened, so this is a shape check
	// that catches typos early.
	accountAddressPattern = regexp.MustCompile(`^wyrd_[13][13456789abcdefghijkmnopqrstuwxyz]{59}$`)
	// userMentionPattern matches <@id> and the legacy <@!id> nickname
	// mention forms.
	userMentionPattern = regexp.MustCompile(`^<@!?(\d{17,20})>$`)
	// snowflakePattern matches a raw Discord user (snowflake) ID.
	snowflakePattern = regexp.MustCompile(`^\d{17,20}$`)
	// wyrdAmountPattern mirrors the web wallet's send-link amount format:
	// a non-negative decimal WYRD amount with up to 30 fractional digits.
	wyrdAmountPattern = regexp.MustCompile(`^(\d+)(?:\.(\d*))?$`)
	// maxAmountFractionDigits is the WYRD subunit precision (10^-30).
	maxAmountFractionDigits = 30
)

// SendCommand implements the `/send` command: start a send to another user
// by handing the user a web wallet confirmation link.
//
// Security boundary: the bot never sees private keys, never signs, and
// never submits a transaction. It only resolves the recipient to a public
// account address and builds a send link (`/?to=<account>&amount=<WYRD>`)
// that the web wallet's send flow picks up. The user must still confirm the
// recipient and amount in the wallet's review dialog (or unlock the wallet)
// before anything is signed; the wallet confirmation is authoritative.
type SendCommand struct {
	client       wyrdcoin.Client
	webWalletURL string
	log          *slog.Logger
}

// NewSendCommand registers the `/send` command against a backend client.
// webWalletURL is the base URL of the WYRD web wallet dashboard the
// confirmation link points at (for example http://localhost:8000).
func NewSendCommand(client wyrdcoin.Client, webWalletURL string, log *slog.Logger) *SendCommand {
	if log == nil {
		log = slog.Default()
	}
	return &SendCommand{client: client, webWalletURL: strings.TrimSpace(webWalletURL), log: log}
}

// Name implements Command.
func (*SendCommand) Name() string { return "send" }

// Description implements Command.
func (*SendCommand) Description() string {
	return "Send WYRD to another user (confirm in the web wallet)"
}

// usageMessage is the reply for missing or malformed command input.
const usageMessage = "Usage: `/send <recipient> <amount>`\n" +
	"• **recipient**: a `wyrd_...` account address, or mention the user (`@name`)\n" +
	"• **amount**: a positive WYRD amount, up to 30 decimal places (for example `1.5`)\n" +
	"Example: `/send <@123456789012345678> 1.5`"

// Execute handles one invocation by resolving the recipient, validating
// the amount, and replying ephemerally with a web wallet confirmation link.
func (c *SendCommand) Execute(ctx context.Context, inv Invocation) (Response, error) {
	c.log.Info("send command invoked",
		"user_id", inv.UserID,
		"guild_id", inv.GuildID,
		"options", len(inv.Options))

	recipientRaw := strings.TrimSpace(optionValue(inv, "recipient"))
	if recipientRaw == "" {
		return usageResponse(), nil
	}
	amountRaw := strings.TrimSpace(optionValue(inv, "amount"))

	// The web wallet URL is operational configuration; without it the bot
	// cannot hand out confirmation links. Report it as a misconfiguration
	// rather than a user error.
	base, err := parseWebWalletBaseURL(c.webWalletURL)
	if err != nil {
		c.log.Error("send command not usable: web wallet URL is not configured", "error", err)
		return Response{
			Content:   "The bot isn't configured with a web wallet URL yet, so I can't create confirmation links. Please ask an administrator to set `WYRDCOIN_WEB_WALLET_URL`.",
			Ephemeral: true,
		}, nil
	}

	account, err := c.resolveRecipient(ctx, recipientRaw)
	if err != nil {
		if errors.Is(err, wyrdcoin.ErrUserNotFound) {
			return Response{
				Content:   "That user doesn't have a WYRDCOIN account yet — they need to enroll in the web wallet first.",
				Ephemeral: true,
			}, nil
		}
		var unresolved *unresolvedRecipientError
		if errors.As(err, &unresolved) {
			return Response{Content: unresolved.Message(), Ephemeral: true}, nil
		}
		c.log.Warn("send recipient lookup failed", "user_id", inv.UserID, "error", err)
		return Response{}, err
	}

	amount, err := normalizeWYRDAmount(amountRaw)
	if err != nil {
		return Response{Content: err.Error(), Ephemeral: true}, nil
	}

	// Best-effort self-send guard: resolving the invoking user's own
	// account is only possible when they are registered; an unregistered
	// sender simply skips the check (the wallet would block the send
	// anyway).
	if sender, err := c.client.ResolveAccount(ctx, inv.UserID); err == nil && sender.ID == account {
		return Response{
			Content:   "That's your own account — you can't send to yourself. 🙃",
			Ephemeral: true,
		}, nil
	} else if err != nil && !errors.Is(err, wyrdcoin.ErrUserNotFound) {
		c.log.Warn("sender account lookup failed; skipping self-send check", "user_id", inv.UserID, "error", err)
	}

	link, err := buildSendLink(base, account, amount)
	if err != nil {
		c.log.Error("failed to build send link", "error", err)
		return Response{}, err
	}

	content := fmt.Sprintf("🔗 **Open your wallet to confirm this send:**\n%s\n\n"+
		"Sending **%s WYRD** to `%s`\n\n"+
		"Nothing has been sent yet: open the link, review the recipient and amount, and confirm in the web wallet. "+
		"The bot never signs or holds your keys — the wallet confirmation is what actually sends the funds.",
		link, amount, account)
	return Response{Content: content, Ephemeral: true}, nil
}

// resolveRecipient maps the recipient input to a WYRDCOIN account address.
// It accepts a `wyrd_...` account address directly, or a Discord mention /
// snowflake ID that is resolved to an account via the backend's public
// lookup. Anything else yields an *unresolvedRecipientError with a helpful
// message; an unregistered Discord user yields wyrdcoin.ErrUserNotFound.
func (c *SendCommand) resolveRecipient(ctx context.Context, recipient string) (string, error) {
	recipient = strings.TrimSpace(recipient)
	// Canonical account IDs are lowercase, so match the address shape
	// case-insensitively and normalize before handing it to the wallet.
	if accountAddressPattern.MatchString(strings.ToLower(recipient)) {
		return strings.ToLower(recipient), nil
	}
	if id := userMentionSubmatch(recipient); id != "" {
		account, err := c.client.ResolveAccount(ctx, id)
		if err != nil {
			return "", err
		}
		return account.ID, nil
	}
	if snowflakePattern.MatchString(recipient) {
		account, err := c.client.ResolveAccount(ctx, recipient)
		if err != nil {
			return "", err
		}
		return account.ID, nil
	}
	return "", &unresolvedRecipientError{Recipient: recipient}
}

// unresolvedRecipientError marks recipient input the bot cannot resolve
// (for example a human-readable Discord username).
type unresolvedRecipientError struct {
	Recipient string
}

func (e *unresolvedRecipientError) Error() string {
	return fmt.Sprintf("unrecognized recipient %q", e.Recipient)
}

// Message explains how to reference a recipient the bot can resolve.
func (e *unresolvedRecipientError) Message() string {
	return fmt.Sprintf("I couldn't work out who `%s` is. Mention the user (`@name`) or paste their `wyrd_...` account address instead.\n%s",
		e.Recipient, usageMessage)
}

// userMentionSubmatch returns the Discord user ID inside a <@id> or <@!id>
// mention, or "" when the value is not a mention.
func userMentionSubmatch(value string) string {
	m := userMentionPattern.FindStringSubmatch(value)
	if m == nil {
		return ""
	}
	return m[1]
}

// parseWebWalletBaseURL validates the configured web wallet base URL. It
// accepts http and https URLs with a host and normalizes trailing slashes.
func parseWebWalletBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("web wallet URL is not configured")
	}
	base, err := url.Parse(raw)
	if err != nil || base.Scheme != "http" && base.Scheme != "https" || base.Host == "" {
		return nil, fmt.Errorf("invalid web wallet URL %q", raw)
	}
	return base, nil
}

// buildSendLink renders the web wallet confirmation link for an account and
// a validated WYRD amount, using the frontend's send-link contract:
// `/?to=<account>&amount=<WYRD>` (see frontend/public/send-link.mjs).
func buildSendLink(base *url.URL, account, amount string) (string, error) {
	target := base.JoinPath("/")
	query := url.Values{}
	query.Set("to", account)
	query.Set("amount", amount)
	target.RawQuery = query.Encode()
	return target.String(), nil
}

// normalizeWYRDAmount validates a WYRD amount the way the web wallet's
// send-link parser does (frontend/public/amount.mjs parseWyrd): decimal
// digits with an optional fractional part of up to 30 digits, and a strictly
// positive value. The trimmed string is returned unchanged so the link
// carries exactly what the user typed.
func normalizeWYRDAmount(raw string) (string, error) {
	invalid := fmt.Errorf("%s", "That amount doesn't look right. Enter a positive WYRD amount with up to 30 decimal places, for example `1.5`.\n"+usageMessage)
	m := wyrdAmountPattern.FindStringSubmatch(raw)
	if m == nil {
		return "", invalid
	}
	if len(m[2]) > maxAmountFractionDigits {
		return "", invalid
	}
	// Reject zero ("0", "0.0", "000.000"): every digit must be non-zero.
	digits := m[1] + m[2]
	if strings.Trim(digits, "0") == "" {
		return "", invalid
	}
	return raw, nil
}

// usageResponse returns the usage message as an ephemeral reply.
func usageResponse() Response {
	return Response{Content: usageMessage, Ephemeral: true}
}

// optionValue returns the value of the named string option, or "" when the
// option was not supplied.
func optionValue(inv Invocation, name string) string {
	for _, opt := range inv.Options {
		if opt.Name == name {
			return strings.TrimSpace(opt.Value)
		}
	}
	return ""
}
