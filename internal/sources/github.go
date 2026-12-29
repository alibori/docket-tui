package sources

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/google/go-github/v93/github"
	"golang.org/x/sync/errgroup"

	"github.com/alibori/docket-tui/internal/model"
)

// GitHub lists open pull requests waiting for my review and my own open
// pull requests, with CI and review state for the latter, and the open
// issues assigned to me.
type GitHub struct {
	Orgs   []string // limit to these orgs/users; empty = all
	Issues bool     // also the open issues assigned to me
	Teams  bool     // also reviews requested from my teams, not only from me

	// For tests: token source (default gh auth token, then $GITHUB_TOKEN)
	// and API base URL (default api.github.com).
	Token   func(context.Context) (string, error)
	BaseURL string
}

// githubToken is gh's token for the host of apiURL ("" = github.com), else
// $GITHUB_TOKEN.
func githubToken(ctx context.Context, apiURL string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := []string{"auth", "token"}
	if u, err := url.Parse(apiURL); apiURL != "" && err == nil && u.Hostname() != "" {
		args = append(args, "--hostname", u.Hostname()) // else gh answers with its github.com token
	}
	out, err := exec.CommandContext(ctx, "gh", args...).Output()
	if tok := strings.TrimSpace(string(out)); err == nil && tok != "" {
		return tok, nil
	}
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		return tok, nil
	}
	return "", errors.New("no GitHub token: run `gh auth login` or set GITHUB_TOKEN")
}

// client is the API client, with the token and server of g.
func (g GitHub) client(ctx context.Context) (*github.Client, error) {
	tokenFn := g.Token
	if tokenFn == nil {
		tokenFn = func(ctx context.Context) (string, error) { return githubToken(ctx, g.BaseURL) }
	}
	tok, err := tokenFn(ctx)
	if err != nil {
		return nil, err
	}
	opts := []github.ClientOptionsFunc{github.WithAuthToken(tok), github.WithTimeout(30 * time.Second), github.WithUserAgent("docket")}
	if g.BaseURL != "" {
		u := strings.TrimRight(g.BaseURL, "/") + "/"
		opts = append(opts, github.WithURLs(&u, &u))
	}
	return github.NewClient(opts...)
}

// Fetch returns the full current set; since is ignored because open PRs are
// few and closed ones must disappear.
func (g GitHub) Fetch(ctx context.Context, _ time.Time) ([]model.Item, error) {
	c, err := g.client(ctx)
	if err != nil {
		return nil, err
	}

	asked := "user-review-requested:@me"
	if g.Teams { // not my own: CODEOWNERS can ask my team to review them
		asked = "review-requested:@me -author:@me"
	}
	toReview, err := g.search(ctx, c, "is:pr is:open", asked)
	if err != nil {
		return nil, fmt.Errorf("search review requests: %w", err)
	}
	mine, err := g.search(ctx, c, "is:pr is:open", "author:@me")
	if err != nil {
		return nil, fmt.Errorf("search my PRs: %w", err)
	}
	var assigned []*github.Issue
	if g.Issues {
		if assigned, err = g.search(ctx, c, "is:issue is:open", "assignee:@me"); err != nil {
			return nil, fmt.Errorf("search my issues: %w", err)
		}
	}

	var items []model.Item
	for _, is := range assigned {
		items = append(items, issueItem(is))
	}
	for _, is := range toReview {
		it := prItem(is, model.KindReview)
		it.Stage = model.StageTodo
		it.Status, it.Priority = "review requested", 3 // someone is waiting on me
		items = append(items, it)
	}

	// Each of my PRs needs 4 calls for CI and review state; run a few at once.
	mineItems := make([]model.Item, len(mine))
	eg, ectx := errgroup.WithContext(ctx)
	eg.SetLimit(6)
	for i, is := range mine {
		eg.Go(func() error {
			it := prItem(is, model.KindChange)
			it.Stage = model.StageDoing // my open PR: work in progress
			st, err := fetchPRState(ectx, c, is)
			if err != nil {
				// Keep the PR, just without its state.
				slog.Warn("github pr state", "pr", it.ID, "err", err)
				it.Status, it.Priority = "state unknown", 1
			} else {
				it.Status, it.Priority = st.String(), st.priority()
			}
			mineItems[i] = it
			return nil
		})
	}
	eg.Wait()
	return append(items, mineItems...), nil
}

// search runs one issue search outside archived repos, for PRs or issues
// (what: is:pr or is:issue, and is:open for only those).
// ponytail: first page only (100), paginate if anyone ever has more.
func (g GitHub) search(ctx context.Context, c *github.Client, what, who string) ([]*github.Issue, error) {
	q := what + " archived:false " + who
	switch len(g.Orgs) {
	case 0:
	case 1:
		q += " org:" + g.Orgs[0]
	default:
		q += " (org:" + strings.Join(g.Orgs, " OR org:") + ")"
	}
	advanced := true
	res, _, err := c.Search.Issues(ctx, q, &github.SearchOptions{
		Sort: "updated", AdvancedSearch: &advanced, ListOptions: github.ListOptions{PerPage: 100},
	})
	if err != nil {
		return nil, err
	}
	if res.GetTotal() > len(res.Issues) {
		slog.Warn("github search truncated", "query", q, "total", res.GetTotal(), "got", len(res.Issues))
	}
	return res.Issues, nil
}

