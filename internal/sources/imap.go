package sources

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/url"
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
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/alibori/docket-tui/internal/model"
)

// IMAP lists the unread mail of one mailbox on any IMAP server. Reading it
// never marks it read; only MarkRead, Delete, Draft and Label change anything.
type IMAP struct {
	Addr           string // host:port
	StartTLS       bool   // upgrade a plain connection, else TLS from the start
	User, Password string
	Token          program      // prints an OAuth access token, used instead of Password
	OAuth          *googleOAuth // a browser sign-in, used instead of Password; nil = none
	Mailbox        string
	Gmail          bool        // its folders are labels, so a mail can be in several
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

// unreadThreads are the threads of the mailbox's unread mails, without
// their read ones.
func (s IMAP) unreadThreads(c *imapclient.Client) ([][]mailHead, error) {
	want := &imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagSeen, imap.FlagDeleted}}
	if s.Days > 0 {
		want.Since = time.Now().AddDate(0, 0, -s.Days)
	}
	found, err := c.UIDSearch(want, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search unread mail: %w", err)
	}
	uids := found.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}
	slices.Sort(uids) // they grow with arrival
	if n := len(uids); n > maxMails {
		slog.Warn("imap: only the newest unread mails are listed", "mailbox", s.Mailbox, "unread", n, "listed", maxMails)
		uids = uids[n-maxMails:]
	}
	heads, err := mailHeads(c, uids...)
	if err != nil {
		return nil, fmt.Errorf("list unread mail: %w", err)
	}
	return threads(heads), nil
}

// Fetch lists the unread mail, newest first.
func (s IMAP) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	items := []model.Item{}
	err := s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		unread, err := s.unreadThreads(c)
		if err != nil {
			return err
		}
		for _, thread := range unread {
			last := thread[len(thread)-1]
			// UIDs only mean something together with the mailbox's validity.
			// The newest mail names the item, so a new reply shows it again
			// even if it was dismissed.
			id := fmt.Sprintf("%d.%d", validity, last.uid)
			subject := cmp.Or(oneLine(last.env.Subject), "(no subject)")
			title := subject
			if len(thread) > 1 {
				title += fmt.Sprintf(" (%d)", len(thread))
			}
			var from []string
			for _, h := range thread {
				if a := addresses(h.env.From); a != "" && !slices.Contains(from, a) {
					from = append(from, a)
				}
			}
			items = append(items, model.Item{
				ID: id, Ref: id, Kind: model.KindMessage, Title: title,
				UpdatedAt: last.at,
				Detail:    "From: " + strings.Join(from, ", ") + "\nSubject: " + subject,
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

// maxThread is how many of a thread's newest mails Details reads.
const maxThread = 20

// Details reads the thread of one mail, oldest first, without marking it read.
func (s IMAP) Details(ctx context.Context, ref string) (Details, error) {
	var d Details
	err := s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		// The mail first: when finding its thread fails or takes too long,
		// which closes the connection, it is still shown.
		msgs, err := readMails(c, uid)
		if err != nil {
			return err
		}
		if uids, err := threadUIDs(c, uid); err != nil {
			slog.Warn("imap: showing the mail without its thread", "err", err)
		} else if thread, err := readMails(c, uids...); err != nil {
			slog.Warn("imap: showing the mail without its thread", "err", err)
		} else {
			msgs = thread
		}
		i := slices.IndexFunc(msgs, func(m *imapclient.FetchMessageBuffer) bool { return m.UID == uid })
		if i < 0 {
			return errMailGone
		}
		d = Details{Fields: [][2]string{{"Subject", model.Clean(cmp.Or(oneLine(msgs[i].Envelope.Subject), "(no subject)"), false)}}, Total: len(msgs)}
		for _, m := range msgs[max(0, len(msgs)-maxThread):] {
			d.Comments = append(d.Comments, mailComment(m))
		}
		return nil
	})
	return d, err
}

// readMails reads the mails that are still there, oldest first, without
// marking them read.
func readMails(c *imapclient.Client, uids ...imap.UID) ([]*imapclient.FetchMessageBuffer, error) {
	body := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: maxMailRead}}
	msgs, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, Flags: true, InternalDate: true,
		BodySection: []*imap.FetchItemBodySection{body}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("read the mail: %w", err)
	}
	msgs = slices.DeleteFunc(msgs, func(m *imapclient.FetchMessageBuffer) bool { return m.Envelope == nil || len(m.BodySection) == 0 })
	slices.SortStableFunc(msgs, func(a, b *imapclient.FetchMessageBuffer) int {
		return cmp.Or(a.InternalDate.Compare(b.InternalDate), cmp.Compare(a.UID, b.UID))
	})
	return msgs, nil
}

