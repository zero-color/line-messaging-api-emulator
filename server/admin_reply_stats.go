package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/zero-color/line-messaging-api-emulator/api/adminapi"
	"github.com/zero-color/line-messaging-api-emulator/db"
)

// GetReplyStats counts the reply tokens a bot was issued since the given time and how the bot replied to them
func (s *server) GetReplyStats(ctx context.Context, request adminapi.GetReplyStatsRequestObject) (adminapi.GetReplyStatsResponseObject, error) {
	queries := db.FromContext(ctx).Queries()
	bot, err := queries.GetBotByUserID(ctx, request.BotId)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return adminapi.GetReplyStats404JSONResponse(newAdminError("NOT_FOUND", fmt.Sprintf("Bot with user ID %s not found", request.BotId))), nil
		}
		return adminapi.GetReplyStats500JSONResponse(newAdminError("INTERNAL_ERROR", err.Error())), nil
	}

	stats, err := queries.GetReplyStats(ctx, db.GetReplyStatsParams{
		BotID: bot.ID,
		Since: pgtype.Timestamptz{Time: request.Params.Since, Valid: true},
	})
	if err != nil {
		return adminapi.GetReplyStats500JSONResponse(newAdminError("INTERNAL_ERROR", fmt.Sprintf("Failed to get reply stats: %v", err))), nil
	}

	resp := adminapi.ReplyStatsResponse{
		ReplyTokens:       stats.ReplyTokens,
		Replied:           stats.Replied,
		Unreplied:         stats.ReplyTokens - stats.Replied,
		PushMessages:      stats.PushMessages,
		MulticastMessages: stats.MulticastMessages,
	}
	if stats.Replied > 0 {
		percentiles := stats.ReplySecondsPercentiles
		resp.ReplySeconds = &adminapi.ReplySeconds{
			P50: percentiles[0],
			P95: percentiles[1],
			P99: percentiles[2],
			Max: stats.MaxReplySeconds,
		}
	}
	return adminapi.GetReplyStats200JSONResponse(resp), nil
}
