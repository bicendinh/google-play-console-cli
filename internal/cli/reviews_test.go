package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"playops/internal/googleapi"
	"playops/internal/testutil"
)

const (
	reviewA = `{"reviewId":"gp:a","authorName":"An","comments":[{"userComment":{"text":"\tBad","starRating":1,"appVersionCode":10,"lastModified":{"seconds":"1700000000"}}}]}`
	reviewB = `{"reviewId":"gp:b","authorName":"Bo","comments":[{"userComment":{"text":"Good","starRating":5,"appVersionCode":11,"lastModified":{"seconds":"1700000100"}}},{"developerComment":{"text":"Thanks","lastModified":{"seconds":"1700000200"}}}]}`
	reviewC = `{"reviewId":"gp:c","authorName":"Chi","comments":[{"userComment":{"text":"Okay","starRating":4,"appVersionCode":11,"lastModified":{"seconds":"1700000050"}}}]}`
)

func reviewFactory(t *testing.T, handler http.HandlerFunc) Factory {
	client := testutil.Google(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	})
	return func(context.Context, string) (*googleapi.Client, error) { return client, nil }
}
func reviewPages(t *testing.T, calls *int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/com.example.app/reviews") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("token") == "" {
			fmt.Fprintf(w, `{"reviews":[%s,%s],"tokenPagination":{"nextPageToken":"next"}}`, reviewA, reviewB)
		} else {
			fmt.Fprintf(w, `{"reviews":[%s]}`, reviewC)
		}
	}
}

