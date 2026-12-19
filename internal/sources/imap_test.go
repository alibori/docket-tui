package sources

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-sasl"

	"github.com/alibori/docket-tui/internal/model"
)

// fakeIMAP serves mails (oldest first, an hour apart, the last one just now)
// from memory over TLS, and returns a source for them.
func fakeIMAP(t *testing.T, startTLS bool, mails ...string) (IMAP, *imapmemserver.User) {
	t.Helper()
	user := imapmemserver.NewUser("ana", "app-password")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	for i, m := range mails {
		raw := strings.NewReader(strings.ReplaceAll(m, "\n", "\r\n"))
		at := time.Now().Add(-time.Duration(len(mails)-1-i) * time.Hour)
		if _, err := user.Append("INBOX", raw, &imap.AppendOptions{Time: at}); err != nil {
			t.Fatal(err)
		}
	}
	mem := imapmemserver.New()
	mem.AddUser(user)

	web := httptest.NewTLSServer(nil) // only for its certificate
	web.Close()
	conf := &tls.Config{Certificates: web.TLS.Certificates}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return oauthSession{mem.NewSession()}, nil, nil
		},
		TLSConfig: conf,
		Logger:    log.New(io.Discard, "", 0),
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if !startTLS {
		ln = tls.NewListener(ln, conf)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())
	return IMAP{Addr: addr, StartTLS: startTLS, User: "ana", Password: "app-password", Mailbox: "INBOX", Days: 7,
		TLS: &tls.Config{RootCAs: roots}}, user
}

// oauthSession also takes XOAUTH2, with the token "good.token".
type oauthSession struct{ imapserver.Session }

func (oauthSession) AuthenticateMechanisms() []string { return []string{"XOAUTH2"} }

func (s oauthSession) Authenticate(mech string) (sasl.Server, error) {
	if mech != "XOAUTH2" {
		return nil, errors.New("unsupported mechanism")
	}
	return oauthServer{s}, nil
}

type oauthServer struct{ s oauthSession }

func (o oauthServer) Next(resp []byte) ([]byte, bool, error) {
	switch string(resp) {
	case "": // no initial response yet: ask for it
		return nil, false, nil
	case "user=ana\x01auth=Bearer good.token\x01\x01":
		return nil, true, o.s.Login("ana", "app-password")
	}
	return []byte(`{"status":"400"}`), false, nil // as Gmail and Microsoft do
}

const plainMail = `From: =?iso-8859-1?Q?Jos=E9?= <jose@example.com>
To: Ana <ana@example.com>, bo@example.com
Subject: =?utf-8?Q?Caf=C3=A9_on_Friday=3F?=
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

Caf=E9 at ten?=1B[31m
`

const richMail = `From: shop@example.com
To: ana@example.com
Subject: Your order
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/html; charset=utf-8

<html><head><style>p{color:red}</style></head><body><p>Hello&nbsp;<b>Ana</b></p><p>Total: 5 &euro;</p></body></html>
--b
Content-Type: application/pdf
Content-Disposition: attachment; filename="invoice.pdf"

JVBERi0=
--b--
`

func TestIMAP(t *testing.T) {
	ctx := context.Background()
	for _, startTLS := range []bool{false, true} {
		src, _ := fakeIMAP(t, startTLS, plainMail, richMail)
		items, err := src.Fetch(ctx, time.Time{})
		if err != nil || len(items) != 2 {
			t.Fatalf("starttls %v: %+v, %v", startTLS, items, err)
		}
		rich, plain := items[0], items[1] // newest first
		if plain.Title != "Café on Friday?" || plain.Kind != model.KindMessage || plain.Detail != "From: José <jose@example.com>\nSubject: Café on Friday?" ||
			plain.Ref == "" || plain.ID != plain.Ref || plain.Inferred || plain.UpdatedAt.IsZero() {
			t.Errorf("plain = %+v", plain)
		}

		d, err := src.Details(ctx, plain.Ref)
		if err != nil || len(d.Comments) != 1 {
			t.Fatalf("details: %+v, %v", d, err)
		}
		if c := d.Comments[0]; c.Text != "To: Ana <ana@example.com>, bo@example.com\n\nCafé at ten?[31m" || c.Author != "José <jose@example.com>" || !c.Unread {
			t.Errorf("plain text = %+v", c)
		}
		d, err = src.Details(ctx, rich.Ref)
		if err != nil || d.Comments[0].Text != "To: ana@example.com\n\nHello Ana\nTotal: 5 €\n\nAttached: invoice.pdf" {
			t.Errorf("html = %+v, %v", d, err)
		}

		// Reading marked nothing read; I marks only that one.
		if items, _ := src.Fetch(ctx, time.Time{}); len(items) != 2 {
			t.Fatalf("after reading: %d unread, want 2", len(items))
		}
		if err := src.MarkRead(ctx, plain.Ref); err != nil {
			t.Fatal(err)
		}
		if items, _ := src.Fetch(ctx, time.Time{}); len(items) != 1 || items[0].ID != rich.ID {
			t.Errorf("after marking one read: %+v", items)
		}
	}
}

