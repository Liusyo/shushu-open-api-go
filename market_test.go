package shushu

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestMarketEndpoints(t *testing.T) {
	const objectID = "001234567890123456789 /中文"
	const largePrice int64 = 9007199254740993
	objectQuery := "objectID=" + url.QueryEscape(objectID)
	tests := map[string]struct {
		key  string
		body string
	}{
		"/v1/df/daily_pwd": {
			"daily-op", `{"success":true,"date":"0101","full_date":"20270101","time":"0101000000","passwords":[{"m":1,"n":"零号大坝","s":"0017"},{"nm":0,"m":2,"n":"长弓溪谷","s":"0020"}]}`,
		},
		"/v1/df/bazaar/weekly": {
			"", `{"data":{"merchant_id":5,"count":1,"current_period":{"start_time":100},"items":[{"item_id":9007199254740993,"exchange_id":9007199254740995,"on_shelf":false,"costs":[{"item_id":15080050020,"name":"阿萨拉新闻周刊","num":1}],"fish_costs":[]}],"next_preview":{"status":"visible","count":1,"itemList":[{"sku_id":9007199254740997,"sku_name":"强力胶","sku_quality":2}]}}}`,
		},
		"/v1/df/market/latest?grade=1&" + objectQuery: {
			"quote-op", `{"data":{"objectID":"001234567890123456789 /中文","grade":0,"min_price":null,"combat_value":0,"quote_updated_at":120,"market_received_at":null}}`,
		},
		"/v1/df/market/snapshot": {
			"snapshot-op", `{"data":{"snapshot_at":100,"market_received_at":null,"items":[{"objectID":"00123","quotes":[{"grade":0,"min_price":9007199254740993}]}]}}`,
		},
		"/v1/df/market/history?from=100&grade=1&limit=1&" + objectQuery + "&resolution=auto&to=1000": {
			"history-page-1", `{"data":{"objectID":"001234567890123456789 /中文","grade":0,"resolution":"5m","points":[{"ts":100,"sample_count":1,"price_open":9007199254740993,"price_high":9007199254740993,"price_low":null,"price_close":null}],"next_from":400}}`,
		},
		"/v1/df/market/history?from=400&grade=1&limit=1&" + objectQuery + "&resolution=5m&to=1000": {
			"history-page-2", `{"data":{"objectID":"001234567890123456789 /中文","grade":0,"resolution":"5m","points":[],"next_from":null}}`,
		},
		"/v1/df/mandel-prices/latest?prop_id=16110000014": {
			"", `{"data":{"items":[{"prop_id":16110000014,"observed_at":100,"min_price":0,"cur_num":9007199254740993}],"next_cursor":null}}`,
		},
		"/v1/df/mandel-prices/latest?limit=1": {
			"mandel-page-1", `{"data":{"items":[{"prop_id":9007199254740990,"observed_at":100,"min_price":0,"cur_num":1}],"next_cursor":9007199254740990}}`,
		},
		"/v1/df/mandel-prices/latest?after_prop_id=9007199254740990&limit=1": {
			"mandel-page-2", `{"data":{"items":[{"prop_id":9007199254740991,"observed_at":100,"min_price":0,"cur_num":1}],"next_cursor":null}}`,
		},
		"/v1/df/mandel-prices/history?from=100&limit=1&prop_id=16110000014&resolution=raw&to=1000": {
			"mandel-raw", `{"data":{"prop_id":16110000014,"resolution":"raw","points":[{"ts":100,"min_price":0,"cur_num":9007199254740993}],"next_from":101}}`,
		},
		"/v1/df/mandel-prices/history?prop_id=16110000014&resolution=5m": {
			"mandel-aggregate", `{"data":{"prop_id":16110000014,"resolution":"5m","points":[{"ts":100,"change_count":1,"price_open":9007199254740993,"price_high":9007199254740993,"price_low":0,"price_close":0,"cur_num_open":9007199254740993,"cur_num_high":9007199254740993,"cur_num_low":0,"cur_num_close":0}],"next_from":null}}`,
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture, ok := tests[r.URL.RequestURI()]
		if !ok {
			t.Errorf("unexpected request URI %q", r.URL.RequestURI())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test" {
			t.Errorf("unexpected request method %q or authorization", r.Method)
		}
		if key := r.Header.Get("Idempotency-Key"); key != fixture.key {
			t.Errorf("idempotency key = %q, want %q", key, fixture.key)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "market-request")
		fmt.Fprint(w, fixture.body)
	}))
	defer srv.Close()
	c, err := NewClient(Config{APIKey: "test", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	t.Run("daily passwords", func(t *testing.T) {
		res, err := c.DailyPasswords(ctx, &RequestOptions{IdempotencyKey: "daily-op"})
		if err != nil {
			t.Fatal(err)
		}
		if res.RequestID != "market-request" || res.Status != http.StatusOK || !res.Body.Success || len(res.Body.Passwords) != 2 {
			t.Fatalf("unexpected daily response %#v", res)
		}
		first, second := res.Body.Passwords[0], res.Body.Passwords[1]
		if first.Password != "0017" || first.Name != "零号大坝" || first.BaseMapID != nil ||
			second.BaseMapID == nil || *second.BaseMapID != 0 {
			t.Fatalf("unexpected map passwords %#v", res.Body.Passwords)
		}
	})
	t.Run("weekly bazaar", func(t *testing.T) {
		res, err := c.WeeklyBazaar(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		bazaar := res.Body.Data
		if len(bazaar.Items) != 1 || len(bazaar.NextPreview.Items) != 1 {
			t.Fatalf("unexpected bazaar data %#v", bazaar)
		}
		item := bazaar.Items[0]
		preview := bazaar.NextPreview.Items[0]
		if item.ItemID == nil || *item.ItemID != largePrice || item.OnShelf == nil || *item.OnShelf ||
			item.ExchangeID == nil || *item.ExchangeID != 9007199254740995 ||
			preview.SKUID == nil || *preview.SKUID != 9007199254740997 ||
			bazaar.CurrentPeriod.EndTime != nil || item.FishCosts == nil || item.ActiveCosts != nil {
			t.Fatalf("unexpected bazaar data %#v", bazaar)
		}
	})
	t.Run("latest price", func(t *testing.T) {
		res, err := c.LatestPrice(ctx, objectID, &LatestPriceOptions{Grade: 1, IdempotencyKey: "quote-op"})
		if err != nil {
			t.Fatal(err)
		}
		quote := res.Body.Data
		if quote.ObjectID != objectID || quote.Grade != 0 || quote.MinPrice != nil ||
			quote.CombatValue == nil || *quote.CombatValue != 0 || quote.MarketReceivedAt != nil {
			t.Fatalf("unexpected quote %#v", quote)
		}
	})
	t.Run("market snapshot", func(t *testing.T) {
		res, err := c.MarketSnapshot(ctx, &RequestOptions{IdempotencyKey: "snapshot-op"})
		if err != nil {
			t.Fatal(err)
		}
		items := res.Body.Data.Items
		if len(items) != 1 || items[0].ObjectID != "00123" || len(items[0].Quotes) != 1 ||
			items[0].Quotes[0].Grade != 0 || items[0].Quotes[0].MinPrice != largePrice {
			t.Fatalf("unexpected snapshot %#v", res.Body.Data)
		}
	})
	t.Run("price history pages", func(t *testing.T) {
		opts := PriceHistoryOptions{Grade: 1, From: 100, To: 1000, Resolution: ResolutionAuto, Limit: 1, IdempotencyKey: "history-page-1"}
		first, err := c.PriceHistory(ctx, objectID, &opts)
		if err != nil {
			t.Fatal(err)
		}
		page := first.Body.Data
		if page.ObjectID != objectID || page.NextFrom == nil || page.Resolution != Resolution5m || len(page.Points) != 1 {
			t.Fatalf("unexpected first page %#v", page)
		}
		point := page.Points[0]
		if point.PriceOpen == nil || *point.PriceOpen != largePrice || point.PriceLow != nil {
			t.Fatalf("unexpected history point %#v", point)
		}
		opts.From = *page.NextFrom
		opts.Resolution = page.Resolution
		opts.IdempotencyKey = "history-page-2"
		last, err := c.PriceHistory(ctx, objectID, &opts)
		if err != nil {
			t.Fatal(err)
		}
		if last.Body.Data.ObjectID != objectID || last.Body.Data.NextFrom != nil || last.Body.Data.Points == nil || len(last.Body.Data.Points) != 0 {
			t.Fatalf("unexpected last page %#v", last.Body.Data)
		}
	})
	t.Run("Mandel latest single and pages", func(t *testing.T) {
		single, err := c.MandelLatest(ctx, &MandelLatestOptions{PropID: 16110000014})
		if err != nil {
			t.Fatal(err)
		}
		items := single.Body.Data.Items
		if len(items) != 1 || items[0].CurNum != largePrice || single.Body.Data.NextCursor != nil {
			t.Fatalf("unexpected single Mandel quote %#v", single.Body.Data)
		}
		first, err := c.MandelLatest(ctx, &MandelLatestOptions{Limit: 1, IdempotencyKey: "mandel-page-1"})
		if err != nil {
			t.Fatal(err)
		}
		if first.Body.Data.NextCursor == nil || *first.Body.Data.NextCursor != 9007199254740990 {
			t.Fatalf("unexpected first page %#v", first.Body.Data)
		}
		last, err := c.MandelLatest(ctx, &MandelLatestOptions{AfterPropID: *first.Body.Data.NextCursor, Limit: 1, IdempotencyKey: "mandel-page-2"})
		if err != nil {
			t.Fatal(err)
		}
		items = last.Body.Data.Items
		if len(items) != 1 || items[0].PropID != 9007199254740991 || last.Body.Data.NextCursor != nil {
			t.Fatalf("unexpected last page %#v", last.Body.Data)
		}
	})
	t.Run("Mandel history raw and aggregate", func(t *testing.T) {
		raw, err := c.MandelHistory(ctx, 16110000014, &MandelHistoryOptions{From: 100, To: 1000, Resolution: ResolutionRaw, Limit: 1, IdempotencyKey: "mandel-raw"})
		if err != nil {
			t.Fatal(err)
		}
		page := raw.Body.Data
		if page.Resolution != ResolutionRaw || page.NextFrom == nil || *page.NextFrom != 101 || len(page.Points) != 1 {
			t.Fatalf("unexpected raw history %#v", page)
		}
		point := page.Points[0]
		if point.MinPrice == nil || *point.MinPrice != 0 || point.CurNum == nil || *point.CurNum != largePrice ||
			point.PriceOpen != nil || point.ChangeCount != nil {
			t.Fatalf("unexpected raw point %#v", point)
		}
		aggregate, err := c.MandelHistory(ctx, 16110000014, &MandelHistoryOptions{Resolution: Resolution5m, IdempotencyKey: "mandel-aggregate"})
		if err != nil {
			t.Fatal(err)
		}
		page = aggregate.Body.Data
		if page.Resolution != Resolution5m || page.NextFrom != nil || len(page.Points) != 1 {
			t.Fatalf("unexpected aggregate history %#v", page)
		}
		point = page.Points[0]
		if point.MinPrice != nil || point.CurNum != nil || point.PriceOpen == nil || *point.PriceOpen != largePrice ||
			point.CurNumClose == nil || *point.CurNumClose != 0 {
			t.Fatalf("unexpected aggregate point %#v", point)
		}
	})
}

func TestWeeklyBazaarMaterialPrices(t *testing.T) {
	const body = `{"data":{"items":[{
		"costs":[{"item_id":15080050080,"num":3,"max_net_sale_price":20618,"max_net_proceeds":12487,"recommended_sale_price":18000,"estimated_net_proceeds":12000}],
		"fish_costs":[{"item_id":15209223009,"max_net_sale_price":100,"max_net_proceeds":0},{"item_id":15209223010}],
		"active_costs":[{"item_id":15080050080,"num":3,"max_net_sale_price":20618,"max_net_proceeds":12487,"recommended_sale_price":18000,"estimated_net_proceeds":12000}]
	}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/df/bazaar/weekly" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	client, err := NewClient(Config{APIKey: "test", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.WeeklyBazaar(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(response.RawBody) != body || len(response.Body.Data.Items) != 1 {
		t.Fatalf("unexpected weekly bazaar response %#v", response)
	}
	item := response.Body.Data.Items[0]
	if len(item.Costs) != 1 || len(item.ActiveCosts) != 1 || len(item.FishCosts) != 2 {
		t.Fatalf("unexpected material lists %#v", item)
	}
	for _, cost := range []BazaarCost{item.Costs[0], item.ActiveCosts[0]} {
		if cost.Num == nil || *cost.Num != 3 || cost.MaxNetSalePrice == nil || *cost.MaxNetSalePrice != 20618 ||
			cost.MaxNetProceeds == nil || *cost.MaxNetProceeds != 12487 ||
			cost.RecommendedSalePrice == nil || *cost.RecommendedSalePrice != 18000 ||
			cost.EstimatedNetProceeds == nil || *cost.EstimatedNetProceeds != 12000 {
			t.Fatalf("unexpected material price %#v", cost)
		}
	}
	theory, unpriced := item.FishCosts[0], item.FishCosts[1]
	if theory.MaxNetSalePrice == nil || *theory.MaxNetSalePrice != 100 ||
		theory.MaxNetProceeds == nil || *theory.MaxNetProceeds != 0 ||
		theory.RecommendedSalePrice != nil || theory.EstimatedNetProceeds != nil {
		t.Fatalf("expected theoretical prices only, got %#v", theory)
	}
	if unpriced.MaxNetSalePrice != nil || unpriced.MaxNetProceeds != nil ||
		unpriced.RecommendedSalePrice != nil || unpriced.EstimatedNetProceeds != nil {
		t.Fatalf("expected optional prices to be nil, got %#v", unpriced)
	}
}

func TestMarketValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid options sent a request to %s", r.URL)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c, err := NewClient(Config{APIKey: "test", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := c.LatestPrice(ctx, " ", nil); err == nil {
		t.Error("LatestPrice accepted a blank item ID")
	}
	if _, err := c.LatestPrice(ctx, "00123", &LatestPriceOptions{Grade: 4}); err == nil {
		t.Error("LatestPrice accepted grade 4")
	}
	if _, err := c.PriceHistory(ctx, "00123", &PriceHistoryOptions{From: 400, To: 400}); err == nil {
		t.Error("PriceHistory accepted equal endpoints")
	}
	if _, err := c.PriceHistory(ctx, "00123", &PriceHistoryOptions{Resolution: ResolutionRaw}); err == nil {
		t.Error("PriceHistory accepted raw resolution")
	}
	if _, err := c.MandelLatest(ctx, &MandelLatestOptions{PropID: 1, AfterPropID: 2}); err == nil {
		t.Error("MandelLatest accepted a prop ID and cursor together")
	}
	if _, err := c.MandelLatest(ctx, &MandelLatestOptions{AfterPropID: 9007199254740992}); err == nil {
		t.Error("MandelLatest accepted an out-of-range cursor")
	}
	if _, err := c.MandelHistory(ctx, 0, nil); err == nil {
		t.Error("MandelHistory accepted prop ID 0")
	}
	if _, err := c.MandelHistory(ctx, 1, &MandelHistoryOptions{Limit: 4001}); err == nil {
		t.Error("MandelHistory accepted limit 4001")
	}
}