// mailComment is one mail as a message of its thread.
func mailComment(m *imapclient.FetchMessageBuffer) Comment {
	text := mailText(m.BodySection[0].Bytes)
	if to := addresses(slices.Concat(m.Envelope.To, m.Envelope.Cc)); to != "" {
		text = "To: " + to + "\n\n" + text
	}
	return Comment{
		Author: model.Clean(addresses(m.Envelope.From), false), When: m.InternalDate,
		Text: model.ClipRunes(model.Clean(text, true), maxBody), Unread: !slices.Contains(m.Flags, imap.FlagSeen),
	}
}

// MarkRead sets the \Seen flag of the unread mails of a mail's thread, as
// Gmail marks a whole conversation read. It groups them as Fetch does rather
// than with threadUIDs, whose search by header takes Gmail long.
// ponytail: so unread mails that Fetch doesn't list (older than Days, or past
// maxMails) stay unread; threadUIDs finds them if that matters more than time.
func (s IMAP) MarkRead(ctx context.Context, ref string) error {
	return s.in(ctx, false, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		unread, err := s.unreadThreads(c)
		if err != nil {
			return err
		}
		uids := []imap.UID{uid} // also when it isn't listed any more
		for _, thread := range unread {
			if slices.ContainsFunc(thread, func(h mailHead) bool { return h.uid == uid }) {
				for _, h := range thread {
					uids = append(uids, h.uid)
				}
			}
		}
		return markSeen(c, uids)
	})
}

// markSeen marks mails read.
func markSeen(c *imapclient.Client, uids []imap.UID) error {
	return c.Store(imap.UIDSetNum(uids...), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close()
}

// Delete marks every mail of a mail's thread read and moves it to the trash,
// as Gmail moves a conversation; the server empties that in its own time.
func (s IMAP) Delete(ctx context.Context, ref string) error {
	return s.in(ctx, false, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		// Without either, the library's Move ends in a plain EXPUNGE, which
		// also purges every other mail flagged as deleted.
		if !c.Caps().Has(imap.CapMove) && !c.Caps().Has(imap.CapUIDPlus) {
			return errors.New("this mail server can't move a single mail safely: delete it in your mail app")
		}
		trash, err := roleFolder(c, imap.MailboxAttrTrash, "Trash")
		if err != nil {
			return err
		}
		uids, err := threadUIDs(c, uid)
		if err != nil {
			return err
		}
		// Before the move: after it, the mails have other UIDs.
		if err := markSeen(c, uids); err != nil {
			return fmt.Errorf("mark the mail read: %w", err)
		}
		if _, err := c.Move(imap.UIDSetNum(uids...), trash).Wait(); err != nil {
			return fmt.Errorf("move the mail to %q: %w", trash, err)
		}
		return nil
	})
}

// Quote is the text a reply to one mail starts from: the mail, quoted.
func (s IMAP) Quote(ctx context.Context, ref string) (string, error) {
	var mail Comment
	err := s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		msgs, err := readMails(c, uid)
		if err != nil {
			return err
		}
		if len(msgs) == 0 {
			return errMailGone
		}
		mail = mailComment(msgs[0])
		return nil
	})
	if err != nil {
		return "", err
	}
	_, text, ok := strings.Cut(mail.Text, "\n\n") // past Details' "To:" line
	if !ok || !strings.HasPrefix(mail.Text, "To: ") {
		text = mail.Text
	}
	return fmt.Sprintf("\n\nOn %s, %s wrote:\n> %s\n", mail.When.Local().Format("Mon 2 Jan 2006 at 15:04"), mail.Author,
		strings.ReplaceAll(text, "\n", "\n> ")), nil
}

