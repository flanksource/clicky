package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/remote/credentials"
	"github.com/flanksource/clicky/remote/oidcclient"
)

// fakeAuthServer is a minimal OAuth server: discovery, an authorize endpoint
// that redirects straight back with a code, and a token endpoint that rotates
// refresh tokens single-use.
type fakeAuthServer struct {
	*httptest.Server
	refreshCalls atomic.Int32
	issued       atomic.Int32
	validRefresh atomic.Value // string
	challenge    string
}

func newFakeAuthServer() *fakeAuthServer {
	f := &fakeAuthServer{}
	f.validRefresh.Store("")
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(oidcclient.Discovery{
			Issuer:                f.URL,
			AuthorizationEndpoint: f.URL + "/authorize",
			TokenEndpoint:         f.URL + "/token",
		})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f.challenge = q.Get("code_challenge")
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {"code-1"}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		Expect(r.ParseForm()).To(Succeed())
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if oidcclient.PKCEChallenge(r.Form.Get("code_verifier")) != f.challenge || r.Form.Get("client_id") != "test-cli" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
		case "refresh_token":
			f.refreshCalls.Add(1)
			if r.Form.Get("refresh_token") != f.validRefresh.Load().(string) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		n := f.issued.Add(1)
		refresh := fmt.Sprintf("refresh-%d", n)
		f.validRefresh.Store(refresh)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": fmt.Sprintf("access-%d", n), "refresh_token": refresh, "expires_in": 3600})
	})
	f.Server = httptest.NewServer(mux)
	return f
}

var _ = Describe("Session", func() {
	var (
		auth    *fakeAuthServer
		session Session
	)

	BeforeEach(func() {
		auth = newFakeAuthServer()
		DeferCleanup(auth.Close)
		session = Session{Context: "uat", Dir: GinkgoT().TempDir(), ClientID: "test-cli", TokenEndpoint: auth.URL + "/token", LoginHint: "app login"}
	})

	login := func() *oidcclient.Tokens {
		discovery, err := DiscoverServer(auth.URL)
		Expect(err).NotTo(HaveOccurred())
		tokens, err := BrowserLogin(context.Background(), BrowserLoginOptions{
			Discovery: discovery, ClientID: "test-cli",
			OpenBrowser: func(u string) error {
				resp, err := http.Get(u) //nolint:noctx // the test plays the browser
				if err == nil {
					_ = resp.Body.Close()
				}
				return err
			},
		})
		Expect(err).NotTo(HaveOccurred())
		return tokens
	}

	It("logs in through the browser with PKCE and stores the tokens", func() {
		tokens := login()
		Expect(tokens.AccessToken).To(Equal("access-1"))
		Expect(session.Save(&credentials.Credential{OIDC: tokens})).To(Succeed())
		Expect(session.Token(context.Background())).To(Equal("access-1"))
		Expect(auth.refreshCalls.Load()).To(BeZero())
	})

	It("refreshes an expiring token once and persists the rotated refresh token", func() {
		tokens := login()
		tokens.ExpiresAt = time.Now().Add(10 * time.Second)
		Expect(session.Save(&credentials.Credential{OIDC: tokens})).To(Succeed())

		Expect(session.Token(context.Background())).To(Equal("access-2"))
		Expect(session.Token(context.Background())).To(Equal("access-2"))
		Expect(auth.refreshCalls.Load()).To(Equal(int32(1)))
		stored, err := session.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(stored.OIDC.RefreshToken).To(Equal("refresh-2"))
	})

	It("marks the context for re-login when the refresh token is rejected", func() {
		tokens := login()
		tokens.ExpiresAt, tokens.RefreshToken = time.Now().Add(-time.Minute), "spent"
		Expect(session.Save(&credentials.Credential{OIDC: tokens})).To(Succeed())

		_, err := session.Token(context.Background())
		Expect(errors.Is(err, ErrReauthRequired)).To(BeTrue(), "got %v", err)
		Expect(err.Error()).To(ContainSubstring("run: app login"))
		_, err = session.Token(context.Background())
		Expect(errors.Is(err, ErrReauthRequired)).To(BeTrue())
		Expect(auth.refreshCalls.Load()).To(Equal(int32(1)), "a rejected refresh token is never spent twice")
	})

	It("returns a static token without refreshing", func() {
		Expect(session.Save(&credentials.Credential{Token: "pat-1"})).To(Succeed())
		Expect(session.Token(context.Background())).To(Equal("pat-1"))
	})

	It("requires a login when nothing is stored", func() {
		_, err := session.Token(context.Background())
		Expect(errors.Is(err, ErrReauthRequired)).To(BeTrue(), "got %v", err)
	})
})
