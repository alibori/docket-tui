package sources

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/alibori/docket-tui/internal/model"
)

// Bitbucket lists the open pull requests of a Bitbucket Cloud workspace that
// wait for my review, and my own, with builds and review state for the latter.
type Bitbucket struct {
	Email, Token, Workspace string
	Repos                   []string // slugs; empty = the bitbucketRepos last updated ones I'm a member of

	BaseURL string // for tests; "" = bitbucketAPI
}

const (
	bitbucketAPI = "https://api.bitbucket.org/2.0"
	// bitbucketRepos is how many repos are looked at when none are named.
	// Bitbucket can't list the reviews asked of a user, so each costs a request
	// per refresh, of the 1,000 an hour that it allows.
	bitbucketRepos = 30
	bitbucketPage  = "50" // its largest page of pull requests
)

// bitbucketUser matches the ids of users, which go into a query.
var bitbucketUser = regexp.MustCompile(`^\{[0-9a-fA-F-]+\}$`)

type bitbucketPR struct {
	ID           int       `json:"id"`
	Title        string    `json:"title"`
	Draft        bool      `json:"draft"`
	UpdatedOn    time.Time `json:"updated_on"`
	CommentCount int       `json:"comment_count"`
	Summary      struct {
		Raw string `json:"raw"`
	} `json:"summary"`
	Author      bitbucketAccount `json:"author"`
	Source      bitbucketEnd     `json:"source"`
	Destination bitbucketEnd     `json:"destination"`
	Links       struct {
		HTML struct {
			Href string `json:"href"`
		} `json:"html"`
	} `json:"links"`
	Reviewers    []bitbucketAccount `json:"reviewers"`
	Participants []struct {
		Role  string           `json:"role"`  // "REVIEWER" | "PARTICIPANT"
		State string           `json:"state"` // "approved" | "changes_requested" | null
		User  bitbucketAccount `json:"user"`
	} `json:"participants"`
}

type bitbucketAccount struct {
	UUID        string `json:"uuid"`
	DisplayName string `json:"display_name"`
}

type bitbucketEnd struct {
	Branch struct {
		Name string `json:"name"`
	} `json:"branch"`
	Repository struct {
		FullName string `json:"full_name"` // "acme/web"
	} `json:"repository"`
}

type bitbucketStatus struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	State string `json:"state"` // "FAILED" | "INPROGRESS" | "STOPPED" | "SUCCESSFUL"
}

// failed reports whether a build ended badly; a stopped one did, like
// GitHub's cancelled ones.
func (s bitbucketStatus) failed() bool { return s.State == "FAILED" || s.State == "STOPPED" }

// Fetch returns the full current set. Any list that fails fails it all: half
// of them would look as if the other pull requests were closed.
func (b Bitbucket) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	var me bitbucketAccount
	if err := b.get(ctx, "/user", nil, &me); err != nil {
		return nil, err
	}
	if !bitbucketUser.MatchString(me.UUID) {
		return nil, fmt.Errorf("unexpected Bitbucket user id %q", me.UUID)
	}
	repos, err := b.repos(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the repos of %s: %w", b.Workspace, err)
	}

	query := url.Values{"pagelen": {bitbucketPage}, "fields": {"+values.participants,+values.reviewers"}}
	review := url.Values{"q": {`state="OPEN" AND reviewers.uuid="` + me.UUID + `"`}}
	for k, v := range query {
		review[k] = v
	}
	toReview := make([][]bitbucketPR, len(repos))
	var mine []bitbucketPR
	eg, ectx := errgroup.WithContext(ctx)
	eg.SetLimit(6)
	for i, repo := range repos {
		eg.Go(func() (err error) {
			if toReview[i], err = b.prs(ectx, "/repositories/"+repo+"/pullrequests", review); err != nil {
				return fmt.Errorf("%s: %w", repo, err)
			}
			return nil
		})
	}
	eg.Go(func() (err error) {
		if mine, err = b.prs(ectx, "/workspaces/"+b.Workspace+"/pullrequests/"+url.PathEscape(me.UUID), query); err != nil {
			return fmt.Errorf("list your pull requests: %w", err)
		}
		return nil
	})
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	var items []model.Item
	for _, pr := range slices.Concat(toReview...) {
		if pr.answeredBy(me.UUID) {
			continue
		}
		it := pr.item(model.KindReview)
		it.Stage = model.StageTodo
		it.Status, it.Priority = "review requested", 3 // someone is waiting on me
		items = append(items, it)
	}
	if len(b.Repos) > 0 { // these come from the whole workspace
		mine = slices.DeleteFunc(mine, func(pr bitbucketPR) bool { return !slices.Contains(repos, pr.Destination.Repository.FullName) })
	}
	mineItems := make([]model.Item, len(mine))
	eg, ectx = errgroup.WithContext(ctx)
	eg.SetLimit(6)
	for i, pr := range mine {
		eg.Go(func() error {
			it := pr.item(model.KindChange)
			it.Stage = model.StageDoing // my open PR: work in progress
			builds, err := b.builds(ectx, it.ID)
			if err != nil {
				// Keep the PR, just without its state.
				slog.Warn("bitbucket builds", "pr", it.ID, "err", err)
				it.Status, it.Priority = "state unknown", 1
			} else {
				st := pr.state(builds)
				it.Status, it.Priority = st.String(), st.priority()
			}
			mineItems[i] = it
			return nil
		})
	}
	eg.Wait()
	return append(items, mineItems...), nil
}

