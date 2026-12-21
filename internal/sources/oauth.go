package sources

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/alibori/docket-tui/internal/model"
)

// RefreshToken is the key of the secret a browser sign-in ends with. docket
// saves it itself: it isn't in the form.
const RefreshToken = "refresh_token"

const (
	googleIMAP    = "imap.gmail.com"
	googleScope   = "https://mail.google.com/" // the only one IMAP takes
	signInTimeout = 5 * time.Minute            // a blocked app never comes back from the browser
)

// SignIner is implemented by sources one signs in to with the browser.
type SignIner interface {
	// SignIn starts waiting for the browser, which the caller sends to url.
	// wait returns the token to save as RefreshToken. Both end with ctx.
	SignIn(ctx context.Context) (url string, wait func() (refreshToken string, err error), err error)
}

// SignInerOf is src as a SignIner, if its settings use a browser sign-in.
func SignInerOf(src Source) (SignIner, bool) {
	if s, ok := src.(IMAP); ok && s.OAuth == nil {
		return nil, false
	}
	s, ok := src.(SignIner)
	return s, ok
}

// SignIn signs in to Google with the browser.
func (s IMAP) SignIn(ctx context.Context) (string, func() (string, error), error) {
	return s.OAuth.signIn(ctx)
}

// googleOAuth signs in to Gmail as an app the user registered with Google:
// docket has none of its own (see the README's design decisions).
type googleOAuth struct {
	User, ClientID, ClientSecret string
	RefreshToken                 string // "" until signed in
	authURL, tokenURL            string // Google's, except in tests

	mu      sync.Mutex // held while renewing, so syncs at the same time share one
	token   string     // the current access token, kept in memory only
	expires time.Time
}

func newGoogleOAuth(user, id, secret, refresh string) *googleOAuth {
	return &googleOAuth{User: user, ClientID: id, ClientSecret: secret, RefreshToken: refresh,
		authURL: "https://accounts.google.com/o/oauth2/v2/auth", tokenURL: "https://oauth2.googleapis.com/token"}
}

// signIn listens on this computer only, for the browser to bring back
// Google's answer. The random state proves that the answer is to this
// sign-in, and the verifier (PKCE) that it is docket who redeems its code.
func (g *googleOAuth) signIn(ctx context.Context) (string, func() (string, error), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("can't wait for the browser: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	state, verifier := rand.Text(), rand.Text()+rand.Text() // PKCE wants 43 characters or more
	answer := make(chan url.Values, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("state") != state || (q.Get("code") == "" && q.Get("error") == "") {
			http.Error(w, "This is not an answer to docket's sign-in.", http.StatusBadRequest)
			return
		}
		select {
		case answer <- q:
		default: // it has one already
		}
		_, _ = io.WriteString(w, "docket has Google's answer. You can close this page and go back to docket.\n")
	})}
	go func() { _ = srv.Serve(ln) }()
	context.AfterFunc(ctx, func() { _ = srv.Close() }) // also when wait is never called

	back := "http://" + ln.Addr().String()
	challenge := sha256.Sum256([]byte(verifier))
	page := g.authURL + "?" + url.Values{
		"client_id": {g.ClientID}, "redirect_uri": {back}, "response_type": {"code"}, "scope": {googleScope},
		"state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
		"login_hint":  {g.User},
		"access_type": {"offline"}, "prompt": {"consent"}, // or a second sign-in gets no refresh token
	}.Encode()

	return page, func() (string, error) {
		defer cancel()
		var q url.Values
		select {
		case q = <-answer:
		case <-ctx.Done():
			_ = srv.Close()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", errors.New("no answer from the browser: if Google showed an error there, your company may have to allow this client ID")
			}
			return "", ctx.Err()
		}
		// Let the page reach the browser, then stop listening.
		bye, done := context.WithTimeout(ctx, time.Second)
		_ = srv.Shutdown(bye)
		done()
		_ = srv.Close()
		if e := q.Get("error"); e != "" {
			return "", fmt.Errorf("the Google sign-in was refused (%s)", model.ClipRunes(model.Clean(e, false), 100))
		}
		t, err := g.ask(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")},
			"code_verifier": {verifier}, "redirect_uri": {back}})
		if err != nil {
			return "", err
		}
		if t.Refresh == "" {
			return "", errors.New("google gave no lasting sign-in: check that the client ID is of type \"Desktop app\"")
		}
		return t.Refresh, nil
	}, nil
}

var errSignIn = errors.New("sign in to Google: press s, select this source and press o")

// accessToken is a token to log in with, renewed when it is about to expire.
func (g *googleOAuth) accessToken(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.token != "" && time.Until(g.expires) > time.Minute {
		return g.token, nil
	}
	if g.RefreshToken == "" {
		return "", errSignIn
	}
	t, err := g.ask(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.RefreshToken}})
	if err != nil {
		return "", err
	}
	g.token, g.expires = t.Access, time.Now().Add(time.Duration(t.ExpiresIn)*time.Second)
	return g.token, nil
}

// forget drops an access token the mail server turned down, so that the
// next try asks for a new one.
func (g *googleOAuth) forget(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.token == token {
		g.token = ""
	}
}

type googleTokens struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ExpiresIn int    `json:"expires_in"`
}

// ask sends form to Google's token service. Its errors never hold what was
// sent, nor an answer that may have tokens in it.
func (g *googleOAuth) ask(ctx context.Context, form url.Values) (t googleTokens, err error) {
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()
	form.Set("client_id", g.ClientID)
	form.Set("client_secret", g.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return t, fmt.Errorf("can't reach Google to sign in: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return t, fmt.Errorf("can't read Google's answer: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Code string `json:"error"`
			Text string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &e) // not JSON: the status says enough
		switch e.Code {
		case "invalid_grant":
			return t, fmt.Errorf("the Google sign-in has expired or was withdrawn: %w", errSignIn)
		case "invalid_client":
			return t, errors.New("google doesn't know this client ID and secret: check them in the source's settings")
		}
		return t, fmt.Errorf("google refused the sign-in: %s", model.ClipRunes(model.Clean(cmp.Or(e.Text, e.Code, res.Status), false), 300))
	}
	if json.Unmarshal(body, &t) != nil || !accessTokenChars.MatchString(t.Access) {
		return googleTokens{}, errors.New("google's answer has no usable token")
	}
	return t, nil
}
