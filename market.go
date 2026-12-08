package shushu

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DailyPasswordsBody is the daily map password response.
type DailyPasswordsBody struct {
	Success   bool          `json:"success"`
	Date      string        `json:"date"`
	FullDate  string        `json:"full_date"`
	Time      string        `json:"time"`
	Passwords []MapPassword `json:"passwords"`
	Message   string        `json:"message"`
}

// MapPassword describes one map and its password, including any leading zeroes.
type MapPassword struct {
	BaseMapID *int64 `json:"nm"`
	MapID     int64  `json:"m"`
	Name      string `json:"n"`
	Password  string `json:"s"`
}

// WeeklyBazaar describes the current exchanges and the next period's preview.
type WeeklyBazaar struct {
	MerchantID    int64             `json:"merchant_id"`
	LabelNo1      *int64            `json:"label_no1"`
	ExchangeType  *int              `json:"exchange_type"`
	Count         int               `json:"count"`
	CurrentPeriod BazaarPeriod      `json:"current_period"`
	Items         []BazaarItem      `json:"items"`
	NextPreview   BazaarNextPreview `json:"next_preview"`
}

// BazaarPeriod gives the current bazaar period's Unix-second boundaries.
type BazaarPeriod struct {
	StartTime *int64 `json:"start_time"`
	EndTime   *int64 `json:"end_time"`
	Status    string `json:"status"`
	LabelNo1  *int64 `json:"label_no1"`
}

// BazaarItem is an exchange reward with its material requirements.
type BazaarItem struct {
	ItemID      *int64       `json:"item_id"`
	Name        string       `json:"name"`
	ExchangeID  *int64       `json:"exchange_id"`
	OnShelf     *bool        `json:"on_shelf"`
	Costs       []BazaarCost `json:"costs"`
	FishCosts   []BazaarCost `json:"fish_costs"`
	ActiveCosts []BazaarCost `json:"active_costs,omitempty"` // Materials for the current exchange option.
}

// BazaarCost is one material required for an exchange.
type BazaarCost struct {
	ItemID *int64 `json:"item_id"`
	Name   string `json:"name"`
	Num    *int   `json:"num"`

	// Per-item amounts in Haff Coins. Each pair is nil when unavailable.
	MaxNetSalePrice      *int64 `json:"max_net_sale_price,omitempty"`     // Listing price that maximizes theoretical proceeds.
	MaxNetProceeds       *int64 `json:"max_net_proceeds,omitempty"`       // Net proceeds at MaxNetSalePrice.
	RecommendedSalePrice *int64 `json:"recommended_sale_price,omitempty"` // Recommended listing price based on recent market data.
	EstimatedNetProceeds *int64 `json:"estimated_net_proceeds,omitempty"` // Estimated net proceeds at RecommendedSalePrice.
}

// BazaarNextPreview describes the next period's preview and its materials.
type BazaarNextPreview struct {
	// Status is visible, empty, not_visible, or unavailable.
	Status           string              `json:"status"`
	Count            int                 `json:"count"`
	Items            []BazaarPreviewItem `json:"itemList"`
	PreviewStartTime *int64              `json:"preview_start_time"`
	PreviewEndTime   *int64              `json:"preview_end_time"`
}

// BazaarPreviewItem is a material shown in the next period's preview.
type BazaarPreviewItem struct {
	SKUID      *int64 `json:"sku_id"`
	SKUName    string `json:"sku_name"`
	SKUQuality *int   `json:"sku_quality"`
}

// LatestPriceOptions configures a single trading-market quote.
type LatestPriceOptions struct {
	// Grade is 1, 2, or 3. Zero uses the server default.
	Grade          int
	IdempotencyKey string
}

// LatestPrice is the latest quote for an item and durability grade.
type LatestPrice struct {
	ObjectID         string `json:"objectID"`
	ItemName         string `json:"item_name"`
	Grade            int    `json:"grade"`
	MinPrice         *int64 `json:"min_price"`
	CombatValue      *int64 `json:"combat_value"`
	QuoteUpdatedAt   int64  `json:"quote_updated_at"`
	MarketReceivedAt *int64 `json:"market_received_at"`
}

// MarketSnapshot is a snapshot of all items with valid quotes.
type MarketSnapshot struct {
	SnapshotAt       int64                `json:"snapshot_at"`
	MarketReceivedAt *int64               `json:"market_received_at"`
	Items            []MarketSnapshotItem `json:"items"`
}

// MarketSnapshotItem contains the valid quotes for one item.
type MarketSnapshotItem struct {
	ObjectID string        `json:"objectID"`
	Quotes   []MarketQuote `json:"quotes"`
}

// MarketQuote holds one valid quote. Grade zero identifies an ordinary item.
type MarketQuote struct {
	Grade    int   `json:"grade"`
	MinPrice int64 `json:"min_price"`
}

// Resolution is a market history interval.
type Resolution string

const (
	ResolutionAuto Resolution = "auto"
	ResolutionRaw  Resolution = "raw"
	Resolution5m   Resolution = "5m"
	Resolution1h   Resolution = "1h"
	Resolution1d   Resolution = "1d"
)

