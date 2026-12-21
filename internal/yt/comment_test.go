package yt

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestPostComment(t *testing.T) {
	c, tr := newSessionTestClient(t)
	const videoID = "jNQXAC9IVRw"
	if _, err := c.PostComment(t.Context(), videoID, "", "hello"); !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("signed out: %v", err)
	}
	tr.login(t, c, "writer")
	if _, err := c.PostComment(t.Context(), videoID, "", "  \n"); err == nil {
		t.Fatal("accepted empty comment")
	}
	for _, tc := range []struct {
		root, path, key, params string
	}{
		{"", "create_comment", "createCommentParams", "EgtqTlFYQUM5SVZSdyoAUAc%3D"},
		{"Ugws8WkM4-stbgyJzI54AaABAg", "create_comment_reply", "createReplyParams", "EgtqTlFYQUM5SVZSdyIaVWd3czhXa000LXN0Ymd5SnpJNTRBYUFCQWcqAggAUAc%3D"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				cm, err := c.PostComment(t.Context(), videoID, tc.root, "  好 \"视频\"!  ")
				if err == nil && (cm.ID != "new" || cm.Author != "@me" || cm.Text != "published") {
					t.Errorf("created comment: %+v", cm)
				}
				done <- err
			}()
			r := tr.next(t, "/youtubei/v1/comment/"+tc.path)
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer access-writer" {
				t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if getPath(body, "context", "client", "clientName") != "TVHTML5" || body[tc.key] != tc.params || body["commentText"] != "好 \"视频\"!" {
				t.Errorf("wrong payload: %v", body)
			}
			r.respond(200, `{
				"actionResult":{"status":"STATUS_SUCCEEDED"},
				"contents":[{"commentRenderer":{"trackingParams":"placeholder"}}],
				"actions":[{"listMutationCommand":{"operations":[{"insertItemSectionContent":{"contents":[
					{"commentThreadRenderer":{"comment":{"commentRenderer":{
						"commentId":"new","authorText":{"simpleText":"@me"},"contentText":{"runs":[{"text":"published"}]}
					}}}}
				]}}]}}]
			}`)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPostCommentResult(t *testing.T) {
	c, tr := newSessionTestClient(t)
	tr.login(t, c, "writer")
	for _, tc := range []struct {
		body, wantErr string
	}{
		{`{"actionResult":{"status":"STATUS_FAILED","feedbackText":{"runs":[{"text":"Comments disabled"}]}}}`, "Comments disabled"},
		{`{}`, "yt: 无法确认评论是否已发布"},
		{`{"actionResult":{"status":"STATUS_SUCCEEDED"}}`, ""},
	} {
		done := make(chan error, 1)
		go func() {
			_, err := c.PostComment(t.Context(), "jNQXAC9IVRw", "", "hello")
			done <- err
		}()
		tr.next(t, "/youtubei/v1/comment/create_comment").respond(200, tc.body)
		if err := <-done; (err == nil) != (tc.wantErr == "") || err != nil && err.Error() != tc.wantErr {
			t.Errorf("%s: %v, want %q", tc.body, err, tc.wantErr)
		}
	}
}
