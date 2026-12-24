# User reviews

```sh
playops reviews list --unanswered --stars 1,2
playops reviews list --version-code 123 --translate en --limit 20
playops reviews get --review-id REVIEW_ID
playops reviews stats --version-code 123
```

`list` follows every page unless `--limit` is set; `meta.truncated` reports that
more reviews may exist. Filters run locally after each page is fetched.
`reply` is null when the developer has not answered. With `--translate`, `text`
is translated and `originalText` keeps the source when Google translated it.

The Google API only returns recent reviews that contain text, about the last
seven days. Use Play Console for older reviews and complete history.

## Rating statistics

`reviews stats` returns the review count, `averageRating` (two decimals), the
number of reviews per star, answered/unanswered counts and the period covered by
`oldest`/`newest`. It describes only the reviews returned by the API and matching
the filters. It is **not** the app's store rating: star-only ratings and older
reviews are missing. `averageRating` is null, not zero, when nothing matches.
For exported daily rating data, use [`playops stats ratings`](metrics.md).

## Reply or edit a reply

```sh
playops reviews reply --review-id REVIEW_ID --text "Thanks, fixed in 1.2.1." --dry-run
playops reviews reply --review-id REVIEW_ID --text "Thanks, fixed in 1.2.1." --confirm
playops reviews reply --review-id REVIEW_ID --text-file reply.txt --edit --confirm
```

Replies are public. A review has one developer reply, and Google overwrites it on
every write, so the CLI reads the review first: replying to an answered review
fails with `CONFLICT` unless `--edit` is passed, and `--edit` fails when there is
no reply. The result includes `previousReply`. An edit with identical text makes
no write and returns `action: unchanged`. A reply cannot be deleted by the API.

Text is limited to 350 characters, and Google strips HTML tags; check the applied
text in `reply.text`. `REPLY_OUTCOME_UNKNOWN` (exit 4) means Google may have
applied the reply: run `reviews get` before any further write.

The service account needs the **Reply to reviews** permission in Play Console to
reply. Google applies separate, low quotas to review requests.
