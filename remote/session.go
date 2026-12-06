package remote

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/flanksource/commons/logger"

	"github.com/flanksource/clicky/remote/credentials"
	"github.com/flanksource/clicky/remote/oidcclient"
)

// ErrReauthRequired is returned when a context's credential can no longer be
// refreshed and the user must log in again.
var ErrReauthRequired = errors.New("login required")

// Session is one context's credential: where it is stored and how it is
// refreshed. The context configuration that names the server belongs to the
// host application; a Session needs only what refreshing a token takes.
type Session struct {
	// Context is the key the credential is stored under.
	Context string
	// Dir holds the file store and the cross-process lock.
	Dir string
	// Store is the credential store kind (credentials.KindFile or KindKeychain).
	Store string
	// Service is the OS keychain service, normally the application name.
	Service string
	// ClientID is the OAuth client the tokens were issued to.
	ClientID string
	// TokenEndpoint refreshes an OIDC credential; empty for a static token.
	TokenEndpoint string
	// LoginHint is quoted when the user must log in again.
	LoginHint string
}

func (s Session) store() (credentials.Store, error) {
	if s.Context == "" || s.Dir == "" {
		return nil, fmt.Errorf("session requires a context name and a credential directory")
	}
	return credentials.Open(s.Dir, s.Store, s.Service)
}

func (s Session) reauthError(reason string) error {
	msg := fmt.Sprintf("context %q: %s", s.Context, reason)
	if s.LoginHint != "" {
		msg += "; run: " + s.LoginHint
	}
	return fmt.Errorf("%w: %s", ErrReauthRequired, msg)
}

// Save stores cred for the context, after checking the store is writable.
func (s Session) Save(cred *credentials.Credential) error {
	store, err := s.store()
	if err != nil {
		return err
	}
	return credentials.WithLock(s.Dir, func() error {
		if err := store.Writable(); err != nil {
			return fmt.Errorf("credential store (%s) is not writable: %w", store.Name(), err)
		}
		return store.Set(s.Context, cred)
	})
}

// Load returns the stored credential, or nil when there is none.
func (s Session) Load() (*credentials.Credential, error) {
	store, err := s.store()
	if err != nil {
		return nil, err
	}
	return store.Get(s.Context)
}

// Delete removes the context's credential.
func (s Session) Delete() error {
	store, err := s.store()
	if err != nil {
		return err
	}
	return credentials.WithLock(s.Dir, func() error { return store.Delete(s.Context) })
}

// Token returns a usable bearer token for the context, refreshing an expiring
// OIDC access token first. It is shaped to be a Target.Token.
func (s Session) Token(context.Context) (string, error) {
	cred, err := s.Load()
	if err != nil {
		return "", err
	}
	switch {
	case cred.IsZero():
		return "", s.reauthError("no stored credential")
	case cred.NeedsReauth != "":
		return "", s.reauthError(cred.NeedsReauth)
	case cred.Token != "":
		return cred.Token, nil
	case cred.OIDC == nil:
		return "", s.reauthError("no stored credential")
	case !tokenExpiring(cred.OIDC):
		return cred.OIDC.AccessToken, nil
	}
	return s.refresh()
}

// tokenExpiring reports whether a token set is unusable or about to be.
func tokenExpiring(tokens *oidcclient.Tokens) bool {
	return tokens.AccessToken == "" || (!tokens.ExpiresAt.IsZero() && time.Until(tokens.ExpiresAt) < time.Minute)
}

// refresh exchanges the refresh token and persists the rotated one.
//
// A server may rotate refresh tokens single-use with no grace window, so the
// whole exchange runs under a cross-process lock and re-reads the credential
// inside it: a token spent by a concurrent process must never be spent again,
// and a token this process spends must be persisted or loudly reported.
func (s Session) refresh() (string, error) {
	store, err := s.store()
	if err != nil {
		return "", err
	}
	var token string
	err = credentials.WithLock(s.Dir, func() error {
		cred, err := store.Get(s.Context)
		if err != nil {
			return err
		}
		if cred.IsZero() || cred.OIDC == nil {
			return s.reauthError("no stored credential")
		}
		if cred.NeedsReauth != "" {
			return s.reauthError(cred.NeedsReauth)
		}
		if !tokenExpiring(cred.OIDC) {
			logger.Debugf("context %q was refreshed by another process while waiting for the lock", s.Context)
			token = cred.OIDC.AccessToken
			return nil
		}
		if cred.OIDC.RefreshToken == "" || s.TokenEndpoint == "" {
			return s.reauthError("the access token expired and cannot be refreshed")
		}
		// Verify the rotated token can be stored BEFORE spending the current one.
		if err := store.Writable(); err != nil {
			return fmt.Errorf("refusing to rotate the refresh token for context %q: credential store (%s) is not writable: %w",
				s.Context, store.Name(), err)
		}

		refreshed, err := oidcclient.RefreshToken(s.TokenEndpoint, s.ClientID, cred.OIDC.RefreshToken)
		if err != nil {
			// Any error but a terminal one leaves the outcome unknown — the
			// server may have rotated without us seeing the response — so the
			// stored token is left untouched and never retried.
			var tokenErr *oidcclient.TokenError
			if !errors.As(err, &tokenErr) || !tokenErr.Terminal() {
				return fmt.Errorf("refresh the token for context %q: %w", s.Context, err)
			}
			cred.OIDC, cred.NeedsReauth = nil, "refresh token rejected"
			if setErr := store.Set(s.Context, cred); setErr != nil {
				logger.Debugf("failed to record that context %q needs re-authentication: %v", s.Context, setErr)
			}
			return s.reauthError(cred.NeedsReauth)
		}
		if refreshed.RefreshToken == "" {
			refreshed.RefreshToken = cred.OIDC.RefreshToken
		}
		if refreshed.IDToken == "" {
			refreshed.IDToken = cred.OIDC.IDToken
		}
		cred.OIDC = refreshed
		if err := store.Set(s.Context, cred); err != nil {
			return fmt.Errorf("the refresh token for context %q was rotated but could not be saved to the %s store, so it is now lost: %w",
				s.Context, store.Name(), err)
		}
		token = refreshed.AccessToken
		return nil
	})
	return token, err
}