// repos are the full names of the repos to look for reviews in.
func (b Bitbucket) repos(ctx context.Context) ([]string, error) {
	var out []string
	for _, r := range b.Repos {
		out = append(out, b.Workspace+"/"+r)
	}
	if len(out) > 0 {
		return out, nil
	}
	var page struct {
		Size   int `json:"size"`
		Values []struct {
			FullName string `json:"full_name"`
		} `json:"values"`
	}
	q := url.Values{"role": {"member"}, "sort": {"-updated_on"}, "pagelen": {fmt.Sprint(bitbucketRepos)}, "fields": {"size,values.full_name"}}
	if err := b.get(ctx, "/repositories/"+b.Workspace, q, &page); err != nil {
		return nil, err
	}
	for _, r := range page.Values {
		if pullID.MatchString(r.FullName + "#1") { // it goes into a URL path
			out = append(out, r.FullName)
		}
	}
	if page.Size > len(out) {
		slog.Warn("bitbucket: reviews looked for in the last updated repos only", "repos", page.Size, "looked", len(out))
	}
	return out, nil
}

// prs is one list of pull requests.
// ponytail: first page only (50 PRs per list), follow "next" if anyone ever has more.
func (b Bitbucket) prs(ctx context.Context, path string, q url.Values) ([]bitbucketPR, error) {
	var page struct {
		Size   int           `json:"size"`
		Values []bitbucketPR `json:"values"`
	}
	if err := b.get(ctx, path, q, &page); err != nil {
		return nil, err
	}
	if page.Size > len(page.Values) {
		slog.Warn("bitbucket list truncated", "path", path, "total", page.Size, "got", len(page.Values))
	}
	return page.Values, nil
}

// builds are the build statuses of the pull request with this id.
func (b Bitbucket) builds(ctx context.Context, id string) ([]bitbucketStatus, error) {
	path, err := bitbucketPath(id)
	if err != nil {
		return nil, err
	}
	var page struct {
		Values []bitbucketStatus `json:"values"`
	}
	err = b.get(ctx, path+"/statuses", url.Values{"pagelen": {"100"}, "fields": {"values.key,values.name,values.state"}}, &page)
	return page.Values, err
}

// bitbucketPath is the API path of the pull request with this id.
func bitbucketPath(id string) (string, error) {
	m := pullID.FindStringSubmatch(id)
	if m == nil {
		return "", fmt.Errorf("not a pull request: %q", id)
	}
	return "/repositories/" + m[1] + "/" + m[2] + "/pullrequests/" + m[3], nil
}

func (pr bitbucketPR) item(kind string) model.Item {
	id := fmt.Sprintf("%s#%d", pr.Destination.Repository.FullName, pr.ID)
	return model.Item{ID: id, Kind: kind, Title: id + " " + pr.Title, UpdatedAt: pr.UpdatedOn, URL: pr.Links.HTML.Href}
}

// answeredBy reports whether the user has approved it or asked for changes.
func (pr bitbucketPR) answeredBy(uuid string) bool {
	for _, p := range pr.Participants {
		if p.User.UUID == uuid && p.State != "" {
			return true
		}
	}
	return false
}

// state folds the builds and the reviewers' answers into one state.
func (pr bitbucketPR) state(builds []bitbucketStatus) prState {
	st := prState{draft: pr.Draft}
	switch {
	case slices.ContainsFunc(builds, bitbucketStatus.failed):
		st.ci = "failing"
	case slices.ContainsFunc(builds, func(s bitbucketStatus) bool { return s.State == "INPROGRESS" }):
		st.ci = "pending"
	case len(builds) > 0:
		st.ci = "passing"
	}
	said := map[string]bool{}
	for _, p := range pr.Participants {
		said[p.State] = true
	}
	switch {
	case said["changes_requested"]:
		st.review = "changes requested"
	case said["approved"]:
		st.review = "approved"
	case len(pr.Reviewers) > 0:
		st.review = "review pending"
	default:
		st.review = "no reviewers"
	}
	return st
}

func (b Bitbucket) get(ctx context.Context, path string, q url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cmp.Or(b.BaseURL, bitbucketAPI)+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(b.Email, b.Token)
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return bitbucketError(resp.StatusCode, body)
	}
	return json.Unmarshal(body, out)
}

// bitbucketError turns an error response into a short message for the footer.
func bitbucketError(code int, body []byte) error {
	switch code {
	case http.StatusUnauthorized:
		return errors.New("401 unauthorized: check the Atlassian email and API token, which must be one with scopes (press s)")
	case http.StatusForbidden:
		return errors.New("403 forbidden: the API token lacks one of the scopes read:user, read:repository and read:pullrequest")
	case http.StatusTooManyRequests:
		return errors.New("429 too many requests: name fewer repos or set a longer Refresh (press s)")
	case http.StatusServiceUnavailable: // also its answer to some wrong credentials
		return errors.New("503: Bitbucket is down, or the Atlassian email or API token is wrong (press s)")
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil || e.Error.Message == "" {
		return fmt.Errorf("HTTP %d", code)
	}
	return fmt.Errorf("HTTP %d: %s", code, e.Error.Message)
}
