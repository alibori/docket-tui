package sources

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeGoogle answers token requests with reply, and returns a sign-in that
// uses it. n counts the requests.
func fakeGoogle(t *testing.T, reply func(form url.Values) (status int, body string)) (g *googleOAuth, n *atomic.Int32) {
	t.Helper()
	n = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
			t.Errorf("token request: %s, %v", r.Method, err)
		}
		status, body := reply(r.PostForm)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &googleOAuth{User: "ana", ClientID: "the-id", ClientSecret: "the-secret", RefreshToken: "the-refresh",
		authURL: "https://accounts.example.com/auth", tokenURL: srv.URL}, n
}

// visit is the browser coming back to docket; it returns the page's status,
// 0 if nothing listens.
func visit(redirect string, q url.Values) int {
	res, err := http.Get(redirect + "?" + q.Encode())
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	return res.StatusCode
}

func TestSignIn(t *testing.T) {
	var asked url.Values // what the sign-in page was opened with
	g, _ := fakeGoogle(t, func(f url.Values) (int, string) {
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != asked.Get("code_challenge") || f.Get("code") != "the-code" ||
			f.Get("grant_type") != "authorization_code" || f.Get("redirect_uri") != asked.Get("redirect_uri") ||
			f.Get("client_id") != "the-id" || f.Get("client_secret") != "the-secret" {
			t.Errorf("exchange: %v", f)
		}
		return 200, `{"access_token":"good.token","expires_in":3599,"refresh_token":"new-refresh"}`
	})
	start := func(ctx context.Context) func() (string, error) {
		t.Helper()
		link, wait, err := IMAP{OAuth: g}.SignIn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(link)
		asked = u.Query()
		if !strings.HasPrefix(link, g.authURL+"?") || !strings.HasPrefix(asked.Get("redirect_uri"), "http://127.0.0.1:") ||
			asked.Get("scope") != "https://mail.google.com/" || asked.Get("code_challenge_method") != "S256" ||
			asked.Get("access_type") != "offline" || asked.Get("login_hint") != "ana" || len(asked.Get("state")) < 26 {
			t.Fatalf("sign-in page: %s", link)
		}
		return wait
	}

	// Answers without the right state are turned down and don't end it.
	wait := start(context.Background())
	back := asked.Get("redirect_uri")
	if s := visit(back, url.Values{"state": {"guess"}, "code": {"evil"}}); s != http.StatusBadRequest {
		t.Errorf("wrong state: status %d", s)
	}
	if s := visit(back, url.Values{"state": {asked.Get("state")}, "code": {"the-code"}}); s != http.StatusOK {
		t.Errorf("answer: status %d", s)
	}
	if tok, err := wait(); tok != "new-refresh" || err != nil {
		t.Errorf("signed in: %q, %v", tok, err)
	}
	if s := visit(back, url.Values{}); s != 0 {
		t.Errorf("still listening after the answer: %d", s)
	}

	wait = start(context.Background())
	visit(asked.Get("redirect_uri"), url.Values{"state": {asked.Get("state")}, "error": {"access_denied"}})
	if _, err := wait(); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("refused: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	wait = start(ctx)
	cancel()
	if _, err := wait(); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if s := visit(asked.Get("redirect_uri"), url.Values{}); s != 0 {
		t.Errorf("still listening after cancel: %d", s)
	}
}

func TestAccessToken(t *testing.T) {
	expires := 3599
	g, n := fakeGoogle(t, func(f url.Values) (int, string) {
		if f.Get("grant_type") != "refresh_token" || f.Get("refresh_token") != "the-refresh" || f.Get("client_id") != "the-id" || f.Get("client_secret") != "the-secret" {
			t.Errorf("renewal: %v", f)
		}
		return 200, fmt.Sprintf(`{"access_token":"good.token","expires_in":%d}`, expires)
	})
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if tok, err := g.accessToken(context.Background()); tok != "good.token" || err != nil {
				t.Errorf("%q, %v", tok, err)
			}
		})
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Errorf("%d renewals for one token, want 1", n.Load())
	}
	g.expires = time.Now() // it ran out
	if _, err := g.accessToken(context.Background()); err != nil || n.Load() != 2 {
		t.Errorf("expired: %v, %d renewals", err, n.Load())
	}
}

func TestAccessTokenErrors(t *testing.T) {
	for _, c := range []struct {
		status     int
		body, want string
	}{
		{400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`, "press o"},
		{401, `{"error":"invalid_client"}`, "client ID"},
		{400, `{"error":"admin_policy_enforced","error_description":"Ask \u001b[31myour admin"}`, "Ask [31myour admin"},
		{500, `oops`, "500"},
		{200, `{"access_token":"bad\u0001token"}`, "no usable"},
	} {
		g, _ := fakeGoogle(t, func(url.Values) (int, string) { return c.status, c.body })
		_, err := g.accessToken(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.body, err, c.want)
			continue
		}
		for _, secret := range []string{"the-secret", "the-refresh", "bad"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %q is in the error: %v", c.body, secret, err)
			}
		}
	}
	g := &googleOAuth{ClientID: "the-id", ClientSecret: "the-secret"}
	if _, err := g.accessToken(context.Background()); err == nil || !strings.Contains(err.Error(), "press o") {
		t.Errorf("not signed in: %v", err)
	}
}

// Mail is read with a renewed token. One the server turns down is not kept
// for the next try.
func TestIMAPGoogle(t *testing.T) {
	src, _ := fakeIMAP(t, false, plainMail)
	src.Password = ""
	token := "good.token"
	g, _ := fakeGoogle(t, func(url.Values) (int, string) {
		return 200, `{"access_token":"` + token + `","expires_in":3599}`
	})
	src.OAuth = g
	if items, err := src.Fetch(context.Background(), time.Time{}); err != nil || len(items) != 1 {
		t.Errorf("%+v, %v", items, err)
	}
	g.token = "withdrawn.token"
	if _, err := src.Fetch(context.Background(), time.Time{}); err == nil || !strings.Contains(err.Error(), "press o") || strings.Contains(err.Error(), "withdrawn") {
		t.Errorf("withdrawn: %v", err)
	}
	if _, err := src.Fetch(context.Background(), time.Time{}); err != nil {
		t.Errorf("after a new token: %v", err)
	}
}

func TestGoogleType(t *testing.T) {
	gmail := Settings{"server": "imap.gmail.com", "username": "a", "client_id": "i", "client_secret": "s"}
	with := func(k, v string) Settings {
		s := imapType.WithDefaults(gmail)
		s[k] = v
		return s
	}
	for _, c := range []struct {
		set        Settings
		ok, signIn bool
	}{
		{with("refresh_token", ""), true, true}, // saves before the first sign-in
		{with("password", "p"), true, true},
		{with("client_id", ""), false, false},
		{with("client_secret", ""), false, false},
		{with("server", "outlook.office365.com"), false, false},
		{with("token_command", "sh token.sh"), true, false}, // it goes first
	} {
		src, err := imapType.New(c.set)
		if (err == nil) != c.ok {
			t.Errorf("%v: %v", c.set, err)
			continue
		}
		if _, can := SignInerOf(src); can != c.signIn {
			t.Errorf("%v: can sign in = %v", c.set, can)
		}
	}
}
