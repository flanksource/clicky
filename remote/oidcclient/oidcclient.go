// Package oidcclient is the client half of an OAuth 2.0 / OIDC login for a CLI:
// provider discovery, PKCE, the token endpoint grants (authorization code,
// refresh, password) and revocation. It holds no state; persistence lives in
// the credentials package and the per-context refresh policy in remote.
package oidcclient

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	commonshttp "github.com/flanksource/commons/http"
)

type Tokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	IDToken      string    `json:"id_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type Discovery struct {
	Issuer                string `json:"issuer,omitempty"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	RevocationEndpoint    string `json:"revocation_endpoint,omitempty"`
	// GrantTypesSupported lists the grants the token endpoint accepts (RFC 8414).
	GrantTypesSupported []string `json:"grant_types_supported,omitempty"`
}

// HTTPClient sends every discovery, token and revocation request.
var HTTPClient = commonshttp.NewClient().
	Timeout(30*time.Second).
	Header("Accept", "application/json").
	UserAgent("clicky-cli")

func Discover(discoveryURL string) (*Discovery, error) {
	resp, err := HTTPClient.R(context.Background()).Get(discoveryURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			return nil, fmt.Errorf("discovery endpoint returned %s", resp.Status)
		}
		return nil, fmt.Errorf("discovery endpoint returned %s: %s", resp.Status, msg)
	}

	var d Discovery
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		return nil, fmt.Errorf("decode %s: %w", discoveryURL, err)
	}
	if d.TokenEndpoint == "" {
		return nil, fmt.Errorf("%s publishes no token_endpoint", discoveryURL)
	}
	return &d, nil
}

func GeneratePKCE() (verifier, challenge string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	challenge = PKCEChallenge(verifier)
	return
}

// PKCEChallenge is the S256 code challenge for a verifier (RFC 7636 §4.2).
func PKCEChallenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func RandomBase64(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// TokenError is a non-2xx response from the token endpoint, carrying the RFC
// 6749 §5.2 `error` code. Callers need that code rather than the message,
// because it is what separates a terminally dead grant from a transient
// failure — see Terminal.
type TokenError struct {
	StatusCode  int    `json:"-"`
	Code        string `json:"error"`
	Description string `json:"error_description"`
	Body        string `json:"-"`
}

func (e *TokenError) Error() string {
	if e.Code == "" {
		if e.Body == "" {
			return fmt.Sprintf("token endpoint returned %d", e.StatusCode)
		}
		return fmt.Sprintf("token endpoint returned %d: %s", e.StatusCode, e.Body)
	}
	if e.Description == "" {
		return fmt.Sprintf("token endpoint returned %d: %s", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("token endpoint returned %d: %s: %s", e.StatusCode, e.Code, e.Description)
}

// Terminal reports whether the grant is permanently dead. `invalid_grant` means
// the server will never accept this token again, so retrying it — or keeping it
// on disk — is pointless; only a fresh login recovers.
func (e *TokenError) Terminal() bool {
	return e.Code == "invalid_grant"
}

func ExchangeCode(tokenEndpoint, clientID, code, redirectURI, verifier string) (*Tokens, error) {
	return postTokenRequest(tokenEndpoint, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"code_verifier": {verifier},
	})
}

func RefreshToken(tokenEndpoint, clientID, refreshToken string) (*Tokens, error) {
	return postTokenRequest(tokenEndpoint, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {clientID},
	})
}

// PasswordGrant is the resource owner password credentials grant (RFC 6749
// §4.3), for servers that authenticate users against their own user table.
func PasswordGrant(tokenEndpoint, clientID, username, password string) (*Tokens, error) {
	return postTokenRequest(tokenEndpoint, url.Values{
		"grant_type": {"password"},
		"username":   {username},
		"password":   {password},
		"client_id":  {clientID},
	})
}

// Revoke asks the server to invalidate a token (RFC 7009). A 200 means it is
// gone or was never valid.
func Revoke(revocationEndpoint, clientID, token string) error {
	resp, err := HTTPClient.R(context.Background()).
		Header("Content-Type", "application/x-www-form-urlencoded").
		Post(revocationEndpoint, url.Values{"token": {token}, "client_id": {clientID}}.Encode())
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("revocation endpoint returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func postTokenRequest(tokenEndpoint string, form url.Values) (*Tokens, error) {
	resp, err := HTTPClient.R(context.Background()).
		Header("Content-Type", "application/x-www-form-urlencoded").
		Post(tokenEndpoint, form.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		tokenErr := &TokenError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(body))}
		_ = json.Unmarshal(body, tokenErr)
		return nil, tokenErr
	}

	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	if result.AccessToken == "" {
		return nil, fmt.Errorf("token endpoint %s returned no access_token", tokenEndpoint)
	}

	tokens := &Tokens{
		AccessToken:  result.AccessToken,
		RefreshToken: result.RefreshToken,
		IDToken:      result.IDToken,
	}
	if result.ExpiresIn > 0 {
		tokens.ExpiresAt = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	}
	return tokens, nil
}

func ValidateNonce(idToken, expectedNonce string) error {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return fmt.Errorf("invalid ID token format")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return fmt.Errorf("decode ID token payload: %w", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return fmt.Errorf("parse ID token claims: %w", err)
	}
	nonce, _ := claims["nonce"].(string)
	if nonce != expectedNonce {
		return fmt.Errorf("nonce mismatch")
	}
	return nil
}
