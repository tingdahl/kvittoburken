package skattekonto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const StateTTL = 15 * time.Minute

// ErrInvalidState indicates a malformed, tampered, or expired OAuth state token.
var ErrInvalidState = errors.New("invalid or expired oauth state")

// StatePayload holds the stateless OAuth2 callback context.
type StatePayload struct {
	CompanyID string `json:"c"`
	UserID    string `json:"u"`
	Nonce     string `json:"n"`
	Exp       int64  `json:"e"`
}

// SignState creates an HMAC-SHA256 signed state string containing company ID, user ID, nonce, and expiry.
func SignState(secret string, companyID, userID string, now time.Time) (string, error) {
	if secret == "" {
		return "", errors.New("state signing secret is required")
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return "", err
	}
	payload := StatePayload{
		CompanyID: companyID,
		UserID:    userID,
		Nonce:     hex.EncodeToString(nonceBytes),
		Exp:       now.Add(StateTTL).Unix(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	sig := computeStateMAC(secret, encoded)
	return encoded + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifyState validates an HMAC-SHA256 signed state string and checks expiry.
func VerifyState(secret string, state string, now time.Time) (*StatePayload, error) {
	if secret == "" || state == "" {
		return nil, ErrInvalidState
	}
	parts := strings.Split(state, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, ErrInvalidState
	}
	encoded, sigEncoded := parts[0], parts[1]
	gotSig, err := base64.RawURLEncoding.DecodeString(sigEncoded)
	if err != nil {
		return nil, ErrInvalidState
	}
	expectedSig := computeStateMAC(secret, encoded)
	if !hmac.Equal(gotSig, expectedSig) {
		return nil, ErrInvalidState
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrInvalidState
	}
	var payload StatePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, ErrInvalidState
	}
	if payload.CompanyID == "" || payload.UserID == "" || payload.Exp < now.Unix() {
		return nil, ErrInvalidState
	}
	return &payload, nil
}

func computeStateMAC(secret, data string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
