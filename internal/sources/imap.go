package sources

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"

	"github.com/alibori/docket-tui/internal/model"
)

// IMAP lists the unread mail of one mailbox on any IMAP server. Reading it
// never marks it read; only MarkRead changes anything.
type IMAP struct {
	Addr           string // host:port
	StartTLS       bool   // upgrade a plain connection, else TLS from the start
	User, Password string
	Token          program      // prints an OAuth access token, used instead of Password
	OAuth          *googleOAuth // a browser sign-in, used instead of Password; nil = none
	Mailbox        string
	Days           int         // how far back to look; 0 = no limit
	TLS            *tls.Config // nil except in tests
}

const (
	imapTimeout  = time.Minute
	tokenTimeout = 30 * time.Second // the token program may ask its provider for a new one
	maxMails     = 100              // the newest ones; more is a mailbox, not an inbox
	maxMailRead  = 1 << 20          // bytes read of one mail: its text comes before attachments
)

// connect logs in and opens the mailbox. done closes the connection; it
// also closes when ctx ends, which is what stops a command in progress,
// since the library's calls take no context.
// ponytail: one connection per call; keep one open if a server limits logins.
func (s IMAP) connect(ctx context.Context, readOnly bool) (c *imapclient.Client, uidValidity uint32, done func(), err error) {
	host, _, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return nil, 0, nil, err
	}
	token := ""
	if s.Token.Path != "" {
		if token, err = s.accessToken(ctx); err != nil {
			return nil, 0, nil, err
		}
	} else if s.OAuth != nil {
		if token, err = s.OAuth.accessToken(ctx); err != nil {
			return nil, 0, nil, err
		}
	}
	conf := &tls.Config{}
	if s.TLS != nil {
		conf = s.TLS.Clone()
	}
	conf.ServerName = host
	opts := &imapclient.Options{TLSConfig: conf, WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}}

	var conn net.Conn
	if s.StartTLS {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", s.Addr)
	} else {
		conn, err = (&tls.Dialer{Config: conf}).DialContext(ctx, "tcp", s.Addr)
	}
	if err != nil {
		return nil, 0, nil, fmt.Errorf("can't connect to the mail server: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	hangUp := func() { stop(); _ = conn.Close() }
	defer func() { // not done: the returns below set it to nil
		if err != nil {
			hangUp()
		}
	}()
	if s.StartTLS {
		if c, err = imapclient.NewStartTLS(conn, opts); err != nil {
			return nil, 0, nil, fmt.Errorf("the mail server offers no encryption on this port: %w", err)
		}
	} else {
		c = imapclient.New(conn, opts)
	}
	if token != "" {
		if err = c.Authenticate(xoauth2{s.User, token}); err != nil {
			if s.Token.Path == "" { // so it is OAuth's
				s.OAuth.forget(token)
				return nil, 0, nil, fmt.Errorf("gmail refused the sign-in: check that IMAP is allowed for %s, or sign in again as that user (press s, select this source and press o): %w", s.User, err)
			}
			return nil, 0, nil, fmt.Errorf("the mail server refused the token: check the username and the token command: %w", err)
		}
	} else if err = c.Login(s.User, s.Password).Wait(); err != nil {
		return nil, 0, nil, fmt.Errorf("the mail server refused the login (many need an app password, not your own): %w", err)
	}
	box, err := c.Select(s.Mailbox, &imap.SelectOptions{ReadOnly: readOnly}).Wait()
	if err != nil {
		return nil, 0, nil, fmt.Errorf("can't open the mailbox %q: %w", s.Mailbox, err)
	}
	return c, box.UIDValidity, hangUp, nil
}

// accessToken asks the token program for a token. It runs for every
// connection: the program is what knows when a token has expired.
func (s IMAP) accessToken(ctx context.Context) (string, error) {
	out, err := s.Token.run(ctx, tokenTimeout, "")
	if err != nil {
		return "", fmt.Errorf("token command: %w", err)
	}
	token := strings.TrimSpace(string(out))
	// Only a token, so nothing else gets into the login message. The output
	// itself may be secret: it is not in the error.
	if !accessTokenChars.MatchString(token) {
		return "", errors.New("the token command must print an access token and nothing else")
	}
	return token, nil
}

// accessTokenChars are the ones RFC 6750 allows in a bearer token.
var accessTokenChars = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

// xoauth2 signs in with an OAuth access token the way Gmail and Microsoft
// both take it (Microsoft has no standard OAUTHBEARER).
type xoauth2 struct{ user, token string }

func (x xoauth2) Start() (mech string, ir []byte, err error) {
	return "XOAUTH2", []byte("user=" + x.user + "\x01auth=Bearer " + x.token + "\x01\x01"), nil
}

// Next is only called when the server turned the token down.
func (x xoauth2) Next([]byte) ([]byte, error) {
	return nil, errors.New("token not accepted")
}

// in runs f with the mailbox open, for at most imapTimeout.
func (s IMAP) in(ctx context.Context, readOnly bool, f func(c *imapclient.Client, uidValidity uint32) error) error {
	ctx, cancel := context.WithTimeout(ctx, imapTimeout)
	defer cancel()
	c, validity, done, err := s.connect(ctx, readOnly)
	if err == nil {
		defer done()
		err = f(c, validity)
	}
	switch { // a closed connection is only how ctx stopped it
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errors.New("the mail server took too long to answer")
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return err
}

// Fetch lists the unread mail, newest first.
func (s IMAP) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	items := []model.Item{}
	err := s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		want := &imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagSeen, imap.FlagDeleted}}
		if s.Days > 0 {
			want.Since = time.Now().AddDate(0, 0, -s.Days)
		}
		found, err := c.UIDSearch(want, nil).Wait()
		if err != nil {
			return fmt.Errorf("search unread mail: %w", err)
		}
		uids := found.AllUIDs()
		if len(uids) == 0 {
			return nil
		}
		slices.Sort(uids) // they grow with arrival
		if n := len(uids); n > maxMails {
			slog.Warn("imap: only the newest unread mails are listed", "mailbox", s.Mailbox, "unread", n, "listed", maxMails)
			uids = uids[n-maxMails:]
		}
		msgs, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, InternalDate: true}).Collect()
		if err != nil {
			return fmt.Errorf("list unread mail: %w", err)
		}
		for _, m := range msgs {
			if m.Envelope == nil {
				continue
			}
			// UIDs only mean something together with the mailbox's validity.
			id := fmt.Sprintf("%d.%d", validity, m.UID)
			subject := cmp.Or(oneLine(m.Envelope.Subject), "(no subject)")
			items = append(items, model.Item{
				ID: id, Ref: id, Kind: model.KindMessage, Title: subject,
				UpdatedAt: m.InternalDate,
				Detail:    "From: " + addresses(m.Envelope.From) + "\nSubject: " + subject,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, func(a, b model.Item) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return items, nil
}

// Details reads one mail, without marking it read.
func (s IMAP) Details(ctx context.Context, ref string) (Details, error) {
	var d Details
	err := s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		body := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: maxMailRead}}
		msgs, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true,
			BodySection: []*imap.FetchItemBodySection{body}}).Collect()
		if err != nil {
			return fmt.Errorf("read the mail: %w", err)
		}
		if len(msgs) == 0 || msgs[0].Envelope == nil || len(msgs[0].BodySection) == 0 {
			return errors.New("this mail is no longer in the mailbox: press r to refresh")
		}
		m := msgs[0]
		text := mailText(m.BodySection[0].Bytes)
		if to := addresses(slices.Concat(m.Envelope.To, m.Envelope.Cc)); to != "" {
			text = "To: " + to + "\n\n" + text
		}
		d = Details{
			Fields: [][2]string{{"Subject", model.Clean(cmp.Or(oneLine(m.Envelope.Subject), "(no subject)"), false)}},
			Comments: []Comment{{
				Author: model.Clean(addresses(m.Envelope.From), false), When: m.InternalDate,
				Text: model.ClipRunes(model.Clean(text, true), maxBody), Unread: !slices.Contains(m.Flags, imap.FlagSeen),
			}},
			Total: 1,
		}
		return nil
	})
	return d, err
}

