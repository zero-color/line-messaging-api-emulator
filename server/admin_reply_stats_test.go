package server_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zero-color/line-messaging-api-emulator/api/adminapi"
	"github.com/zero-color/line-messaging-api-emulator/db"
)

func TestGetReplyStats(t *testing.T) {
	ctx, dbClient, baseURL := newRichMenuTestServer(t)

	text := []map[string]any{{"type": "text", "text": "hello"}}
	tap := func(t *testing.T, bot db.Bot) string {
		t.Helper()
		user := createTestUser(ctx, t, dbClient, &bot)
		var event struct {
			ReplyToken string `json:"replyToken"`
		}
		status := callAPI(t, baseURL, http.MethodPost, "/admin/bots/"+bot.UserID+"/users/"+user.UserID+"/events", "",
			map[string]any{"type": "postback", "postback": map[string]any{"data": "action=tap"}}, &event)
		require.Equal(t, http.StatusOK, status)
		require.NotEmpty(t, event.ReplyToken)
		return event.ReplyToken
	}
	send := func(t *testing.T, bot db.Bot, path string, body map[string]any) {
		t.Helper()
		require.Equal(t, http.StatusOK, callAPI(t, baseURL, http.MethodPost, path, bot.UserID, body, nil))
	}
	reply := func(t *testing.T, bot db.Bot, replyToken string) {
		t.Helper()
		send(t, bot, "/v2/bot/message/reply", map[string]any{"replyToken": replyToken, "messages": text})
	}
	// Every request in a test shares one transaction and so one CURRENT_TIMESTAMP;
	// moving the issue time back stands in for the time the bot took to reply.
	issuedAgo := func(t *testing.T, replyToken string, ago time.Duration) {
		t.Helper()
		_, err := dbClient.Exec(ctx, "UPDATE reply_tokens SET created_at = created_at - make_interval(secs => $2) WHERE token = $1", replyToken, ago.Seconds())
		require.NoError(t, err)
	}
	getStats := func(t *testing.T, bot db.Bot, since time.Time) adminapi.ReplyStatsResponse {
		t.Helper()
		var stats adminapi.ReplyStatsResponse
		status := callAPI(t, baseURL, http.MethodGet, "/admin/bots/"+bot.UserID+"/reply-stats?since="+url.QueryEscape(since.Format(time.RFC3339)), "", nil, &stats)
		require.Equal(t, http.StatusOK, status)
		return stats
	}

	t.Run("counts issued, replied and unreplied tokens with reply latency percentiles, leaving out other bots", func(t *testing.T) {
		bot := createTestBot(ctx, t, dbClient, true)
		otherBot := createTestBot(ctx, t, dbClient, true)
		user := createTestUser(ctx, t, dbClient, &bot)

		fast := tap(t, bot)
		slow := tap(t, bot)
		tap(t, bot)
		tap(t, bot)
		reply(t, bot, fast)
		reply(t, bot, slow)
		issuedAgo(t, fast, 2*time.Second)
		issuedAgo(t, slow, 4*time.Second)
		send(t, bot, "/v2/bot/message/push", map[string]any{"to": user.UserID, "messages": text})
		send(t, bot, "/v2/bot/message/multicast", map[string]any{"to": []string{user.UserID}, "messages": text})
		send(t, bot, "/v2/bot/message/broadcast", map[string]any{"messages": text})

		otherToken := tap(t, otherBot)
		reply(t, otherBot, otherToken)
		issuedAgo(t, otherToken, 30*time.Second)
		send(t, otherBot, "/v2/bot/message/push", map[string]any{"to": user.UserID, "messages": text})

		stats := getStats(t, bot, time.Now().Add(-time.Hour))

		assert.Equal(t, int64(4), stats.ReplyTokens)
		assert.Equal(t, int64(2), stats.Replied)
		assert.Equal(t, int64(2), stats.Unreplied)
		assert.Equal(t, int64(1), stats.PushMessages)
		assert.Equal(t, int64(1), stats.MulticastMessages)
		require.NotNil(t, stats.ReplySeconds)
		// Continuous percentiles of {2, 4}: p = 2 + 2*fraction
		assert.InDelta(t, 3.0, stats.ReplySeconds.P50, 1e-6)
		assert.InDelta(t, 3.9, stats.ReplySeconds.P95, 1e-6)
		assert.InDelta(t, 3.98, stats.ReplySeconds.P99, 1e-6)
		assert.InDelta(t, 4.0, stats.ReplySeconds.Max, 1e-6)
	})

	t.Run("tokens issued before since are left out", func(t *testing.T) {
		bot := createTestBot(ctx, t, dbClient, true)
		old := tap(t, bot)
		reply(t, bot, old)
		issuedAgo(t, old, 2*time.Hour)
		tap(t, bot)

		stats := getStats(t, bot, time.Now().Add(-time.Hour))

		assert.Equal(t, int64(1), stats.ReplyTokens)
		assert.Equal(t, int64(0), stats.Replied)
		assert.Equal(t, int64(1), stats.Unreplied)
		assert.Nil(t, stats.ReplySeconds)
	})

	t.Run("nothing is counted when everything happened before since", func(t *testing.T) {
		bot := createTestBot(ctx, t, dbClient, true)
		user := createTestUser(ctx, t, dbClient, &bot)
		reply(t, bot, tap(t, bot))
		send(t, bot, "/v2/bot/message/push", map[string]any{"to": user.UserID, "messages": text})

		assert.Equal(t, adminapi.ReplyStatsResponse{}, getStats(t, bot, time.Now().Add(time.Hour)))
	})

	t.Run("unknown bot returns not found and a missing since is rejected", func(t *testing.T) {
		bot := createTestBot(ctx, t, dbClient, true)

		assert.Equal(t, http.StatusNotFound, callAPI(t, baseURL, http.MethodGet, "/admin/bots/Uunknown/reply-stats?since=2026-01-01T00:00:00Z", "", nil, nil))
		assert.Equal(t, http.StatusBadRequest, callAPI(t, baseURL, http.MethodGet, "/admin/bots/"+bot.UserID+"/reply-stats", "", nil, nil))
	})
}