func prItem(is *github.Issue, kind string) model.Item {
	owner, repo := repoOf(is)
	ref := fmt.Sprintf("%s/%s#%d", owner, repo, is.GetNumber())
	return model.Item{
		ID:        ref,
		Kind:      kind,
		Title:     ref + " " + is.GetTitle(),
		UpdatedAt: is.GetUpdatedAt().Time,
		URL:       is.GetHTMLURL(),
	}
}

// issueItem is an issue assigned to me, due when its milestone is. Its ref is
// the issue's address, so that its details know it isn't a pull request.
func issueItem(is *github.Issue) model.Item {
	it := prItem(is, model.KindIssue)
	it.Stage = model.StageTodo
	owner, repo := repoOf(is)
	it.Ref = fmt.Sprintf("%s/%s/issues/%d", owner, repo, is.GetNumber())
	if due := is.GetMilestone().GetDueOn(); !due.IsZero() {
		it.Due = &due.Time
	}
	return it
}

// repoOf parses ".../repos/{owner}/{repo}" from a search result.
func repoOf(is *github.Issue) (owner, repo string) {
	parts := strings.Split(strings.TrimRight(is.GetRepositoryURL(), "/"), "/")
	if len(parts) < 2 {
		return "", ""
	}
	return parts[len(parts)-2], parts[len(parts)-1]
}

// Words in a pull request's status that the UI's filters look for ("Hide
// drafts" and "CI failing"): shared so changing one can't break the other.
const (
	StatusDraft     = "draft" // the status starts with it
	StatusCIFailing = "CI ✗"
)

type prState struct {
	draft  bool
	ci     string // "passing" | "failing" | "pending" | "" (no checks)
	review string // "approved" | "changes requested" | "review pending" | "no reviewers"
}

func (s prState) String() string {
	var parts []string
	if s.draft {
		parts = append(parts, StatusDraft)
	}
	switch s.ci {
	case "passing":
		parts = append(parts, "CI ✓")
	case "failing":
		parts = append(parts, StatusCIFailing)
	case "pending":
		parts = append(parts, "CI …")
	}
	return strings.Join(append(parts, s.review), " · ")
}

// priority: 3 = needs my action, 2 = ready to merge, 1 = waiting on others.
func (s prState) priority() int {
	switch {
	case s.ci == "failing" || s.review == "changes requested":
		return 3
	case s.review == "approved" && s.ci != "pending" && !s.draft:
		return 2
	}
	return 1
}

func fetchPRState(ctx context.Context, c *github.Client, is *github.Issue) (prState, error) {
	owner, repo := repoOf(is)
	n := is.GetNumber()
	pr, _, err := c.PullRequests.Get(ctx, owner, repo, n)
	if err != nil {
		return prState{}, err
	}
	sha := pr.GetHead().GetSHA()
	runs, _, err := c.Checks.ListCheckRunsForRef(ctx, owner, repo, sha, &github.ListCheckRunsOptions{ListOptions: github.ListOptions{PerPage: 100}})
	if err != nil {
		return prState{}, err
	}
	status, _, err := c.Repositories.GetCombinedStatus(ctx, owner, repo, sha, nil)
	if err != nil {
		return prState{}, err
	}
	reviews, _, err := c.PullRequests.ListReviews(ctx, owner, repo, n, &github.ListOptions{PerPage: 100})
	if err != nil {
		return prState{}, err
	}
	return summarize(pr, runs.CheckRuns, status, reviews), nil
}

// runFailed reports whether a check run ended badly.
func runFailed(r *github.CheckRun) bool {
	switch r.GetConclusion() {
	case "failure", "timed_out", "cancelled", "action_required", "startup_failure", "stale":
		return r.GetStatus() == "completed"
	}
	return false
}

// summarize folds check runs, commit statuses and reviews into one state.
func summarize(pr *github.PullRequest, runs []*github.CheckRun, status *github.CombinedStatus, reviews []*github.PullRequestReview) prState {
	st := prState{draft: pr.GetDraft()}

	failing, pending, seen := false, false, false
	for _, r := range runs {
		seen = true
		if r.GetStatus() != "completed" {
			pending = true
			continue
		}
		failing = failing || runFailed(r)
	}
	if status.GetTotalCount() > 0 { // legacy commit statuses (non-Actions CI)
		seen = true
		switch status.GetState() {
		case "failure", "error":
			failing = true
		case "pending":
			pending = true
		}
	}
	switch {
	case failing:
		st.ci = "failing"
	case pending:
		st.ci = "pending"
	case seen:
		st.ci = "passing"
	}

	// Latest decisive review per reviewer; comments don't count, a dismissal resets.
	latest := map[string]string{}
	for _, r := range reviews {
		switch s := r.GetState(); s {
		case "APPROVED", "CHANGES_REQUESTED", "DISMISSED":
			latest[r.GetUser().GetLogin()] = s
		}
	}
	approved, changes := false, false
	for _, s := range latest {
		approved = approved || s == "APPROVED"
		changes = changes || s == "CHANGES_REQUESTED"
	}
	switch {
	case changes:
		st.review = "changes requested"
	case approved:
		st.review = "approved"
	case len(pr.RequestedReviewers)+len(pr.RequestedTeams) > 0:
		st.review = "review pending"
	default:
		st.review = "no reviewers"
	}
	return st
}
