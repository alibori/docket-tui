package sources

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/go-github/v93/github"
	"golang.org/x/sync/errgroup"

	"github.com/alibori/docket-tui/internal/model"
)

// shownPRComments is how many comments a pull request's details show.
const shownPRComments = 20

var (
	// pullID matches pull request ids like acme/web#88 (they go into a URL
	// path, so a repo can't be only dots).
	pullID = regexp.MustCompile(`^([A-Za-z0-9_-]+)/([A-Za-z0-9._-]*[A-Za-z0-9_-][A-Za-z0-9._-]*)#([0-9]{1,9})$`)
	// issueID matches the refs of issues, like acme/web/issues/7.
	issueID = regexp.MustCompile(`^([A-Za-z0-9_-]+)/([A-Za-z0-9._-]*[A-Za-z0-9_-][A-Za-z0-9._-]*)/issues/([0-9]{1,9})$`)
	// htmlComment is what pull request templates tell the author.
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// Details fetches one pull request's description, failing checks, reviews
// and last comments, or an issue's description and last comments.
func (g GitHub) Details(ctx context.Context, id string) (Details, error) {
	if m := issueID.FindStringSubmatch(id); m != nil {
		return g.issueDetails(ctx, m[1], m[2], m[3])
	}
	m := pullID.FindStringSubmatch(id)
	if m == nil {
		return Details{}, fmt.Errorf("not a pull request: %q", id)
	}
	owner, repo := m[1], m[2]
	n, err := strconv.Atoi(m[3])
	if err != nil {
		return Details{}, err
	}
	c, err := g.client(ctx)
	if err != nil {
		return Details{}, err
	}
	pr, _, err := c.PullRequests.Get(ctx, owner, repo, n)
	if err != nil {
		return Details{}, err
	}

	page := github.ListOptions{PerPage: 100}
	var (
		failing   []string
		checksErr error
		reviews   []*github.PullRequestReview
		inline    []*github.PullRequestComment
		comments  []*github.IssueComment
	)
	eg, ectx := errgroup.WithContext(ctx)
	eg.Go(func() error { // a token may not be allowed to read checks: show the rest
		failing, checksErr = failingChecks(ectx, c, owner, repo, pr.GetHead().GetSHA())
		return nil
	})
	eg.Go(func() (err error) {
		reviews, _, err = c.PullRequests.ListReviews(ectx, owner, repo, n, &page)
		return err
	})
	eg.Go(func() (err error) {
		inline, _, err = c.PullRequests.ListComments(ectx, owner, repo, n,
			&github.PullRequestListCommentsOptions{Sort: "created", Direction: "desc", ListOptions: page})
		return err
	})
	eg.Go(func() (err error) {
		// Oldest first, with no way to turn that around: ask for the last page.
		// ponytail: it may hold only a few, get the one before too if that is missed.
		last := github.ListOptions{PerPage: page.PerPage, Page: max(1, (pr.GetComments()+page.PerPage-1)/page.PerPage)}
		comments, _, err = c.Issues.ListComments(ectx, owner, repo, n, &github.IssueListCommentsOptions{ListOptions: last})
		return err
	})
	if err := eg.Wait(); err != nil {
		return Details{}, err
	}

	d := Details{Body: markdownText(pr.GetBody()), Total: pr.GetComments() + pr.GetReviewComments()}
	add := func(k, v string) { d.Fields = append(d.Fields, [2]string{k, model.Clean(v, false)}) }
	add("Author", pr.GetUser().GetLogin())
	add("Branch", pr.GetHead().GetRef()+" → "+pr.GetBase().GetRef())
	add("Changes", fmt.Sprintf("+%d −%d in %d files", pr.GetAdditions(), pr.GetDeletions(), pr.GetChangedFiles()))
	if checksErr != nil {
		slog.Warn("github checks", "pr", id, "err", checksErr)
		add("Checks", "couldn't be read")
	}
	d.Body = withFailing(failing, d.Body)

	say := func(who *github.User, at github.Timestamp, text string) {
		d.Comments = append(d.Comments, Comment{Author: model.Clean(who.GetLogin(), false), When: at.Time, Text: text})
	}
	for _, r := range reviews {
		verdict := map[string]string{"APPROVED": "Approved", "CHANGES_REQUESTED": "Requested changes", "DISMISSED": "Review dismissed"}[r.GetState()]
		text := strings.TrimSpace(verdict + "\n" + markdownText(r.GetBody()))
		if text == "" || r.GetState() == "PENDING" { // only its inline comments, or your own unsent one
			continue
		}
		d.Total++
		say(r.GetUser(), r.GetSubmittedAt(), text)
	}
	for _, c := range inline {
		where := c.GetPath() + " (outdated)"
		if c.GetLine() > 0 {
			where = fmt.Sprintf("%s:%d", c.GetPath(), c.GetLine())
		}
		say(c.GetUser(), c.GetCreatedAt(), model.Clean(where, false)+"\n"+markdownText(c.GetBody()))
	}
	for _, c := range comments {
		say(c.GetUser(), c.GetCreatedAt(), markdownText(c.GetBody()))
	}
	slices.SortStableFunc(d.Comments, func(a, b Comment) int { return a.When.Compare(b.When) })
	d.Comments = d.Comments[max(0, len(d.Comments)-shownPRComments):]
	return d, nil
}

// failingChecks names the failed check runs and commit statuses of a commit.
func failingChecks(ctx context.Context, c *github.Client, owner, repo, sha string) ([]string, error) {
	page := github.ListOptions{PerPage: 100}
	runs, _, err := c.Checks.ListCheckRunsForRef(ctx, owner, repo, sha, &github.ListCheckRunsOptions{ListOptions: page})
	if err != nil {
		return nil, err
	}
	status, _, err := c.Repositories.GetCombinedStatus(ctx, owner, repo, sha, &page)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range runs.CheckRuns {
		if runFailed(r) {
			names = append(names, r.GetName())
		}
	}
	for _, s := range status.Statuses {
		if s.GetState() == "failure" || s.GetState() == "error" {
			names = append(names, s.GetContext())
		}
	}
	return names, nil
}

// issueDetails is an issue's description, labels, milestone and last comments.
func (g GitHub) issueDetails(ctx context.Context, owner, repo, num string) (Details, error) {
	n, err := strconv.Atoi(num)
	if err != nil {
		return Details{}, err
	}
	c, err := g.client(ctx)
	if err != nil {
		return Details{}, err
	}
	is, _, err := c.Issues.Get(ctx, owner, repo, n)
	if err != nil {
		return Details{}, err
	}
	// Oldest first: ask for the last page, as for pull requests.
	last := github.ListOptions{PerPage: 100, Page: max(1, (is.GetComments()+99)/100)}
	comments, _, err := c.Issues.ListComments(ctx, owner, repo, n, &github.IssueListCommentsOptions{ListOptions: last})
	if err != nil {
		return Details{}, err
	}

	d := Details{Body: markdownText(is.GetBody()), Total: is.GetComments()}
	add := func(k, v string) {
		if v != "" {
			d.Fields = append(d.Fields, [2]string{k, model.Clean(v, false)})
		}
	}
	add("Author", is.GetUser().GetLogin())
	var labels []string
	for _, l := range is.Labels {
		labels = append(labels, l.GetName())
	}
	add("Labels", strings.Join(labels, ", "))
	add("Milestone", is.GetMilestone().GetTitle())
	for _, c := range comments {
		d.Comments = append(d.Comments, Comment{Author: model.Clean(c.GetUser().GetLogin(), false), When: c.GetCreatedAt().Time, Text: markdownText(c.GetBody())})
	}
	d.Comments = d.Comments[max(0, len(d.Comments)-shownPRComments):]
	return d, nil
}

// withFailing puts the names of the failing checks before a description: what
// to fix comes before what it is about.
func withFailing(failing []string, body string) string {
	if len(failing) == 0 {
		return body
	}
	return strings.TrimSpace("Checks failing: " + model.Clean(strings.Join(failing, ", "), false) + "\n\n" + body)
}

// markdownText is a description or comment as plain text: its Markdown as
// written, without the hidden notes of templates.
func markdownText(s string) string {
	s = htmlComment.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "")
	return model.ClipRunes(strings.TrimSpace(blankLines.ReplaceAllString(model.Clean(s, true), "\n\n")), maxBody)
}