// MarkRead sets the \Seen flag of one mail, the only thing docket ever
// changes in a mailbox.
func (s IMAP) MarkRead(ctx context.Context, ref string) error {
	return s.in(ctx, false, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		return c.Store(imap.UIDSetNum(uid), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close()
	})
}

// mailUID reads an item's Ref ("validity.uid"). When the mailbox's
// validity changed, its old UIDs may now be other mails: refuse them.
func mailUID(ref string, validity uint32) (imap.UID, error) {
	v, u, _ := strings.Cut(ref, ".")
	uid, err := strconv.ParseUint(u, 10, 32)
	if err != nil || uid == 0 || v != strconv.FormatUint(uint64(validity), 10) {
		return 0, errors.New("the mailbox was rebuilt since the last check: press r to refresh")
	}
	return imap.UID(uid), nil
}

// addresses formats a list as "Ana <ana@x.com>, bo@x.com".
func addresses(list []imap.Address) string {
	var out []string
	for _, a := range list {
		addr, name := a.Addr(), oneLine(a.Name)
		switch {
		case addr == "": // the start or end of a group
		case name == "" || name == addr:
			out = append(out, addr)
		default:
			out = append(out, name+" <"+addr+">")
		}
	}
	return strings.Join(out, ", ")
}

// oneLine is s with every run of white space as one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// mailText is the readable text of a raw mail, which may be cut short: its
// plain text parts, else its HTML as text, then the names of attachments.
func mailText(raw []byte) string {
	r, err := mail.CreateReader(bytes.NewReader(raw))
	if r == nil || (err != nil && !message.IsUnknownCharset(err)) {
		slog.Warn("imap: unreadable mail", "err", err)
		return "docket can't read this mail's format."
	}
	var plain, rich, files []string
	for {
		p, err := r.NextPart()
		if p == nil || (err != nil && !message.IsUnknownCharset(err)) { // the end, or where it was cut
			break
		}
		if h, ok := p.Header.(*mail.AttachmentHeader); ok {
			name, _ := h.Filename()
			files = append(files, cmp.Or(oneLine(name), "unnamed file"))
			continue
		}
		body, _ := io.ReadAll(p.Body) // what could be read of a part cut short
		text := strings.TrimSpace(strings.ReplaceAll(string(body), "\r\n", "\n"))
		kind, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		switch {
		case text == "":
		case kind == "text/html":
			rich = append(rich, htmlText(text))
		case kind == "text/plain" || kind == "":
			plain = append(plain, text)
		}
	}
	if len(plain) == 0 {
		plain = rich
	}
	if len(plain) == 0 {
		plain = []string{"This mail has no text."}
	}
	if len(files) > 0 {
		plain = append(plain, "Attached: "+strings.Join(files, ", "))
	}
	return strings.Join(plain, "\n\n")
}

