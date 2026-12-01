package auth

import (
	"net/http"

	"github.com/wyrdcoin/backend/internal/errors"
)

// DefaultSessionCookieName is the cookie issued by Discord login by default.
const DefaultSessionCookieName = "wyrdcoin_session"

var cookieOriginProtection http.CrossOriginProtection

// RequestSessionToken reads the session cookie. Unsafe requests using the
// cookie must pass browser cross-origin protection.
func RequestSessionToken(r *http.Request, cookieName string) (string, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil || cookie.Value == "" {
		return "", nil
	}
	if err := cookieOriginProtection.Check(r); err != nil {
		return "", errors.Wrap("cross-origin session request denied", http.StatusForbidden, err)
	}
	return cookie.Value, nil
}