func TestReviewListFiltersAndPagination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		args      []string
		ids       string
		calls     int
		truncated bool
	}{
		{nil, "gp:a gp:b gp:c", 2, false},
		{[]string{"--unanswered"}, "gp:a gp:c", 2, false},
		{[]string{"--stars", "4,5"}, "gp:b gp:c", 2, false},
		{[]string{"--version-code", "11", "--unanswered"}, "gp:c", 2, false},
		{[]string{"--limit", "1"}, "gp:a", 1, true},
		{[]string{"--limit", "2"}, "gp:a gp:b", 1, true},
		{[]string{"--limit", "3"}, "gp:a gp:b gp:c", 2, false},
		{[]string{"--stars", "2"}, "", 2, false},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			calls := 0
			args := append([]string{"reviews", "list", "--app", "com.example.app"}, tc.args...)
			code, e, _ := invoke(t, path, reviewFactory(t, reviewPages(t, &calls)), args...)
			if code != 0 {
				t.Fatalf("list: %+v", e.Error)
			}
			ids := []string{}
			for _, row := range e.Data.([]any) {
				ids = append(ids, row.(map[string]any)["reviewId"].(string))
			}
			if strings.Join(ids, " ") != tc.ids || calls != tc.calls || e.Meta["truncated"] != tc.truncated {
				t.Fatalf("ids %v calls %d meta %+v", ids, calls, e.Meta)
			}
		})
	}
}
func TestReviewGetTranslates(t *testing.T) {
	code, e, _ := invoke(t, filepath.Join(t.TempDir(), "config.json"), reviewFactory(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/reviews/gp:b") || r.URL.Query().Get("translationLanguage") != "vi" {
			t.Errorf("unexpected request %s", r.URL)
		}
		fmt.Fprint(w, reviewB)
	}), "reviews", "get", "--review-id", "gp:b", "--translate", "vi", "--app", "com.example.app")
	if code != 0 {
		t.Fatalf("get: %+v", e.Error)
	}
	row := e.Data.(map[string]any)
	if row["lastModified"] != "2023-11-14T22:15:00Z" || row["reply"].(map[string]any)["text"] != "Thanks" {
		t.Fatalf("review: %+v", row)
	}
}
func TestReviewStats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	calls := 0
	factory := reviewFactory(t, reviewPages(t, &calls))
	code, e, _ := invoke(t, path, factory, "reviews", "stats", "--app", "com.example.app")
	if code != 0 {
		t.Fatalf("stats: %+v", e.Error)
	}
	d := e.Data.(map[string]any)
	stars := d["stars"].(map[string]any)
	if d["reviews"] != 3.0 || d["averageRating"] != 3.33 || stars["1"] != 1.0 || stars["2"] != 0.0 || stars["5"] != 1.0 || d["answered"] != 1.0 || d["unanswered"] != 2.0 || d["oldest"] != "2023-11-14T22:13:20Z" || d["newest"] != "2023-11-14T22:15:00Z" {
		t.Fatalf("stats: %+v", d)
	}
	code, e, _ = invoke(t, path, factory, "reviews", "stats", "--stars", "2", "--app", "com.example.app")
	if d = e.Data.(map[string]any); code != 0 || d["averageRating"] != nil || e.Meta["dataStatus"] != "no_data" {
		t.Fatalf("no reviews must not become a zero rating: %+v", e)
	}
}
func TestReviewReply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		name, review string
		args         []string
		status       int
		response     string
		code, writes int
		action       string
		errorCode    string
	}{
		{"create", reviewA, []string{"--text", " Sorry "}, 200, `{"result":{"replyText":"Sorry","lastEdited":{"seconds":"1700000300"}}}`, 0, 1, "created", ""},
		{"edit", reviewB, []string{"--text", "Sorry", "--edit"}, 200, `{"result":{"replyText":"Sorry"}}`, 0, 1, "edited", ""},
		{"unchanged", reviewB, []string{"--text", "Thanks", "--edit"}, 200, `{}`, 0, 0, "unchanged", ""},
		{"existing", reviewB, []string{"--text", "Sorry"}, 200, `{}`, 4, 0, "", "CONFLICT"},
		{"nothing to edit", reviewA, []string{"--text", "Sorry", "--edit"}, 200, `{}`, 4, 0, "", "CONFLICT"},
		{"rejected", reviewA, []string{"--text", "Sorry"}, 400, `{"error":{"code":400,"message":"too long"}}`, 2, 1, "", "GOOGLE_REJECTED"},
		{"rate limited", reviewA, []string{"--text", "Sorry"}, 429, `{"error":{"code":429,"message":"quota"}}`, 5, 1, "", "SERVICE_UNAVAILABLE"},
		{"server error", reviewA, []string{"--text", "Sorry"}, 503, `{"error":{"code":503,"message":"down"}}`, 4, 1, "", "REPLY_OUTCOME_UNKNOWN"},
		{"missing result", reviewA, []string{"--text", "Sorry"}, 200, `{}`, 4, 1, "", "REPLY_OUTCOME_UNKNOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			factory := reviewFactory(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					fmt.Fprint(w, tc.review)
					return
				}
				writes++
				var body struct{ ReplyText string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ReplyText != "Sorry" || !strings.HasSuffix(r.URL.Path, "/reviews/gp:x:reply") {
					t.Errorf("reply %s %+v %v", r.URL.Path, body, err)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			})
			args := append([]string{"reviews", "reply", "--review-id", "gp:x", "--confirm", "--app", "com.example.app"}, tc.args...)
			code, e, _ := invoke(t, path, factory, args...)
			if code != tc.code || writes != tc.writes {
				t.Fatalf("code %d writes %d: %+v", code, writes, e)
			}
			if tc.errorCode != "" {
				if e.Error == nil || e.Error.Code != tc.errorCode || e.Error.Retryable {
					t.Fatalf("error: %+v", e.Error)
				}
			} else if e.Data.(map[string]any)["action"] != tc.action {
				t.Fatalf("data: %+v", e.Data)
			}
		})
	}
}
func TestReviewInputsAreCheckedOffline(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	file := filepath.Join(dir, "reply.txt")
	if err := os.WriteFile(file, []byte(strings.Repeat("ế", 350)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reply := []string{"reviews", "reply", "--app", "com.example.app", "--review-id", "gp:a"}
	code, e, _ := invoke(t, path, offline(t), append(reply, "--text-file", file, "--dry-run")...)
	if code != 0 || e.Data.(map[string]any)["characters"] != 350.0 || e.Data.(map[string]any)["serverValidated"] != false {
		t.Fatalf("dry run: %+v", e)
	}
	for _, args := range [][]string{
		append(reply[:len(reply):len(reply)], "--text", "Hi"),
		append(reply[:len(reply):len(reply)], "--confirm"),
		append(reply[:len(reply):len(reply)], "--confirm", "--text", "  "),
		append(reply[:len(reply):len(reply)], "--confirm", "--text", strings.Repeat("a", 351)),
		append(reply[:len(reply):len(reply)], "--confirm", "--text", "Hi", "--text-file", file),
		{"reviews", "get", "--app", "com.example.app", "--review-id", "../x"},
		{"reviews", "list", "--app", "com.example.app", "--stars", "6"},
		{"reviews", "list", "--app", "com.example.app", "--limit", "-1"},
		{"reviews", "list", "--app", "com.example.app", "--translate", "??"},
		{"reviews", "stats", "--app", "com.example.app", "--version-code", "0"},
	} {
		if code, e, _ := invoke(t, path, offline(t), args...); code != 2 || e.Error == nil {
			t.Fatalf("%v: %d %+v", args, code, e)
		}
	}
}