var (
	htmlSkip  = regexp.MustCompile(`(?is)<!--.*?-->|<head\b.*?</head>|<style\b.*?</style>|<script\b.*?</script>`)
	htmlBreak = regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/li|/h[1-6])\b[^>]*>`)
	htmlTag   = regexp.MustCompile(`<[^>]*>`)
	blankRun  = regexp.MustCompile(`\n{3,}`)
)

// htmlText is the text of an HTML mail, one line per block.
// ponytail: regexps, not a parser, so odd markup may leave traces and links
// lose their address; use golang.org/x/net/html if that gets in the way.
func htmlText(s string) string {
	s = oneLine(htmlSkip.ReplaceAllString(s, ""))
	s = html.UnescapeString(htmlTag.ReplaceAllString(htmlBreak.ReplaceAllString(s, "\n"), ""))
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = oneLine(l)
	}
	return strings.TrimSpace(blankRun.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// DefaultMailDays is how far back an imap source looks unless set.
const DefaultMailDays = 7

var hostName = regexp.MustCompile(`^[A-Za-z0-9.:-]+$`)

var imapType = Type{
	Name: "imap", Label: "Mail", About: "your unread mail, from any IMAP server",
	Fields: []Field{
		{Key: "server", Label: "Server", Placeholder: "imap.example.com", Required: true,
			Help: "Your provider's IMAP server. Port 993 unless you add another, like imap.example.com:143. Always encrypted."},
		{Key: "username", Label: "Username", Placeholder: "you@example.com", Required: true,
			Help: "Usually your whole email address."},
		{Key: "password", Label: "Password", Kind: Secret, Placeholder: "paste an app password",
			Help: "Make an app password for docket in your mail account's security settings; many providers (Gmail, iCloud, Fastmail…) refuse your normal one here. Leave it empty if you use a token command or a client ID."},
		{Key: "token_command", Label: "Token command", Placeholder: "for OAuth, e.g. oama access you@example.com",
			Help: "Instead of a password, for accounts that only take OAuth (Outlook.com, Microsoft 365): a program that prints a current access token. It runs without a shell at every connection."},
		{Key: "client_id", Label: "Google client ID", Placeholder: "for Gmail without app passwords",
			Help: "Only for imap.gmail.com, instead of a password: the ID of a \"Desktop app\" client that you or your company made in Google Cloud. Save, then press o in the list of sources to sign in."},
		{Key: "client_secret", Label: "Google secret", Kind: Secret, Placeholder: "paste the client secret",
			Help: "The client secret that Google shows with the client ID."},
		{Key: RefreshToken, Label: "Google sign-in", Kind: Secret, Hidden: true},
		{Key: "mailbox", Label: "Mailbox", Default: "INBOX", Required: true,
			Help: "The folder to list."},
		{Key: "days", Label: "Days back", Kind: Number, Default: strconv.Itoa(DefaultMailDays),
			Help: "Only unread mail that arrived in the last this many days. 0 = any age."},
		{Key: "interval_minutes", Label: "Check every (min)", Kind: Number, Default: "5",
			Help: "Minutes between automatic checks, besides at start and on r. 0 = only then."},
	},
	New: func(s Settings) (Source, error) {
		addr := s.Str("server")
		if !strings.Contains(addr, ":") {
			addr += ":993"
		}
		host, port, err := net.SplitHostPort(addr)
		if n, perr := strconv.ParseUint(port, 10, 16); err != nil || perr != nil || n == 0 || host == "" || !hostName.MatchString(host) {
			return nil, errors.New("the server must be a name like imap.example.com, with :port if it isn't 993")
		}
		token, err := newProgram(s.Str("token_command"))
		if err != nil {
			return nil, fmt.Errorf("token command: %w", err)
		}
		var oauth *googleOAuth
		if id := s.Str("client_id"); id != "" && token.Path == "" {
			if !strings.EqualFold(host, googleIMAP) { // the token must not go to another server
				return nil, errors.New("the Google client ID only works with the server " + googleIMAP + ": use a token command for other servers")
			}
			if s.Str("client_secret") == "" {
				return nil, errors.New("fill in the client secret that goes with the Google client ID")
			}
			oauth = newGoogleOAuth(s.Str("username"), id, s.Str("client_secret"), s.Str(RefreshToken))
		}
		if token.Path == "" && oauth == nil && s.Str("password") == "" {
			return nil, errors.New("fill in an app password, a token command or a Google client ID")
		}
		return IMAP{Addr: addr, Token: token, OAuth: oauth, StartTLS: port == "143", User: s.Str("username"), Password: s.Str("password"),
			Mailbox: s.Str("mailbox"), Days: s.Int("days")}, nil
	},
}
