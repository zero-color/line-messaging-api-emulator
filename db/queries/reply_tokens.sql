-- name: CreateReplyTokens :copyfrom
INSERT INTO reply_tokens (
    token,
    bot_id,
    user_id
) VALUES (
    $1, $2, $3
);

-- name: GetReplyToken :one
SELECT * FROM reply_tokens
WHERE bot_id = @bot_id AND token = @token;

-- name: GetReplyStats :one
-- Reply tokens the bot's webhook events issued since the given time, how many of them the bot replied to,
-- and the seconds from issuing each token to its first reply (percentiles are NULL and the max is 0 without replies).
-- Push and multicast sends since the same time are counted alongside, so a bot that pushes instead of replying shows up.
WITH issued AS (
    SELECT
        count(*) AS reply_tokens,
        count(first_reply.created_at) AS replied,
        percentile_cont(ARRAY[0.5, 0.95, 0.99]::float8[]) WITHIN GROUP (ORDER BY extract(epoch FROM first_reply.created_at - rt.created_at)::float8)::float8[] AS reply_seconds_percentiles,
        COALESCE(max(extract(epoch FROM first_reply.created_at - rt.created_at)), 0)::float8 AS max_reply_seconds
    FROM reply_tokens rt
    LEFT JOIN LATERAL (
        SELECT min(m.created_at) AS created_at FROM messages m
        WHERE m.message_type = 'reply' AND m.recipient_id = rt.token AND m.bot_id = rt.bot_id
    ) first_reply ON true
    WHERE rt.bot_id = @bot_id AND rt.created_at >= @since
), sent AS (
    SELECT
        count(*) FILTER (WHERE m.message_type = 'push') AS push_messages,
        count(*) FILTER (WHERE m.message_type = 'multicast') AS multicast_messages
    FROM messages m
    WHERE m.bot_id = @bot_id AND m.message_type IN ('push', 'multicast') AND m.created_at >= @since
)
SELECT issued.reply_tokens, issued.replied, issued.reply_seconds_percentiles, issued.max_reply_seconds, sent.push_messages, sent.multicast_messages
FROM issued, sent;