// Draft saves text as a draft reply to the sender of one mail. Nothing is
// sent: the user's mail app does that.
func (s IMAP) Draft(ctx context.Context, ref, text string) (Draft, error) {
	var d Draft
	err := s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		heads, err := mailHeads(c, uid)
		if err != nil {
			return err
		}
		if len(heads) == 0 {
			return errMailGone
		}
		drafts, err := roleFolder(c, imap.MailboxAttrDrafts, "Drafts")
		if err != nil {
			return err
		}
		raw, to, err := s.reply(heads[0], text)
		if err != nil {
			return err
		}
		app := c.Append(drafts, int64(len(raw)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft, imap.FlagSeen}})
		_, err = app.Write(raw)
		if cerr := app.Close(); err == nil {
			err = cerr
		}
		if _, werr := app.Wait(); werr != nil { // the server's own reason, if it gave one
			err = werr
		}
		if err != nil {
			return fmt.Errorf("save the draft in %q: %w", drafts, err)
		}
		d = Draft{To: model.Clean(to, false), Body: model.Clean(text, true)}
		return nil
	})
	return d, err
}

// reply builds the raw draft answering h, and says who it is to.
func (s IMAP) reply(h mailHead, text string) (raw []byte, to string, err error) {
	sender := h.env.ReplyTo
	if len(sender) == 0 {
		sender = h.env.From
	}
	var list []*mail.Address
	for _, a := range sender {
		if addr := a.Addr(); addr != "" && !strings.ContainsAny(addr, " \t\r\n<>,") {
			list = append(list, &mail.Address{Name: oneLine(a.Name), Address: addr})
		}
	}
	if len(list) == 0 {
		return nil, "", errors.New("this mail has no address to reply to")
	}
	subject := oneLine(h.env.Subject) // a decoded subject may hold line breaks
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = strings.TrimSpace("Re: " + subject)
	}
	var head mail.Header
	head.SetDate(time.Now())
	head.SetSubject(subject)
	head.SetAddressList("To", list)
	if _, domain, ok := strings.Cut(s.User, "@"); ok { // else the mail app fills it in
		head.SetAddressList("From", []*mail.Address{{Address: s.User}})
		if err := head.GenerateMessageIDWithHostname(domain); err != nil {
			return nil, "", err
		}
	}
	if id := h.env.MessageID; id != "" {
		head.SetMsgIDList("In-Reply-To", []string{id})
		head.SetMsgIDList("References", append(slices.Clone(h.refs), id))
	}
	head.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	var buf bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&buf, head)
	if err != nil {
		return nil, "", err
	}
	if _, err := io.WriteString(w, text); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), addresses(sender), nil
}

// Label puts one of the user's Gmail labels on the thread of a mail: on
// each of its mails in this mailbox. Gmail shows a label as a folder, and
// copying a mail there adds the label.
func (s IMAP) Label(ctx context.Context, ref, label string) error {
	if !s.Gmail {
		return errors.New("only Gmail has labels")
	}
	return s.in(ctx, true, func(c *imapclient.Client, validity uint32) error {
		uid, err := mailUID(ref, validity)
		if err != nil {
			return err
		}
		box, err := labelFolder(c, label)
		if err != nil {
			return err
		}
		uids, err := threadUIDs(c, uid)
		if err != nil {
			return err
		}
		if _, err := c.Copy(imap.UIDSetNum(uids...), box).Wait(); err != nil {
			return fmt.Errorf("add the label %q: %w", box, err)
		}
		return nil
	})
}

// labelFolder is the folder of the user's label called name, in any case.
// Gmail's own folders are refused: a copy to Trash or Spam moves the mail.
func labelFolder(c *imapclient.Client, name string) (string, error) {
	boxes, err := folders(c)
	if err != nil {
		return "", err
	}
	match := ""
	for _, b := range boxes {
		system := strings.EqualFold(b.Mailbox, "INBOX") || strings.HasPrefix(b.Mailbox, "[Gmail]") || strings.HasPrefix(b.Mailbox, "[Google Mail]") ||
			slices.ContainsFunc(b.Attrs, func(a imap.MailboxAttr) bool { return slices.Contains(notLabels, a) })
		switch {
		case system:
		case b.Mailbox == name:
			return name, nil
		case strings.EqualFold(b.Mailbox, name):
			match = b.Mailbox
		}
	}
	if match == "" {
		return "", fmt.Errorf("you have no label called %q: create it in Gmail first", name)
	}
	return match, nil
}

