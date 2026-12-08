package shushu

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// CraftingStation identifies a manufacturing station.
type CraftingStation string

const (
	CraftingStationTech      CraftingStation = "tech"
	CraftingStationWorkbench CraftingStation = "workbench"
	CraftingStationPharmacy  CraftingStation = "pharmacy"
	CraftingStationArmory    CraftingStation = "armory"
)

// CraftingRecommendationsOptions filters the rankings. Each zero value omits its filter.
type CraftingRecommendationsOptions struct {
	Station        CraftingStation
	Level          int // 1–3.
	IdempotencyKey string
}

// CraftingRecommendations is a batch of crafting profit rankings.
type CraftingRecommendations struct {
	GeneratedAt      int64             `json:"generated_at"`       // Unix seconds.
	MarketReceivedAt *int64            `json:"market_received_at"` // Unix seconds, or nil.
	Rankings         []CraftingRanking `json:"rankings"`
}

// CraftingRanking lists recipes for one station and level, best hourly gross profit first.
type CraftingRanking struct {
	Station CraftingStation      `json:"station"`
	Level   int                  `json:"level"`
	Items   []CraftingRankedItem `json:"items"`
}

// CraftingRankedItem describes one recipe's output, cost and estimated gross profit.
// The monetary fields are in Haff Coins, and gross profit can be negative.
type CraftingRankedItem struct {
	ObjectID            string `json:"objectID"`
	ItemName            string `json:"item_name"`
	OutputCount         int64  `json:"output_count"`
	DurationSeconds     int64  `json:"duration_seconds"`
	MaterialCost        int64  `json:"material_cost"`
	EstimatedRevenue    int64  `json:"estimated_revenue"`
	GrossProfit         int64  `json:"gross_profit"`
	GrossProfitPerHour  int64  `json:"gross_profit_per_hour"`
	RequiresExtraUnlock *bool  `json:"requires_extra_unlock,omitempty"`
}

// AmmoPackRecommendations is a batch of valuations for all cataloged ammo packs.
type AmmoPackRecommendations struct {
	GeneratedAt      int64                    `json:"generated_at"`       // Unix seconds.
	MarketReceivedAt int64                    `json:"market_received_at"` // Unix seconds.
	Packages         []AmmoPackRecommendation `json:"packages"`
}

// AmmoPackRecommendation lists priced and unpriced choices for one pack.
type AmmoPackRecommendation struct {
	ObjectID      string                    `json:"objectID"`
	PackageName   string                    `json:"package_name"`
	Level         int                       `json:"level"`
	Recommended   *PricedAmmoPackCandidate  `json:"recommended"` // Nil when no candidate has a valid quote.
	Items         []PricedAmmoPackCandidate `json:"items"`       // Highest total value first.
	MissingPrices []AmmoPackCandidate       `json:"missing_prices,omitempty"`
}

// AmmoPackCandidate describes the ammo and round count a pack offers.
type AmmoPackCandidate struct {
	ObjectID string `json:"objectID"`
	ItemName string `json:"item_name"`
	Grade    int    `json:"grade"`
	Quantity int64  `json:"quantity"`
}

// PricedAmmoPackCandidate includes the lowest listed price per round and the
// total value of the rounds, both in Haff Coins.
type PricedAmmoPackCandidate struct {
	AmmoPackCandidate
	UnitPrice  int64 `json:"unit_price"`
	TotalValue int64 `json:"total_value"`
}

// CraftingRecommendations reads crafting profit rankings, with optional station and level filters.
func (c *Client) CraftingRecommendations(ctx context.Context, opts *CraftingRecommendationsOptions) (*Response[Data[CraftingRecommendations]], error) {
	if opts == nil {
		opts = &CraftingRecommendationsOptions{}
	}
	query := make(url.Values)
	switch opts.Station {
	case "":
	case CraftingStationTech, CraftingStationWorkbench, CraftingStationPharmacy, CraftingStationArmory:
		query.Set("station", string(opts.Station))
	default:
		return nil, errors.New("shushu: station must be tech, workbench, pharmacy or armory")
	}
	if err := setMarketQueryInt(query, "level", int64(opts.Level), 3); err != nil {
		return nil, err
	}
	return request[Data[CraftingRecommendations]](ctx, c, http.MethodGet, "/v1/df/crafting/recommendations", query, nil, opts.IdempotencyKey)
}

// AmmoPackRecommendations reads valuations for all cataloged ammo packs.
func (c *Client) AmmoPackRecommendations(ctx context.Context, opts *RequestOptions) (*Response[Data[AmmoPackRecommendations]], error) {
	return request[Data[AmmoPackRecommendations]](ctx, c, http.MethodGet, "/v1/df/ammo-packs/recommendations", nil, nil, opts.key())
}
