package googleapi

import (
	"context"

	pub "google.golang.org/api/androidpublisher/v3"
	"playops/internal/fault"
)

const reviewPageSize = 100

// Reviews follows pagination and returns reviews accepted by keep, in Google's
// order. A positive limit stops early; truncated reports that more pages or
// matching reviews may exist.
func (c *Client) Reviews(ctx context.Context, app, translation string, limit int, keep func(*pub.Review) bool) (rows []*pub.Review, truncated bool, err error) {
	rows, err = pages(func(token string) ([]*pub.Review, string, error) {
		call := c.Publisher.Reviews.List(app).MaxResults(reviewPageSize).Context(ctx)
		if token != "" {
			call = call.Token(token)
		}
		if translation != "" {
			call = call.TranslationLanguage(translation)
		}
		r, e := call.Do()
		if e != nil {
			return nil, "", e
		}
		next := ""
		if r.TokenPagination != nil {
			next = r.TokenPagination.NextPageToken
		}
		matched := []*pub.Review{}
		for _, review := range r.Reviews {
			if review != nil && (keep == nil || keep(review)) {
				matched = append(matched, review)
			}
		}
		if limit > 0 {
			// limit tracks the remaining capacity across pages.
			if len(matched) >= limit {
				truncated = len(matched) > limit || next != ""
				return matched[:limit], "", nil
			}
			limit -= len(matched)
		}
		return matched, next, nil
	})
	return rows, truncated, err
}
func (c *Client) Review(ctx context.Context, app, id, translation string) (*pub.Review, error) {
	call := c.Publisher.Reviews.Get(app, id).Context(ctx)
	if translation != "" {
		call = call.TranslationLanguage(translation)
	}
	return call.Do()
}

// ReplyReview creates the public developer reply or overwrites the existing one.
func (c *Client) ReplyReview(ctx context.Context, app, id, text string) (*pub.ReviewReplyResult, error) {
	r, err := c.Publisher.Reviews.Reply(app, id, &pub.ReviewsReplyRequest{ReplyText: text}).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	if r.Result == nil {
		return nil, fault.New("INVALID_RESPONSE", "Google did not return the applied reply", 5)
	}
	return r.Result, nil
}