// notLabels are the attributes of folders that aren't the user's labels.
var notLabels = []imap.MailboxAttr{
	imap.MailboxAttrNoSelect, imap.MailboxAttrNonExistent, imap.MailboxAttrAll, imap.MailboxAttrArchive, imap.MailboxAttrDrafts,
	imap.MailboxAttrFlagged, imap.MailboxAttrJunk, imap.MailboxAttrSent, imap.MailboxAttrTrash, imap.MailboxAttrImportant,
}

// roleFolder is the folder the server gives that role, whatever its name,
// else the one called name.
func roleFolder(c *imapclient.Client, role imap.MailboxAttr, name string) (string, error) {
	boxes, err := folders(c)
	if err != nil {
		return "", err
	}
	match := ""
	for _, b := range boxes {
		if slices.Contains(b.Attrs, role) {
			return b.Mailbox, nil
		}
		if strings.EqualFold(b.Mailbox, name) || strings.EqualFold(b.Mailbox, "INBOX"+string(b.Delim)+name) {
			match = b.Mailbox
		}
	}
	if match == "" {
		return "", fmt.Errorf("can't find the %s folder of this mailbox", strings.ToLower(name))
	}
	return match, nil
}

// folders lists the account's folders, with their roles if the server
// tells them.
func folders(c *imapclient.Client) ([]*imap.ListData, error) {
	var opts *imap.ListOptions
	if c.Caps().Has(imap.CapSpecialUse) && c.Caps().Has(imap.CapListExtended) {
		opts = &imap.ListOptions{ReturnSpecialUse: true}
	}
	boxes, err := c.List("", "*", opts).Collect()
	if err != nil {
		return nil, fmt.Errorf("list the mail folders: %w", err)
	}
	return boxes, nil
}

// mailHead is what links a mail to the others of its thread.
type mailHead struct {
	uid  imap.UID
	at   time.Time // when it arrived
	env  *imap.Envelope
	refs []string // the ids of the mails before it, oldest first
}

var errMailGone = errors.New("this mail is no longer in the mailbox: press r to refresh")

// mailHeads reads the heads of the mails that are still there.
func mailHeads(c *imapclient.Client, uids ...imap.UID) ([]mailHead, error) {
	msgs, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{
		{Peek: true, Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"References"}}}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("read the mail's headers: %w", err)
	}
	var out []mailHead
	for _, m := range msgs {
		if m.Envelope == nil {
			continue
		}
		h := mailHead{uid: m.UID, at: m.InternalDate, env: m.Envelope}
		if len(m.BodySection) > 0 {
			if e, _ := message.Read(bytes.NewReader(m.BodySection[0].Bytes)); e != nil {
				h.refs, _ = (&mail.Header{Header: e.Header}).MsgIDList("References") // the ones before a broken one
			}
		}
		if len(h.refs) == 0 {
			h.refs = m.Envelope.InReplyTo
		}
		out = append(out, h)
	}
	return out, nil
}

// threads groups mails into the threads they belong to: two mails are in one
// if either names the other, or both name the same earlier one, which may be
// missing. Each thread is oldest first.
// ponytail: by headers only, not by subject or Gmail's X-GM-THRID (which the
// IMAP library doesn't read), so a mail app that drops References splits a
// thread.
func threads(heads []mailHead) [][]mailHead {
	root := make([]int, len(heads)) // union-find over heads
	for i := range root {
		root[i] = i
	}
	find := func(i int) int {
		for root[i] != i {
			i = root[i]
		}
		return i
	}
	seen := map[string]int{} // message id → a head that names it
	for i, h := range heads {
		for _, id := range slices.Concat(h.refs, h.env.InReplyTo, []string{h.env.MessageID}) {
			if id == "" {
				continue
			}
			if j, ok := seen[id]; ok {
				root[find(i)] = find(j)
			} else {
				seen[id] = i
			}
		}
	}
	byRoot := map[int][]mailHead{}
	var order []int
	for i, h := range heads {
		r := find(i)
		if byRoot[r] == nil {
			order = append(order, r)
		}
		byRoot[r] = append(byRoot[r], h)
	}
	out := make([][]mailHead, 0, len(order))
	for _, r := range order {
		t := byRoot[r]
		slices.SortStableFunc(t, func(a, b mailHead) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.uid, b.uid)) })
		out = append(out, t)
	}
	return out
}

