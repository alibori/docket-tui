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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-sasl"

	"github.com/alibori/docket-tui/internal/model"
)

// fakeIMAP serves mails (oldest first, an hour apart, the last one just now)
// from memory over TLS, and returns a source for them.
func fakeIMAP(t *testing.T, startTLS bool, mails ...string) (IMAP, *fakeUser) {
	t.Helper()
	return fakeIMAPWith(t, startTLS, []imap.Cap{imap.CapMove, imap.CapUIDPlus, imap.CapListExtended, imap.CapSpecialUse}, mails...)
}

// fakeIMAPWith is fakeIMAP on a server with only these extensions.
func fakeIMAPWith(t *testing.T, startTLS bool, extensions []imap.Cap, mails ...string) (IMAP, *fakeUser) {
	t.Helper()
	caps := imap.CapSet{imap.CapIMAP4rev1: {}}
	for _, c := range extensions {
		caps[c] = struct{}{}
	}
	user := &fakeUser{User: imapmemserver.NewUser("ana", "app-password"), roles: map[string][]imap.MailboxAttr{"INBOX": nil}}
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
	mem.AddUser(user.User)

	web := httptest.NewTLSServer(nil) // only for its certificate
	web.Close()
	conf := &tls.Config{Certificates: web.TLS.Certificates}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return oauthSession{mem.NewSession().(imapserver.SessionIMAP4rev2), user}, nil, nil
		},
		Caps:      caps,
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
type oauthSession struct {
	imapserver.SessionIMAP4rev2
	user *fakeUser
}

// fakeUser also has its folders' roles, which imapmemserver forgets.
type fakeUser struct {
	*imapmemserver.User
	roles map[string][]imap.MailboxAttr
	// headerSearches counts searches by header, which Gmail answers slowly;
	// failHeaders makes them fail.
	headerSearches atomic.Int32
	failHeaders    atomic.Bool
}

func (s oauthSession) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	if byHeader(criteria) {
		s.user.headerSearches.Add(1)
		if s.user.failHeaders.Load() {
			return nil, errors.New("search failed")
		}
	}
	return s.SessionIMAP4rev2.Search(kind, criteria, options)
}

// byHeader tells whether a search looks at a header.
func byHeader(c *imap.SearchCriteria) bool {
	if len(c.Header) > 0 {
		return true
	}
	for _, or := range c.Or {
		if byHeader(&or[0]) || byHeader(&or[1]) {
			return true
		}
	}
	return slices.ContainsFunc(c.Not, func(n imap.SearchCriteria) bool { return byHeader(&n) })
}

func (s oauthSession) List(w *imapserver.ListWriter, _ string, _ []string, options *imap.ListOptions) error {
	for name, role := range s.user.roles {
		data := imap.ListData{Mailbox: name, Delim: '/'}
		if options.ReturnSpecialUse {
			data.Attrs = role
		}
		if err := w.WriteList(&data); err != nil {
			return err
		}
	}
	return nil
}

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

// folder makes a mailbox, with a role if it has one.
func folder(t *testing.T, user *fakeUser, name string, role ...imap.MailboxAttr) {
	t.Helper()
	if err := user.Create(name, nil); err != nil {
		t.Fatal(err)
	}
	user.roles[name] = role
}

