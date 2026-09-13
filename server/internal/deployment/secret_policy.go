package deployment

import (
	"strings"
	"time"
)

// SensitiveKeyNames lists configuration and payload keys that must never be echoed
// or logged in plaintext.
var SensitiveKeyNames = []string{
	"token",
	"secret",
	"signing_secret",
	"access_token",
	"refresh_token",
	"api_key",
	"password",
	"auth_token",
	"client_secret",
}

// CredentialStatus describes the health and validation state of a stored provider credential.
type CredentialStatus string

const (
	CredentialStatusValid   CredentialStatus = "valid"
	CredentialStatusInvalid CredentialStatus = "invalid"
	CredentialStatusRevoked CredentialStatus = "revoked"
	CredentialStatusUnknown CredentialStatus = "unknown"
)

// ProviderConnectionSummary is the write-only response model for provider connection APIs.
// Under no circumstance does this struct include the raw secret, token, or plaintext keys.
type ProviderConnectionSummary struct {
	ID               string           `json:"id"`
	WorkspaceID      string           `json:"workspace_id"`
	Provider         string           `json:"provider"`
	Name             string           `json:"name"`
	Enabled          bool             `json:"enabled"`
	HasCredentials   bool             `json:"has_credentials"`
	CredentialHint   string           `json:"credential_hint,omitempty"`
	CredentialStatus CredentialStatus `json:"credential_status"`
	LastValidatedAt  *time.Time       `json:"last_validated_at,omitempty"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

// MaskToken converts a sensitive secret or token into a safe, non-sensitive hint.
// Example: "vercel_tok_abcdef123456789" -> "vercel_tok_...6789".
// Shorter tokens retain only the last 3 characters prefixed by "***".
func MaskToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	n := len(token)
	if n <= 6 {
		return "***"
	}
	if n <= 12 {
		return "***" + token[n-3:]
	}

	// For standard tokens, keep up to 10 chars of prefix (e.g. "vercel_tok_") and 4 chars of suffix
	prefixLen := 10
	if prefixLen > n-6 {
		prefixLen = n - 6
	}
	return token[:prefixLen] + "..." + token[n-4:]
}

// ScrubBytes overwrites a byte slice with zeros to minimize the window in which
// decrypted plaintext credentials reside in process memory.
func ScrubBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// SanitizeConfig returns a shallow copy of a key-value map with all known sensitive
// keys replaced with "[REDACTED]". Useful for logging or debugging output.
func SanitizeConfig(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		lower := strings.ToLower(k)
		isSensitive := false
		for _, sens := range SensitiveKeyNames {
			if strings.Contains(lower, sens) {
				isSensitive = true
				break
			}
		}
		if isSensitive {
			out[k] = "[REDACTED]"
		} else {
			out[k] = v
		}
	}
	return out
}
