package shushu

import (
	"context"
	"net/http"
	"time"
)

// PeakRankLeaderboard is the full leaderboard snapshot for the current season.
type PeakRankLeaderboard struct {
	SeasonNo  int64            `json:"season_no"`
	Total     int              `json:"total"`
	FetchedAt time.Time        `json:"fetched_at"`
	ExpiresAt time.Time        `json:"expires_at"`
	Players   []PeakRankPlayer `json:"players"`
}

// PeakRankPlayer is one public leaderboard row. TotalFight is nil when unknown.
type PeakRankPlayer struct {
	Rank           int        `json:"rank"`
	PeakScore      int64      `json:"peak_score"`
	PlayerRef      string     `json:"player_ref"`
	Anonymous      bool       `json:"anonymous"`
	Nickname       string     `json:"nickname"`
	AvatarURL      string     `json:"avatar_url"`
	TotalFight     *int64     `json:"total_fight"`
	RankName       string     `json:"rank_name,omitempty"`
	CountFetchedAt *time.Time `json:"count_fetched_at,omitempty"`
}

// PeakRankLeaderboard reads the latest five-minute leaderboard snapshot.
func (c *Client) PeakRankLeaderboard(ctx context.Context, opts *RequestOptions) (*Response[Data[PeakRankLeaderboard]], error) {
	return request[Data[PeakRankLeaderboard]](ctx, c, http.MethodGet, "/v1/df/peak-rank/leaderboard", nil, nil, opts.key())
}
