package consume

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/gzydong/go-chat/internal/entity"
)

func (h *Handler) onConsumeNewsPublish(ctx context.Context, body []byte) {
	var in entity.SubEventNewsPublishPayload
	if err := json.Unmarshal(body, &in); err != nil {
		slog.Error("[ChatSubscribe] onConsumeNewsPublish Unmarshal err", "error", err.Error())
		return
	}

	data := Message(entity.PushEventNewsPublish, entity.SubEventNewsPublishPayload{
		CategoryId: in.CategoryId,
		Title:      in.Title,
	})

	for session := range h.serv.SessionManager().Iterator() {
		if session.UserId() <= 0 {
			continue
		}
		if err := session.Write(data); err != nil {
			slog.Error("session write news publish error", "error", err)
		}
	}
}