// PriceHistoryOptions configures one page of trading-market history. Zero values
// use the server defaults.
type PriceHistoryOptions struct {
	Grade          int
	From           int64 // Inclusive Unix seconds.
	To             int64 // Exclusive Unix seconds.
	Resolution     Resolution
	Limit          int // 1–1000.
	IdempotencyKey string
}

// PriceHistory is one page of trading-market K-lines.
type PriceHistory struct {
	ObjectID   string              `json:"objectID"`
	ItemName   string              `json:"item_name"`
	Grade      int                 `json:"grade"`
	Resolution Resolution          `json:"resolution"`
	Points     []PriceHistoryPoint `json:"points"`
	// NextFrom is the next page's From value. Reuse the original To and Grade
	// options and the actual Resolution from this response.
	NextFrom *int64 `json:"next_from"`
}

// PriceHistoryPoint is one trading-market K-line. Price values can be null.
type PriceHistoryPoint struct {
	TS          int64  `json:"ts"`
	SampleCount int64  `json:"sample_count"`
	PriceOpen   *int64 `json:"price_open"`
	PriceHigh   *int64 `json:"price_high"`
	PriceLow    *int64 `json:"price_low"`
	PriceClose  *int64 `json:"price_close"`
}

// MandelLatestOptions selects either a single Mandel Brick or one page of quotes.
type MandelLatestOptions struct {
	PropID         int64 // Zero selects the list.
	AfterPropID    int64 // Zero starts the list; mutually exclusive with PropID.
	Limit          int   // 1–500; zero uses the server default.
	IdempotencyKey string
}

// MandelLatest is a collection of the latest Mandel Brick quotes.
type MandelLatest struct {
	Items []MandelQuote `json:"items"`
	// NextCursor is the next page's AfterPropID value.
	NextCursor *int64 `json:"next_cursor"`
}

// MandelQuote is the latest lowest price and available quantity for a brick.
type MandelQuote struct {
	PropID     int64  `json:"prop_id"`
	PropName   string `json:"prop_name"`
	ObservedAt int64  `json:"observed_at"`
	MinPrice   int64  `json:"min_price"`
	CurNum     int64  `json:"cur_num"`
}

// MandelHistoryOptions configures one page of Mandel Brick history. Zero values
// use the server defaults.
type MandelHistoryOptions struct {
	From           int64 // Inclusive Unix seconds.
	To             int64 // Exclusive Unix seconds.
	Resolution     Resolution
	Limit          int // 1–4000.
	IdempotencyKey string
}

// MandelHistory is one page of raw or aggregated Mandel Brick history.
type MandelHistory struct {
	PropID     int64                `json:"prop_id"`
	PropName   string               `json:"prop_name"`
	Resolution Resolution           `json:"resolution"`
	Points     []MandelHistoryPoint `json:"points"`
	// NextFrom is the next page's From value. Reuse the original To option and
	// the actual Resolution from this response.
	NextFrom *int64 `json:"next_from"`
}

// MandelHistoryPoint represents a raw quote or an aggregate.
// MinPrice and CurNum are populated for raw quotes. ChangeCount and the OHLC
// fields are populated for aggregates.
type MandelHistoryPoint struct {
	TS          int64  `json:"ts"`
	MinPrice    *int64 `json:"min_price"`
	CurNum      *int64 `json:"cur_num"`
	ChangeCount *int64 `json:"change_count"`
	PriceOpen   *int64 `json:"price_open"`
	PriceHigh   *int64 `json:"price_high"`
	PriceLow    *int64 `json:"price_low"`
	PriceClose  *int64 `json:"price_close"`
	CurNumOpen  *int64 `json:"cur_num_open"`
	CurNumHigh  *int64 `json:"cur_num_high"`
	CurNumLow   *int64 `json:"cur_num_low"`
	CurNumClose *int64 `json:"cur_num_close"`
}

// DailyPasswords reads the daily map passwords.
func (c *Client) DailyPasswords(ctx context.Context, opts *RequestOptions) (*Response[DailyPasswordsBody], error) {
	return request[DailyPasswordsBody](ctx, c, http.MethodGet, "/v1/df/daily_pwd", nil, nil, opts.key())
}

// WeeklyBazaar reads the current weekly bazaar and the next period's preview.
func (c *Client) WeeklyBazaar(ctx context.Context, opts *RequestOptions) (*Response[Data[WeeklyBazaar]], error) {
	return request[Data[WeeklyBazaar]](ctx, c, http.MethodGet, "/v1/df/bazaar/weekly", nil, nil, opts.key())
}

// LatestPrice reads the latest trading-market quote for an item.
func (c *Client) LatestPrice(ctx context.Context, objectID string, opts *LatestPriceOptions) (*Response[Data[LatestPrice]], error) {
	if opts == nil {
		opts = &LatestPriceOptions{}
	}
	query, err := marketItemQuery(objectID, opts.Grade)
	if err != nil {
		return nil, err
	}
	return request[Data[LatestPrice]](ctx, c, http.MethodGet, "/v1/df/market/latest", query, nil, opts.IdempotencyKey)
}

