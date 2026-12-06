package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/flanksource/clicky/remote/oidcclient"
)

// DiscoverServer fetches the server's /.well-known/openid-configuration.
func DiscoverServer(server string) (*oidcclient.Discovery, error) {
	return oidcclient.Discover(strings.TrimRight(server, "/") + "/.well-known/openid-configuration")
}

// ProbeServer checks that server answers GET /health with a 2xx, so a typo is
// reported at login instead of on the first command. It returns the server
// URL normalised without a trailing slash.
func ProbeServer(ctx context.Context, server string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("server %q must be an absolute http(s) URL", server)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String()+"/health", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("reach %s: %w", parsed, err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("%s/health returned %s", parsed, resp.Status)
	}
	if parsed.Scheme == "https" && resp.Request.URL.Scheme != "https" {
		return "", fmt.Errorf("%s/health redirected from HTTPS to %s", parsed, resp.Request.URL.Scheme)
	}
	return parsed.String(), nil
}

// BrowserLoginOptions configures BrowserLogin.
type BrowserLoginOptions struct {
	Discovery *oidcclient.Discovery
	ClientID  string
	// Scopes defaults to "openid profile offline_access".
	Scopes string
	// Status receives the URL to open; nil discards it.
	Status io.Writer
	// OpenBrowser opens the authorization URL; nil only prints it.
	OpenBrowser func(string) error
	// Timeout bounds the wait for the browser; zero means 5 minutes.
	Timeout time.Duration
}

// BrowserLogin runs the authorization code flow with PKCE through a loopback
// redirect and returns the issued tokens.
func BrowserLogin(ctx context.Context, opts BrowserLoginOptions) (*oidcclient.Tokens, error) {
	if opts.Discovery == nil || opts.Discovery.AuthorizationEndpoint == "" {
		return nil, errors.New("the server publishes no authorization_endpoint, so it has no browser login; use a password or a token")
	}
	if opts.ClientID == "" {
		return nil, errors.New("browser login requires a client id")
	}
	status := opts.Status
	if status == nil {
		status = io.Discard
	}
	scopes := opts.Scopes
	if scopes == "" {
		scopes = "openid profile offline_access"
	}
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}

	verifier, challenge, err := oidcclient.GeneratePKCE()
	if err != nil {
		return nil, fmt.Errorf("generate PKCE verifier: %w", err)
	}
	state, nonce := oidcclient.RandomBase64(16), oidcclient.RandomBase64(16)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("start the login callback listener: %w", err)
	}
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", listener.Addr().(*net.TCPAddr).Port)

	codeCh, errCh := make(chan string, 1), make(chan error, 1)
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		switch {
		case q.Get("state") != state:
			http.Error(w, "invalid state", http.StatusBadRequest)
			errCh <- errors.New("login callback state mismatch")
		case q.Get("error") != "":
			http.Error(w, q.Get("error")+": "+q.Get("error_description"), http.StatusBadRequest)
			errCh <- fmt.Errorf("login refused: %s: %s", q.Get("error"), q.Get("error_description"))
		case q.Get("code") == "":
			http.Error(w, "missing code", http.StatusBadRequest)
			errCh <- errors.New("login callback carried no authorization code")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, "<!doctype html><title>Logged in</title><p>Login complete. You can close this window.</p>")
			codeCh <- q.Get("code")
		}
	})}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	defer func() { _ = server.Shutdown(context.Background()) }()

	authURL := opts.Discovery.AuthorizationEndpoint + "?" + url.Values{
		"client_id":             {opts.ClientID},
		"response_type":         {"code"},
		"scope":                 {scopes},
		"redirect_uri":          {redirectURI},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode()
	_, _ = fmt.Fprintf(status, "Opening the browser to log in:\n%s\n\n", authURL)
	if opts.OpenBrowser != nil {
		if err := opts.OpenBrowser(authURL); err != nil {
			_, _ = fmt.Fprintf(status, "Could not open the browser (%v); open the URL above manually.\n", err)
		}
	}

	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(timeout):
		return nil, fmt.Errorf("login timed out after %s", timeout)
	}

	tokens, err := oidcclient.ExchangeCode(opts.Discovery.TokenEndpoint, opts.ClientID, code, redirectURI, verifier)
	if err != nil {
		return nil, fmt.Errorf("exchange the authorization code: %w", err)
	}
	if tokens.IDToken != "" {
		if err := oidcclient.ValidateNonce(tokens.IDToken, nonce); err != nil {
			return nil, fmt.Errorf("validate the ID token: %w", err)
		}
	}
	return tokens, nil
}
