package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/alibori/docket-tui/internal/model"
)

// maxCalendar is the largest calendar file read; years of history fit well
// under it.
const maxCalendar = 10 << 20

// ICS lists the meetings of a calendar published as an iCalendar file (the
// "secret address" Google, Outlook and iCloud give), from the start of last
// month to the end of the month after next, so that the Month view can move
// a month either way.
type ICS struct {
	URL string
	Now func() time.Time // for tests; default time.Now
}

// Fetch reads the whole calendar and returns the occurrences in the window;
// since is ignored, as for every source.
func (c *ICS) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	cal, err := c.download(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if c.Now != nil {
		now = c.Now()
	}
	from := model.StartOfMonth(now.In(time.Local)).AddDate(0, -1, 0)
	to := from.AddDate(0, 4, 0)

	events := cal.Events()
	for _, e := range events {
		knownZones(e.Component)
	}
	// Moved or changed occurrences of a repeating event replace the one they
	// were: they share its UID and name its start in RECURRENCE-ID.
	moved := map[string]bool{}
	for _, e := range events {
		if p := e.Props.Get(ical.PropRecurrenceID); p != nil {
			if t, err := p.DateTime(time.Local); err == nil {
				moved[occurrenceID(e, t, p)] = true
			}
		}
	}

	var items []model.Item
	for _, e := range events {
		if st, _ := e.Status(); st == ical.EventCancelled {
			continue
		}
		startProp := e.Props.Get(ical.PropDateTimeStart)
		start, err := e.DateTimeStart(time.Local)
		if startProp == nil || err != nil {
			continue // no start, or one that can't be read: nothing to place
		}
		end, err := e.DateTimeEnd(time.Local)
		if err != nil || end.Before(start) {
			end = start
		}
		if p := e.Props.Get(ical.PropRecurrenceID); p != nil { // a moved occurrence
			at, err := p.DateTime(time.Local)
			if err == nil && inWindow(start, from, to) {
				items = append(items, eventItem(e, occurrenceID(e, at, p), start, end.Sub(start)))
			}
			continue
		}
		set, err := e.RecurrenceSet(time.Local)
		if err != nil {
			uid, _ := e.Props.Text(ical.PropUID)
			slog.Warn("ics: dropped a repeating event", "uid", uid, "err", err)
			continue
		}
		if set == nil {
			if inWindow(start, from, to) {
				items = append(items, eventItem(e, occurrenceID(e, start, startProp), start, end.Sub(start)))
			}
			continue
		}
		for _, at := range set.Between(from, to, true) {
			if id := occurrenceID(e, at, startProp); !moved[id] {
				items = append(items, eventItem(e, id, at, end.Sub(start)))
			}
		}
	}
	return items, nil
}

// download fetches and parses the calendar. Errors never carry the address,
// which is a secret.
func (c *ICS) download(ctx context.Context) (*ical.Calendar, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return nil, errors.New("the calendar's address is not valid (press s)")
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // its message starts with the whole address
		}
		return nil, fmt.Errorf("get the calendar: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: check the calendar's address (press s)", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCalendar+1))
	if err != nil {
		return nil, fmt.Errorf("read the calendar: %w", err)
	}
	if len(body) > maxCalendar {
		return nil, errors.New("the calendar is larger than 10 MB")
	}
	cal, err := ical.NewDecoder(strings.NewReader(string(body))).Decode()
	if err != nil {
		return nil, fmt.Errorf("the calendar can't be read: %w", err)
	}
	return cal, nil
}

// knownZones drops time zone names Go doesn't know from c's times, so they
// are read as local time instead of failing.
// ponytail: Outlook writes Windows names ("Romance Standard Time"); local
// time is right unless the meeting was set in another zone. Map Windows
// names to IANA ones (CLDR's windowsZones table) if that bites.
func knownZones(c *ical.Component) {
	for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropRecurrenceID,
		ical.PropExceptionDates, ical.PropRecurrenceDates} {
		for i := range c.Props[name] {
			p := &c.Props[name][i]
			if tz := p.Params.Get(ical.PropTimezoneID); tz != "" {
				if _, err := time.LoadLocation(tz); err != nil {
					p.Params.Del(ical.PropTimezoneID)
				}
			}
		}
	}
}

// occurrenceID is one occurrence's id: the event's UID and when the
// occurrence starts (or started, if moved), so that each keeps its own
// dismissal. An all-day one has its date only.
func occurrenceID(e ical.Event, at time.Time, p *ical.Prop) string {
	uid, _ := e.Props.Text(ical.PropUID)
	if p.ValueType() == ical.ValueDate || len(p.Value) == len("20060102") {
		return uid + "@" + at.Format("20060102")
	}
	return uid + "@" + at.UTC().Format("20060102T150405Z")
}

func inWindow(t, from, to time.Time) bool { return !t.Before(from) && t.Before(to) }

// eventItem is one occurrence, starting at start: its time span (and place)
// as its status, its description as its detail.
func eventItem(e ical.Event, id string, start time.Time, length time.Duration) model.Item {
	title, _ := e.Props.Text(ical.PropSummary)
	where, _ := e.Props.Text(ical.PropLocation)
	about, _ := e.Props.Text(ical.PropDescription)
	status := "all day"
	if p := e.Props.Get(ical.PropDateTimeStart); p.ValueType() != ical.ValueDate && len(p.Value) != len("20060102") {
		status = start.Local().Format("15:04") + "–" + start.Add(length).Local().Format("15:04")
	}
	if where != "" {
		status += " · " + where
	}
	it := model.Item{ID: id, Kind: model.KindEvent, Title: title, Status: status, Detail: about}
	it.Due = &start
	if p := e.Props.Get(ical.PropURL); p != nil && (strings.HasPrefix(p.Value, "https://") || strings.HasPrefix(p.Value, "http://")) {
		it.URL = p.Value // o opens only web links
	}
	return it
}

var icsType = Type{
	Name: "ics", Label: "Calendar", About: "meetings from a calendar's secret ICS address (Google, Outlook, iCloud)",
	Fields: []Field{
		{Key: "url", Label: "Address", Kind: Secret, Required: true, Placeholder: "https://calendar.google.com/calendar/ical/…/basic.ics",
			Help: "The calendar's secret address in iCal format. Google: the calendar's settings → Integrate calendar → Secret address. Outlook: Settings → Calendar → Shared calendars → Publish, the ICS link. iCloud: share it as a public calendar. Anyone with it can read the calendar, so it's kept in the keyring."},
		intervalField,
	},
	New: func(s Settings) (Source, error) {
		u := s.Str("url")
		if rest, ok := strings.CutPrefix(u, "webcal://"); ok { // iCloud's: https underneath
			u = "https://" + rest
		}
		if !strings.HasPrefix(u, "https://") {
			return nil, errors.New("the calendar's address must start with https:// (or webcal://)")
		}
		return &ICS{URL: u}, nil
	},
}