// MarketSnapshot reads a snapshot of the trading market's valid quotes.
func (c *Client) MarketSnapshot(ctx context.Context, opts *RequestOptions) (*Response[Data[MarketSnapshot]], error) {
	return request[Data[MarketSnapshot]](ctx, c, http.MethodGet, "/v1/df/market/snapshot", nil, nil, opts.key())
}

// PriceHistory reads one page of trading-market K-lines.
func (c *Client) PriceHistory(ctx context.Context, objectID string, opts *PriceHistoryOptions) (*Response[Data[PriceHistory]], error) {
	if opts == nil {
		opts = &PriceHistoryOptions{}
	}
	query, err := marketItemQuery(objectID, opts.Grade)
	if err != nil {
		return nil, err
	}
	if err := setMarketHistoryQuery(query, opts.From, opts.To, opts.Resolution, opts.Limit, 1000, false); err != nil {
		return nil, err
	}
	return request[Data[PriceHistory]](ctx, c, http.MethodGet, "/v1/df/market/history", query, nil, opts.IdempotencyKey)
}

// MandelLatest reads the latest quote for a specified Mandel Brick or one page
// of quotes across all bricks.
func (c *Client) MandelLatest(ctx context.Context, opts *MandelLatestOptions) (*Response[Data[MandelLatest]], error) {
	if opts == nil {
		opts = &MandelLatestOptions{}
	}
	if opts.PropID != 0 && opts.AfterPropID != 0 {
		return nil, errors.New("shushu: prop_id and after_prop_id are mutually exclusive")
	}
	query := make(url.Values)
	if err := setMarketQueryInt(query, "prop_id", opts.PropID, maxMandelPropID); err != nil {
		return nil, err
	}
	if err := setMarketQueryInt(query, "after_prop_id", opts.AfterPropID, maxMandelPropID); err != nil {
		return nil, err
	}
	if err := setMarketQueryInt(query, "limit", int64(opts.Limit), 500); err != nil {
		return nil, err
	}
	return request[Data[MandelLatest]](ctx, c, http.MethodGet, "/v1/df/mandel-prices/latest", query, nil, opts.IdempotencyKey)
}

// MandelHistory reads one page of raw or aggregated Mandel Brick history.
func (c *Client) MandelHistory(ctx context.Context, propID int64, opts *MandelHistoryOptions) (*Response[Data[MandelHistory]], error) {
	if opts == nil {
		opts = &MandelHistoryOptions{}
	}
	if propID < 1 || propID > maxMandelPropID {
		return nil, fmt.Errorf("shushu: prop_id must be between 1 and %d", maxMandelPropID)
	}
	query := url.Values{"prop_id": {strconv.FormatInt(propID, 10)}}
	if err := setMarketHistoryQuery(query, opts.From, opts.To, opts.Resolution, opts.Limit, 4000, true); err != nil {
		return nil, err
	}
	return request[Data[MandelHistory]](ctx, c, http.MethodGet, "/v1/df/mandel-prices/history", query, nil, opts.IdempotencyKey)
}

const maxMandelPropID int64 = 9007199254740991

func marketItemQuery(objectID string, grade int) (url.Values, error) {
	if strings.TrimSpace(objectID) == "" {
		return nil, errors.New("shushu: objectID must be a nonempty string")
	}
	query := url.Values{"objectID": {objectID}}
	if err := setMarketQueryInt(query, "grade", int64(grade), 3); err != nil {
		return nil, err
	}
	return query, nil
}

func setMarketHistoryQuery(query url.Values, from, to int64, resolution Resolution, limit, maxLimit int, allowRaw bool) error {
	if from < 0 || to < 0 {
		return errors.New("shushu: from and to must be positive Unix seconds when provided")
	}
	if from > 0 && to > 0 && from >= to {
		return errors.New("shushu: from must be earlier than to")
	}
	if from > 0 {
		query.Set("from", strconv.FormatInt(from, 10))
	}
	if to > 0 {
		query.Set("to", strconv.FormatInt(to, 10))
	}
	switch resolution {
	case "":
	case ResolutionAuto, Resolution5m, Resolution1h, Resolution1d:
		query.Set("resolution", string(resolution))
	case ResolutionRaw:
		if !allowRaw {
			return errors.New("shushu: resolution raw is only available for Mandel Brick history")
		}
		query.Set("resolution", string(resolution))
	default:
		return fmt.Errorf("shushu: unsupported resolution %q", resolution)
	}
	return setMarketQueryInt(query, "limit", int64(limit), int64(maxLimit))
}

func setMarketQueryInt(query url.Values, name string, value, max int64) error {
	if value < 0 || value > max {
		return fmt.Errorf("shushu: %s must be between 1 and %d when provided", name, max)
	}
	if value > 0 {
		query.Set(name, strconv.FormatInt(value, 10))
	}
	return nil
}
