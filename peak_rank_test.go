package shushu

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestPeakRankLeaderboard(t *testing.T) {
	const path = "/v1/df/peak-rank/leaderboard"
	const raw = `{"data":{"season_no":12,"total":2,"fetched_at":"2026-12-12T08:00:00Z","expires_at":"2026-12-12T08:05:00Z","players":[{"rank":1,"peak_score":3500,"player_ref":"masked-a","anonymous":true,"nickname":"匿名玩家","avatar_url":"https://example.com/default.png","total_fight":null},{"rank":2,"peak_score":3400,"player_ref":"masked-b","anonymous":false,"nickname":"示例","avatar_url":"","total_fight":0,"rank_name":"巅峰","count_fetched_at":"2026-12-12T08:01:00Z"}]}}`
	client := newTaskClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch key := r.Header.Get("Idempotency-Key"); key {
		case "", "board:1":
			assertTaskRequest(t, r, http.MethodGet, path, key, "")
			w.Header().Set("X-Request-Id", key)
			_, _ = io.WriteString(w, raw)
		case "expired":
			assertTaskRequest(t, r, http.MethodGet, path, key, "")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":"service_unavailable"}`)
		default:
			t.Errorf("unexpected idempotency key %q", key)
		}
	})
	ctx := context.Background()
	for _, opts := range []*RequestOptions{nil, {IdempotencyKey: "board:1"}} {
		reply, err := client.PeakRankLeaderboard(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		board := reply.Body.Data
		if reply.RequestID != opts.key() || string(reply.RawBody) != raw || board.SeasonNo != 12 || board.Total != 2 || len(board.Players) != 2 ||
			board.ExpiresAt.Sub(board.FetchedAt) != 5*time.Minute {
			t.Fatalf("unexpected leaderboard: %+v", board)
		}
		unknown, zero := board.Players[0], board.Players[1]
		if unknown.Rank != 1 || unknown.PeakScore != 3500 || unknown.PlayerRef != "masked-a" || !unknown.Anonymous ||
			unknown.Nickname != "匿名玩家" || unknown.AvatarURL != "https://example.com/default.png" ||
			unknown.TotalFight != nil || unknown.RankName != "" || unknown.CountFetchedAt != nil ||
			zero.TotalFight == nil || *zero.TotalFight != 0 || zero.RankName != "巅峰" || zero.CountFetchedAt == nil ||
			zero.CountFetchedAt.Sub(board.FetchedAt) != time.Minute {
			t.Fatalf("unexpected leaderboard players: %+v", board.Players)
		}
	}
	_, err := client.PeakRankLeaderboard(ctx, &RequestOptions{IdempotencyKey: "expired"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusServiceUnavailable || apiErr.Code != "service_unavailable" {
		t.Fatalf("unexpected expired leaderboard response: %v", err)
	}
}
