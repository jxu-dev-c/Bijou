package yt

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// PostComment publishes a video comment or, when rootID is set, a reply
// in that top-level comment's thread.
func (c *Client) PostComment(ctx context.Context, videoID, rootID, message string) (Comment, error) {
	tok, gen := c.oauthSession()
	if !hasOAuthSession(tok) {
		return Comment{}, ErrNeedLogin
	}
	if !videoIDRe.MatchString(videoID) {
		return Comment{}, fmt.Errorf("yt: 无效视频 ID %q", videoID)
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return Comment{}, errors.New("yt: 评论不能为空")
	}

	// InnerTube's protobuf starts with the video ID (field 2). Replies
	// need their own endpoint, the root ID (4) and an explicit index of 0
	// in field 5. Both end with the TV client number (10).
	path, key := "comment/create_comment", "createCommentParams"
	params := append([]byte{0x12, byte(len(videoID))}, videoID...)
	if rootID == "" {
		params = append(params, 0x2a, 0)
	} else {
		path, key = "comment/create_comment_reply", "createReplyParams"
		params = binary.AppendUvarint(append(params, 0x22), uint64(len(rootID)))
		params = append(params, rootID...)
		params = append(params, 0x2a, 2, 0x08, 0)
	}
	params = append(params, 0x50, 7)
	doc, err := c.postTVWithToken(ctx, path, map[string]any{
		key:           url.QueryEscape(base64.StdEncoding.EncodeToString(params)),
		"commentText": message,
	}, func(ctx context.Context, refresh bool) (string, error) {
		// A 401 retry must never post under a different account.
		return c.accessTokenForSession(ctx, refresh, tok, gen)
	})
	if err != nil {
		return Comment{}, err
	}

	result := asMap(doc["actionResult"])
	status := asString(result["status"])
	if status != "" && status != "STATUS_SUCCEEDED" {
		if reason := textOf(result["feedbackText"]); reason != "" {
			return Comment{}, errors.New(reason)
		}
		return Comment{}, errors.New("yt: 评论发布失败")
	}
	if page := parseCommentsResponse(doc); len(page.Items) != 0 {
		return page.Items[0], nil
	}
	// YouTube can confirm a write without returning the new renderer.
	// Don't invite a duplicate post or invent an ID that could be replied to.
	if status == "STATUS_SUCCEEDED" {
		return Comment{}, nil
	}
	return Comment{}, errors.New("yt: 无法确认评论是否已发布")
}