func TestIMAPErrors(t *testing.T) {
	ctx := context.Background()
	src, _ := fakeIMAP(t, false, plainMail)
	items, err := src.Fetch(ctx, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	bad := src
	bad.Password = "wrong"
	if _, err := bad.Fetch(ctx, time.Time{}); err == nil || !strings.Contains(err.Error(), "app password") {
		t.Errorf("wrong password: %v", err)
	}
	bad = src
	bad.Mailbox = "Nope"
	if _, err := bad.Fetch(ctx, time.Time{}); err == nil || !strings.Contains(err.Error(), `"Nope"`) {
		t.Errorf("no such mailbox: %v", err)
	}
	bad = src
	bad.TLS = nil // the system doesn't know the test certificate
	var unknown x509.UnknownAuthorityError
	if _, err := bad.Fetch(ctx, time.Time{}); !errors.As(err, &unknown) {
		t.Errorf("untrusted certificate: %v", err)
	}

	// A UID from before the mailbox was rebuilt may be another mail now.
	_, uid, _ := strings.Cut(items[0].Ref, ".")
	for _, ref := range []string{"999999." + uid, uid, "", items[0].Ref + "x", items[0].Ref + ",1:*"} {
		if err := src.MarkRead(ctx, ref); err == nil {
			t.Errorf("ref %q accepted", ref)
		}
	}
	if items, _ := src.Fetch(ctx, time.Time{}); len(items) != 1 {
		t.Error("a refused ref marked mail read")
	}
}

// A token command replaces the password; what it prints never gets into an
// error.
func TestIMAPToken(t *testing.T) {
	script := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n[ \"$1\" != fail ] || { echo 'sign in again' >&2; exit 1; }\nprintf '%b\\n' \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	src, _ := fakeIMAP(t, false, plainMail)
	src.Password = ""
	for out, want := range map[string]string{
		"good.token":           "",
		"old.token":            "refused the token",
		"fail":                 "sign in again",
		`good.token\001x`:      "nothing else",
		`Token:\ngood.token`:   "nothing else",
		`{"token":"good.one"}`: "nothing else",
	} {
		src.Token = program{Path: script, Args: []string{out}}
		items, err := src.Fetch(context.Background(), time.Time{})
		switch {
		case want == "" && (err != nil || len(items) != 1):
			t.Errorf("%q: %+v, %v", out, items, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: err = %v, want %q", out, err, want)
		case err != nil && (strings.Contains(err.Error(), "good") || strings.Contains(err.Error(), "old.token")):
			t.Errorf("%q: the token is in the error: %v", out, err)
		}
	}
}

// A server that accepts and says nothing is dropped when docket quits.
func TestIMAPStops(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for _, startTLS := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		start := time.Now()
		src := IMAP{Addr: ln.Addr().String(), StartTLS: startTLS, User: "a", Password: "b", Mailbox: "INBOX"}
		if _, err := src.Fetch(ctx, time.Time{}); !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
			t.Errorf("starttls %v: %v after %v", startTLS, err, time.Since(start))
		}
	}
}

// A mail cut short by the size limit still shows the text that came.
func TestMailTextCut(t *testing.T) {
	raw := strings.ReplaceAll(richMail, "\n", "\r\n")
	if got := mailText([]byte(raw[:strings.Index(raw, "JVBE")+3])); !strings.Contains(got, "Hello Ana") {
		t.Errorf("cut mail = %q", got)
	}
	if got := mailText(nil); got == "" {
		t.Error("an empty mail shows nothing at all")
	}
}

func TestIMAPType(t *testing.T) {
	for _, c := range []struct {
		set Settings
		ok  bool
	}{
		{Settings{}, false},
		{Settings{"password": "b"}, true},
		{Settings{"token_command": "sh token.sh"}, true},
		{Settings{"token_command": "no-such-program-docket"}, false},
	} {
		c.set["server"], c.set["username"] = "imap.example.com", "a"
		if _, err := imapType.New(imapType.WithDefaults(c.set), Env{}); (err == nil) != c.ok {
			t.Errorf("%v: %v", c.set, err)
		}
	}
	for server, want := range map[string]string{
		"imap.example.com":         "imap.example.com:993",
		"imap.example.com:143":     "imap.example.com:143",
		"https://imap.example.com": "", "imap.example.com:mail": "", "imap example": "", ":993": "", "x:0": "",
	} {
		src, err := imapType.New(imapType.WithDefaults(Settings{"server": server, "username": "a", "password": "b"}), Env{})
		if (err == nil) != (want != "") {
			t.Errorf("%q: %v", server, err)
			continue
		}
		if err == nil {
			if s := src.(IMAP); s.Addr != want || s.StartTLS != strings.HasSuffix(want, ":143") || s.Mailbox != "INBOX" || s.Days != DefaultMailDays {
				t.Errorf("%q built %+v", server, s)
			}
		}
	}
}
