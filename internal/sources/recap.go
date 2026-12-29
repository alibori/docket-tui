package sources

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/go-github/v93/github"
	"golang.org/x/sync/errgroup"
)

// Recap lists my pull requests merged since then, and those of others I
// reviewed.
func (g GitHub) Recap(ctx context.Context, since time.Time) ([]string, error) {
	c, err := g.client(ctx)
	if err != nil {
		return nil, err
	}
	from := since.UTC().Format(time.RFC3339)
	merged, err := g.search(ctx, c, "is:pr", "author:@me merged:>="+from)
	if err != nil {
		return nil, fmt.Errorf("search my merged PRs: %w", err)
	}
	// Search knows who reviewed, not when: the reviews tell.
	seen, err := g.search(ctx, c, "is:pr", "reviewed-by:@me -author:@me updated:>="+from)
	if err != nil {
		return nil, fmt.Errorf("search my reviews: %w", err)
	}
	mine := make([]bool, len(seen))
	if len(seen) > 0 {
		me, _, err := c.Users.Get(ctx, "")
		if err != nil {
			return nil, fmt.Errorf("who am I: %w", err)
		}
		eg, ectx := errgroup.WithContext(ctx)
		eg.SetLimit(6)
		for i, is := range seen {
			eg.Go(func() error {
				owner, repo := repoOf(is)
				// ponytail: the first 100 reviews, oldest first; read the last page if anyone has more on one PR.
				reviews, _, err := c.PullRequests.ListReviews(ectx, owner, repo, is.GetNumber(), &github.ListOptions{PerPage: 100})
				if err != nil {
					return fmt.Errorf("reviews of %s/%s#%d: %w", owner, repo, is.GetNumber(), err)
				}
				for _, r := range reviews { // one I haven't sent yet has no date
					if r.GetUser().GetLogin() == me.GetLogin() && !r.GetSubmittedAt().Before(since) {
						mine[i] = true
					}
				}
				return nil
			})
		}
		if err := eg.Wait(); err != nil {
			return nil, err
		}
	}

	var lines []string
	for _, is := range merged {
		lines = append(lines, "Merged "+prItem(is, "").Title)
	}
	for i, is := range seen {
		if mine[i] {
			lines = append(lines, "Reviewed "+prItem(is, "").Title)
		}
	}
	return lines, nil
}

// Recap lists the issues assigned to me that became done since then,
// whatever the source's own JQL, which mostly leaves done ones out.
func (j *Jira) Recap(ctx context.Context, since time.Time) ([]string, error) {
	when := "statusCategoryChangedDate"
	if j.DataCenter { // no such field there; misses issues closed without a resolution
		when = "resolved"
	}
	// Relative: Jira reads a date in the time zone of the user's profile.
	ago := int(math.Ceil(time.Since(since).Minutes()))
	items, err := j.search(ctx, fmt.Sprintf(`assignee = currentUser() AND statusCategory = Done AND %s >= "-%dm"`, when, ago))
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, it := range items {
		lines = append(lines, it.Title)
	}
	return lines, nil
}