// maxRefs is how many earlier mails of a thread are looked for.
const maxRefs = 20

// threadUIDs are the mails of this mailbox in the thread of uid: the ones
// it names as earlier, and the ones that name any of those or it.
func threadUIDs(c *imapclient.Client, uid imap.UID) ([]imap.UID, error) {
	heads, err := mailHeads(c, uid)
	if err != nil {
		return nil, err
	}
	if len(heads) == 0 {
		return nil, errMailGone
	}
	ids := slices.Clone(heads[0].refs)
	if n := len(ids); n > maxRefs { // the first is the one every reply names
		ids = append(ids[:1:1], ids[n-maxRefs+1:]...)
	}
	ids = slices.DeleteFunc(append(ids, heads[0].env.MessageID), func(id string) bool { return id == "" })
	if len(ids) == 0 { // an empty search would match every mail
		return []imap.UID{uid}, nil
	}
	// One search for all ids: Gmail reads the whole mailbox for each search
	// by header, so one per id took minutes.
	var want imap.SearchCriteria
	for i, id := range ids {
		has := func(field string) imap.SearchCriteria {
			return imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: field, Value: id}}}
		}
		names := imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{has("Message-ID"),
			{Or: [][2]imap.SearchCriteria{{has("References"), has("In-Reply-To")}}}}}}
		if i == 0 {
			want = names
		} else {
			want = imap.SearchCriteria{Or: [][2]imap.SearchCriteria{{want, names}}}
		}
	}
	res, err := c.UIDSearch(&want, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search the thread: %w", err)
	}
	found := append([]imap.UID{uid}, res.AllUIDs()...)
	slices.Sort(found)
	// A search matches parts of ids too: keep the mails that name a whole one.
	if heads, err = mailHeads(c, slices.Compact(found)...); err != nil {
		return nil, err
	}
	out := []imap.UID{uid}
	for _, h := range heads {
		linked := slices.ContainsFunc(slices.Concat(h.refs, h.env.InReplyTo, []string{h.env.MessageID}), func(id string) bool { return slices.Contains(ids, id) })
		if linked && h.uid != uid {
			out = append(out, h.uid)
		}
	}
	return out, nil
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
			if text = htmlText(text); text != "" {
				rich = append(rich, text)
			}
		case kind == "text/plain" || kind == "":
			plain = append(plain, text)
		}
	}
	if len(plain) == 0 || betterRich(strings.Join(plain, "\n"), strings.Join(rich, "\n")) {
		plain = rich
	}
	for i, text := range plain {
		if htmlStart.MatchString(text) && len(rich) == 0 { // HTML that its sender calls plain text
			plain[i] = htmlText(text)
		}
	}
	plain = slices.DeleteFunc(plain, func(text string) bool { return text == "" })
	if len(plain) == 0 {
		plain = []string{"This mail has no text."}
	}
	if len(files) > 0 {
		plain = append(plain, "Attached: "+strings.Join(files, ", "))
	}
	return strings.Join(plain, "\n\n")
}

// htmlNames are the tags that tell HTML from other text in <angle brackets>.
const htmlNames = `(html|head|body|div|p|br|span|table|tr|td|a|b|i|strong|em|img|ul|ol|li|h[1-6]|font|center|style|meta)(\s[^>]*)?/?>`

var (
	htmlTag   = regexp.MustCompile(`(?i)</?` + htmlNames)
	htmlStart = regexp.MustCompile(`(?i)^(<!doctype html|<!--|<` + htmlNames + `)`)
	// dumpedLink is a long address in brackets, as programs that make the
	// plain part out of the HTML write images and links; people don't.
	dumpedLink = regexp.MustCompile(`\[https?://[^\]\s]{50,}\]`)
	blankRun   = regexp.MustCompile(`\n{3,}`)
	// invisible is what newsletters pad their preview with. Joiners go only
	// next to a space: within words, some languages and emoji need them.
	invisible = regexp.MustCompile(`[\x{ad}\x{34f}\x{200b}\x{2060}\x{feff}]`)
	joiners   = regexp.MustCompile(`\x{200c}+([\s\x{a0}]|$)`)
)

