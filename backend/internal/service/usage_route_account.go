package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// AccountPseudonym returns a short, stable code for an account that does not
// reveal its ID. Users see it in place of other suppliers' accounts so they can
// tell routes apart without learning which account served them.
func (s *SettingService) AccountPseudonym(accountID int64) string {
	secret := "sub2api-account-pseudonym"
	if s != nil && s.cfg != nil && s.cfg.JWT.Secret != "" {
		secret = s.cfg.JWT.Secret
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("usage-route-account:" + strconv.FormatInt(accountID, 10)))
	return hex.EncodeToString(mac.Sum(nil))[:6]
}
