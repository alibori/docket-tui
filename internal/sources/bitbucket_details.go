package sources

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/alibori/docket-tui/internal/model"
)

// Details fetches one pull request's description, failing builds, reviews
// and last comments.
func (b Bitbucket) Details(ctx context.Context, id string) (Details, error) {
	path, err := bitbucketPath(id)
	if err != nil {
		return Details{}, err
	}
	var (
		pr       bitbucketPR
		builds   []bitbucketStatus
		comments struct {
			Values []struct {
				CreatedOn time.Time        `json:"created_on"`
				User      bitbucketAccount `json:"user"`
				Pending   bool             `json:"pending"`
				Content   struct {
					Raw string `json:"raw"`
				} `json:"content"`
				Inline *struct {
					Path     string `json:"path"`
					From, To int    // line before and after the change; 0 = none
				} `json:"inline"`
				Resolution *struct{} `json:"resolution"`
			} `json:"values"`
		}
	)
	eg, ectx := errgroup.WithContext(ctx)
	eg.Go(func() error { return b.get(ectx, path, nil, &pr) })
	eg.Go(func() (err error) {
		builds, err = b.builds(ectx, id)
		return err
	})
	eg.Go(func() error {
		return b.get(ectx, path+"/comments", url.Values{"sort": {"-created_on"}, "q": {"deleted=false"}, "pagelen": {fmt.Sprint(shownPRComments)}}, &comments)
	})
	if err := eg.Wait(); err != nil {
		return Details{}, err
	}

	var failing, reviews []string
	for _, s := range builds {
		if s.failed() {
			failing = append(failing, cmp.Or(s.Name, s.Key))
		}
	}
	for _, p := range pr.Participants {
		said := map[string]string{"approved": "approved", "changes_requested": "requested changes"}[p.State]
		if said == "" && p.Role == "REVIEWER" {
			said = "not yet"
		}
		if said != "" {
			reviews = append(reviews, p.User.DisplayName+" "+said)
		}
	}
	d := Details{Body: withFailing(failing, markdownText(pr.Summary.Raw))}
	for _, f := range [][2]string{{"Author", pr.Author.DisplayName}, {"Branch", pr.Source.Branch.Name + " → " + pr.Destination.Branch.Name},
		{"Reviews", strings.Join(reviews, ", ")}} {
		d.Fields = append(d.Fields, [2]string{f[0], model.Clean(f[1], false)})
	}
	for _, c := range comments.Values {
		if c.Pending { // yours, not sent yet
			continue
		}
		text := markdownText(c.Content.Raw)
		if c.Inline != nil {
			where := c.Inline.Path
			if line := cmp.Or(c.Inline.To, c.Inline.From); line > 0 { // From: a line the change removes
				where += fmt.Sprintf(":%d", line)
			}
			if c.Resolution != nil {
				where += " (resolved)"
			}
			text = model.Clean(where, false) + "\n" + text
		}
		d.Comments = append(d.Comments, Comment{Author: model.Clean(cmp.Or(c.User.DisplayName, "Unknown"), false), When: c.CreatedOn, Text: text})
	}
	slices.Reverse(d.Comments) // they came newest first
	d.Total = max(pr.CommentCount, len(d.Comments))
	return d, nil
}