// subjects are the subjects of all the mail in a mailbox, sorted.
func subjects(t *testing.T, src IMAP, mailbox string) string {
	t.Helper()
	src.Mailbox = mailbox
	items, err := src.Fetch(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// refOf is the ref of the listed mail with that subject.
func refOf(t *testing.T, src IMAP, subject string) string {
	t.Helper()
	items, err := src.Fetch(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Title == subject {
			return it.Ref
		}
	}
	t.Fatalf("no mail %q", subject)
	return ""
}

// Delete moves only that mail, to the server's trash whatever its name.
func TestIMAPDelete(t *testing.T) {
	ctx := context.Background()
	src, user := fakeIMAP(t, false, plainMail, richMail)
	ref := refOf(t, src, "Your order")
	if err := src.Delete(ctx, ref); err == nil || !strings.Contains(err.Error(), "trash") {
		t.Errorf("no trash folder: %v", err)
	}
	folder(t, user, "Papelera", imap.MailboxAttrTrash)
	if err := src.Delete(ctx, "999999.1"); err == nil || !strings.Contains(err.Error(), "rebuilt") {
		t.Errorf("stale ref: %v", err)
	}
	if got := subjects(t, src, "INBOX"); got != "Café on Friday?, Your order" {
		t.Fatalf("a refused delete changed the inbox: %s", got)
	}
	if err := src.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if in, trash := subjects(t, src, "INBOX"), mailCount(t, src, "Papelera"); in != "Café on Friday?" || trash != 1 {
		t.Errorf("inbox %q, %d in the trash", in, trash)
	}
	if unread := subjects(t, src, "Papelera"); unread != "" {
		t.Errorf("unread in the trash: %s", unread)
	}

	// No roles: a folder called Trash will do. UIDPLUS alone is enough to move.
	src, user = fakeIMAPWith(t, false, []imap.Cap{imap.CapUIDPlus}, plainMail)
	folder(t, user, "Trash")
	if err := src.Delete(ctx, refOf(t, src, "Café on Friday?")); err != nil || mailCount(t, src, "Trash") != 1 {
		t.Errorf("by name: %v", err)
	}

	// Without MOVE and UIDPLUS, expunging would purge other deleted mail too.
	src, user = fakeIMAPWith(t, false, nil, plainMail)
	folder(t, user, "Trash")
	if err := src.Delete(ctx, refOf(t, src, "Café on Friday?")); err == nil || subjects(t, src, "INBOX") == "" || mailCount(t, src, "Trash") != 0 {
		t.Errorf("unsafe move: %v", err)
	}
}

// threadMail is a mail with the headers that link a thread.
func threadMail(subject, id, extra string) string {
	return "From: Bo <bo@example.com>\nTo: ana@example.com\nSubject: " + subject + "\nMessage-ID: <" + id + ">\n" + extra + "\nHello\nthere\n"
}

// A draft answers the sender, threaded to the mail, and is only saved.
func TestIMAPDraft(t *testing.T) {
	ctx := context.Background()
	src, user := fakeIMAP(t, false, threadMail("Plan", "b@x", "Reply-To: Team <team@example.com>\nReferences: <a@x>\n"))
	ref := refOf(t, src, "Plan")
	quote, err := src.Quote(ctx, ref)
	if err != nil || !strings.Contains(quote, "Bo <bo@example.com> wrote:\n> Hello\n> there") {
		t.Errorf("quote = %q, %v", quote, err)
	}
	if _, err := src.Draft(ctx, ref, "Sí"); err == nil || !strings.Contains(err.Error(), "drafts") {
		t.Errorf("no drafts folder: %v", err)
	}
	folder(t, user, "Borradores", imap.MailboxAttrDrafts)
	d, err := src.Draft(ctx, ref, "Sí, claro\n"+quote)
	if err != nil || d.To != "Team <team@example.com>" || !strings.HasPrefix(d.Body, "Sí, claro") {
		t.Fatalf("draft = %+v, %v", d, err)
	}

	box := src
	box.Mailbox = "Borradores"
	err = box.in(ctx, true, func(c *imapclient.Client, _ uint32) error {
		msgs, err := c.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{Flags: true, BodySection: []*imap.FetchItemBodySection{{Peek: true}}}).Collect()
		if err != nil || len(msgs) != 1 {
			t.Fatalf("saved: %d, %v", len(msgs), err)
		}
		raw := msgs[0].BodySection[0].Bytes
		if !slices.Contains(msgs[0].Flags, imap.FlagDraft) {
			t.Errorf("flags = %v", msgs[0].Flags)
		}
		for _, want := range []string{"Subject: Re: Plan\r\n", "<team@example.com>", "In-Reply-To: <b@x>\r\n", "References: <a@x> <b@x>\r\n"} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("no %q in\n%s", want, raw)
			}
		}
		if text := mailText(raw); !strings.HasPrefix(text, "Sí, claro\n") || !strings.Contains(text, "> there") {
			t.Errorf("text = %q", text)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A label goes on every mail of the thread and no other; only the user's own
// labels can be used, since copying to a system folder does more than label.
func TestIMAPLabel(t *testing.T) {
	ctx := context.Background()
	src, user := fakeIMAP(t, false,
		threadMail("One", "a@x", ""),
		threadMail("Two", "b@x", "In-Reply-To: <a@x>\nReferences: <a@x>\n"),
		threadMail("Three", "c@x", "In-Reply-To: <b@x>\nReferences: <a@x> <b@x>\n"),
		threadMail("Other", "aa@x", "")) // contains a@x, but isn't it
	folder(t, user, "Work")
	folder(t, user, "Bin", imap.MailboxAttrTrash)
	folder(t, user, "[Gmail]/Odd")
	ref := refOf(t, src, "Three (3)")
	if _, ok := LabelerOf(src); ok {
		t.Error("a server without labels offers them")
	}
	if err := src.Label(ctx, ref, "Work"); err == nil || subjects(t, src, "Work") != "" {
		t.Errorf("labelled on another server: %v", err)
	}
	src.Gmail = true
	for _, name := range []string{"Nope", "INBOX", "inbox", "Bin", "[Gmail]/Odd", ""} {
		if err := src.Label(ctx, ref, name); err == nil || !strings.Contains(err.Error(), "label") {
			t.Errorf("label %q: %v", name, err)
		}
	}
	if err := src.Label(ctx, ref, "work"); err != nil {
		t.Fatal(err)
	}
	if got := mailCount(t, src, "Work"); got != 3 {
		t.Errorf("labelled: %d mails", got)
	}
	if got := subjects(t, src, "INBOX"); got != "Other, Three (3)" {
		t.Errorf("inbox after: %s", got)
	}
}

// threadMails are a read mail, two unread replies to it (linked only through
// it) and an unrelated unread mail, oldest first.
var threadMails = []string{
	threadMail("Plan", "a@x", ""),
	threadMail("Re: Plan", "b@x", "In-Reply-To: <a@x>\nReferences: <a@x>\n"),
	threadMail("Other", "aa@x", ""),
	threadMail("Re: Plan", "c@x", "In-Reply-To: <a@x>\nReferences: <a@x>\n"),
}

// fakeThread serves threadMails, the first one read.
func fakeThread(t *testing.T) (IMAP, *fakeUser) {
	t.Helper()
	src, user := fakeIMAP(t, false, threadMails...)
	err := src.in(context.Background(), false, func(c *imapclient.Client, _ uint32) error {
		return c.Store(imap.UIDSetNum(1), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	return src, user
}

// mailCount is how many mails, read or not, a mailbox holds.
func mailCount(t *testing.T, src IMAP, mailbox string) int {
	t.Helper()
	src.Mailbox = mailbox
	n := 0
	err := src.in(context.Background(), true, func(c *imapclient.Client, _ uint32) error {
		found, err := c.UIDSearch(&imap.SearchCriteria{}, nil).Wait()
		n = len(found.AllUIDs())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Unread mails of one thread are one item, as in Gmail; its details show the
// whole thread, and I and # act on all of it.
func TestIMAPThreads(t *testing.T) {
	ctx := context.Background()
	src, user := fakeThread(t)
	items, err := src.Fetch(ctx, time.Time{})
	if err != nil || len(items) != 2 {
		t.Fatalf("items = %+v, %v", items, err)
	}
	thread := items[0] // its newest mail is the newest of all
	if thread.Title != "Re: Plan (2)" || thread.Ref != refOf(t, src, "Re: Plan (2)") || !strings.HasSuffix(thread.Ref, ".4") ||
		thread.Detail != "From: Bo <bo@example.com>\nSubject: Re: Plan" || items[1].Title != "Other" {
		t.Errorf("items = %+v", items)
	}

	d, err := src.Details(ctx, thread.Ref)
	if err != nil || len(d.Comments) != 3 || d.Total != 3 {
		t.Fatalf("details = %+v, %v", d, err)
	}
	if c := d.Comments; c[0].Unread || !c[1].Unread || !c[2].Unread || !c[0].When.Before(c[2].When) {
		t.Errorf("thread = %+v", c)
	}
	if quote, err := src.Quote(ctx, thread.Ref); err != nil || strings.Count(quote, "wrote:") != 1 {
		t.Errorf("quote = %q, %v", quote, err)
	}

	user.headerSearches.Store(0)
	if err := src.MarkRead(ctx, thread.Ref); err != nil {
		t.Fatal(err)
	}
	if n := user.headerSearches.Load(); n != 0 {
		t.Errorf("I made %d searches by header, which take Gmail long", n)
	}
	if got := subjects(t, src, "INBOX"); got != "Other" {
		t.Errorf("after I: %s", got)
	}

	src, user = fakeThread(t)
	folder(t, user, "Trash", imap.MailboxAttrTrash)
	if err := src.Delete(ctx, refOf(t, src, "Re: Plan (2)")); err != nil {
		t.Fatal(err)
	}
	if in, trash := mailCount(t, src, "INBOX"), mailCount(t, src, "Trash"); in != 1 || trash != 3 {
		t.Errorf("after #: %d in the inbox, %d in the trash", in, trash)
	}
	if unread := subjects(t, src, "Trash"); unread != "" {
		t.Errorf("after #: unread in the trash: %s", unread)
	}
}

// A thread is looked for in one search, however many mails a reply names:
// Gmail reads the whole mailbox for each one. When that search fails, the
// details still show the mail.
func TestIMAPThreadSearch(t *testing.T) {
	ctx := context.Background()
	src, user := fakeIMAP(t, false,
		threadMail("One", "a@x", ""),
		threadMail("Two", "b@x", "References: <a@x>\n"),
		threadMail("Three", "c@x", "References: <a@x> <b@x>\n"),
		threadMail("Re: One", "d@x", "References: <a@x> <b@x> <c@x> <gone1@x> <gone2@x>\n"))
	ref := refOf(t, src, "Re: One (4)")
	user.headerSearches.Store(0)
	if d, err := src.Details(ctx, ref); err != nil || len(d.Comments) != 4 {
		t.Fatalf("details = %+v, %v", d, err)
	}
	if n := user.headerSearches.Load(); n != 1 {
		t.Errorf("%d searches for the thread, want 1", n)
	}

	user.failHeaders.Store(true)
	d, err := src.Details(ctx, ref)
	if err != nil || len(d.Comments) != 1 || !strings.Contains(d.Comments[0].Text, "Hello") {
		t.Errorf("details without the thread = %+v, %v", d, err)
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

// Mail is shown as text whatever its sender calls it: no tags, no style sheets.
func TestMailTextHTML(t *testing.T) {
	const page = "<html><body><p>Hello <b>Ana</b></p></body></html>"
	both := func(plain, rich string) string {
		return "multipart/alternative; boundary=b\n\n--b\nContent-Type: text/plain\n\n" + plain +
			"\n--b\nContent-Type: text/html\n\n" + rich + "\n--b--\n"
	}
	long := "https://click.example.com/" + strings.Repeat("a", 60)
	for _, c := range []struct{ name, mail, want string }{
		{"called plain", "text/plain\n\n" + page, "Hello Ana"},
		{"tags in the plain part", both("Hello<br>Ana", page), "Hello Ana"},
		{"plain part first", both("Hi Ana", page), "Hi Ana"},
		{"addresses dumped in the plain part", both("Digest\n["+long+".png]\n\nManual\n["+long+"]", "<p>Digest<img src=x></p><a href=\""+long+"\">Manual</a>"), "Digest\nManual (click.example.com)"},
		{"address typed in the plain part", both("Reset it: "+long, "<a href=\""+long+"\">Reset it</a>"), "Reset it: " + long},
		{"dumped address, and a short HTML footer", both("Please read the whole manual ["+long+"]", "<p>List</p>"), "Please read the whole manual [" + long + "]"},
		{"code in a plain mail", "text/plain\n\nClose it with </div> there", "Close it with </div> there"},
		{"code, and a short HTML footer", both("Please close the open tag with </div> there", "<p>List</p>"), "Please close the open tag with </div> there"},
		{"address in a plain mail", "text/plain\n\n<p@example.com> wrote", "<p@example.com> wrote"},
		{"> in an attribute", "text/html\n\n<p>Hi <img alt=\"a > b\" src=x>there</p>", "Hi there"},
		{"cut in a tag", "text/html\n\n<p>Hi</p><a href=\"https://x.com/aa", "Hi"},
		{"cut in a style", "text/html\n\n<p>Hi</p><style>p{color:red}", "Hi"},
		{"noscript", "text/html\n\n<p>Hi</p><noscript><p>there</p></noscript>", "Hi\nthere"},
		{"escaped", "text/html\n\n<p>use &lt;b&gt;</p>", "use <b>"},
		{"blank lines", "text/html\n\n<div>a</div>\n<div><br></div>\n<p>b</p><p>&nbsp;</p><p>c<br>d</p>", "a\n\nb\n\nc\nd"},
		{"list", "text/html\n\n<ul>\n<li>One</li>\n<li><p>Two</p></li></ul>", "• One\n• Two"},
		{"cells", "text/html\n\n<table><tr><td>Total</td><td>5</td></tr><tr><td>Tax</td><td>1</td></tr></table>", "Total 5\nTax 1"},
		{"link", "text/html\n\n<a href=\"https://x.com/pay\">Pay now</a>.", "Pay now (https://x.com/pay)."},
		{"long link", "text/html\n\n<a href=\"" + long + "\">Pay now</a>", "Pay now (click.example.com)"},
		{"link that shows its address", "text/html\n\n<a href=\"https://x.com/\">x.com</a>", "x.com"},
		{"link that shows another address", "text/html\n\n<a href=\"https://evil.com/?bank.com\">bank.com</a>", "bank.com (https://evil.com/?bank.com)"},
		{"links without text or site", "text/html\n\n<a href=\"https://x.com\"><img src=x></a><a href=\"mailto:a@x.com\">Ana</a>", "Ana"},
		{"hidden", "text/html\n\n<div style=\"DISPLAY: none\">Preview</div><p>Hi&zwnj;&nbsp;&#847;&zwnj;&nbsp;&#847;</p>", "Hi"},
		{"nothing to show", "text/html\n\n<img src=x>", "This mail has no text."},
	} {
		raw := strings.ReplaceAll("From: a@x.com\nMIME-Version: 1.0\nContent-Type: "+c.mail, "\n", "\r\n")
		if got := mailText([]byte(raw)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := mailText([]byte("From: a@x.com\r\n\r\n" + page)); got != "Hello Ana" {
		t.Errorf("no type: %q", got)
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
		if _, err := imapType.New(imapType.WithDefaults(c.set)); (err == nil) != c.ok {
			t.Errorf("%v: %v", c.set, err)
		}
	}
	for server, gmail := range map[string]bool{"imap.gmail.com": true, "IMAP.gmail.com:993": true, "imap.example.com": false} {
		src, err := imapType.New(imapType.WithDefaults(Settings{"server": server, "username": "a", "password": "b"}))
		if err != nil || src.(IMAP).Gmail != gmail {
			t.Errorf("%s: %+v, %v", server, src, err)
		}
	}
	for server, want := range map[string]string{
		"imap.example.com":         "imap.example.com:993",
		"imap.example.com:143":     "imap.example.com:143",
		"https://imap.example.com": "", "imap.example.com:mail": "", "imap example": "", ":993": "", "x:0": "",
	} {
		src, err := imapType.New(imapType.WithDefaults(Settings{"server": server, "username": "a", "password": "b"}))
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