// betterRich tells whether to show a mail's HTML part though it has a plain
// one: that one has tags or dumped links in it, and the HTML isn't just a
// footer next to it.
func betterRich(plain, rich string) bool {
	text := dumpedLink.ReplaceAllString(plain, "")
	return rich != "" && (text != plain || htmlTag.MatchString(plain)) && len(rich) >= len(htmlText(text))/2
}

// htmlText is the text of an HTML mail, one line per block.
func htmlText(s string) string {
	// Without scripting, so that <noscript> is read as HTML too.
	doc, err := html.ParseWithOptions(strings.NewReader(s), html.ParseOptionEnableScripting(false))
	if err != nil { // nested too deeply
		slog.Warn("imap: unreadable HTML", "err", err)
		return "docket can't read this mail's format."
	}
	w := htmlWriter{fresh: true}
	w.node(doc)
	s = joiners.ReplaceAllString(invisible.ReplaceAllString(w.String(), ""), "$1")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = oneLine(l)
	}
	return strings.TrimSpace(blankRun.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// htmlWriter collects the text of HTML nodes.
type htmlWriter struct {
	strings.Builder
	fresh bool // nothing on this line yet, but maybe a bullet
}

// newLine ends the line, unless it is empty.
func (w *htmlWriter) newLine() {
	if !w.fresh {
		w.WriteString("\n")
		w.fresh = true
	}
}

func (w *htmlWriter) node(n *html.Node) {
	if n.Type == html.TextNode {
		text := strings.NewReplacer("\r", " ", "\n", " ").Replace(n.Data)
		if w.fresh { // not a no-break space: alone in a block, it makes a blank line
			text = strings.TrimLeft(text, " \t")
		}
		if text != "" {
			w.WriteString(text)
			w.fresh = false
		}
		return
	}
	block := false
	switch n.DataAtom {
	case atom.Head, atom.Style, atom.Script, atom.Title, atom.Template, atom.Iframe, atom.Noembed, atom.Noframes:
		return
	case atom.Br:
		w.WriteString("\n")
		w.fresh = true
		return
	case atom.P, atom.Div, atom.Table, atom.Tr, atom.Ul, atom.Ol, atom.Li, atom.Dl, atom.Dt, atom.Dd, atom.Blockquote, atom.Pre, atom.Hr,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Center, atom.Section, atom.Article, atom.Header, atom.Footer:
		block = true
	}
	style := strings.ToLower(strings.Join(strings.Fields(htmlAttr(n, "style")), ""))
	if strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") {
		return
	}
	if block {
		w.newLine()
	}
	if n.DataAtom == atom.Li {
		w.WriteString("• ")
	}
	start := w.Len()
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c)
	}
	switch n.DataAtom {
	case atom.A:
		if to := linkAddress(htmlAttr(n, "href"), w.String()[start:]); to != "" {
			w.WriteString(" (" + to + ")")
			w.fresh = false
		}
	case atom.Td, atom.Th:
		w.WriteString(" ")
	}
	if block {
		w.newLine()
	}
}

// htmlAttr is the value of an element's attribute, or "".
func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// maxLink is the longest address shown in full; longer ones mostly track.
const maxLink = 60

// linkAddress is what to show of a link's address after its text: only the
// site if it is long, and nothing if the text is empty or says it already.
func linkAddress(href, text string) string {
	href, text = strings.TrimSpace(href), strings.TrimSpace(text)
	bare := func(s string) string {
		return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://"), "/")
	}
	u, err := url.Parse(href)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || text == "" || bare(text) == bare(href) {
		return ""
	}
	if len(href) > maxLink {
		return u.Host
	}
	return href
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
			Mailbox: s.Str("mailbox"), Gmail: strings.EqualFold(host, googleIMAP), Days: s.Int("days")}, nil
	},
}
