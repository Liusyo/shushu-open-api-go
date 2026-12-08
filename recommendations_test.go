package shushu

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCraftingRecommendationsFilters(t *testing.T) {
	for _, tc := range []struct {
		name        string
		options     *CraftingRecommendationsOptions
		query       string
		idempotency string
	}{
		{name: "nil"},
		{name: "zero values", options: &CraftingRecommendationsOptions{}},
		{name: "workbench only", options: &CraftingRecommendationsOptions{Station: CraftingStationWorkbench}, query: "station=workbench"},
		{name: "pharmacy only", options: &CraftingRecommendationsOptions{Station: CraftingStationPharmacy}, query: "station=pharmacy"},
		{name: "armory only", options: &CraftingRecommendationsOptions{Station: CraftingStationArmory}, query: "station=armory"},
		{name: "level only", options: &CraftingRecommendationsOptions{Level: 1}, query: "level=1"},
		{
			name:        "both filters and idempotency",
			options:     &CraftingRecommendationsOptions{Station: CraftingStationTech, Level: 3, IdempotencyKey: "crafting-test"},
			query:       "level=3&station=tech",
			idempotency: "crafting-test",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/df/crafting/recommendations" || r.URL.RawQuery != tc.query || r.ContentLength != 0 ||
					r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Idempotency-Key") != tc.idempotency {
					t.Errorf("unexpected crafting request: %s %s", r.Method, r.URL)
				}
				fmt.Fprint(w, `{"data":{"generated_at":1796732932,"market_received_at":null,"rankings":[]}}`)
			}))
			defer s.Close()
			reply, err := testHTTPClient(t, s.URL).CraftingRecommendations(context.Background(), tc.options)
			if err != nil {
				t.Fatal(err)
			}
			batch := reply.Body.Data
			if batch.GeneratedAt != 1796732932 || batch.MarketReceivedAt != nil || batch.Rankings == nil || len(batch.Rankings) != 0 {
				t.Fatalf("unexpected empty batch: %+v", batch)
			}
		})
	}
}

func TestCraftingRecommendationsInvalidOptions(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("invalid recommendation options reached the transport")
	}))
	defer s.Close()
	c := testHTTPClient(t, s.URL)
	for _, opts := range []CraftingRecommendationsOptions{
		{Station: "other"}, {Level: -1}, {Level: 4}, {IdempotencyKey: "bad key"},
	} {
		if reply, err := c.CraftingRecommendations(context.Background(), &opts); reply != nil || err == nil {
			t.Errorf("accepted invalid options: %+v", opts)
		}
	}
}

func TestCraftingRecommendationsPayload(t *testing.T) {
	const payload = `{"data":{"generated_at":1796732932,"market_received_at":1796732931,"rankings":[
		{"station":"tech","level":3,"items":[
			{"objectID":"0013560000002","item_name":"强化导气","output_count":2,"duration_seconds":3600,"material_cost":4000000000,"estimated_revenue":3999999990,"gross_profit":-10,"gross_profit_per_hour":-10,"requires_extra_unlock":true},
			{"objectID":"13560000003","requires_extra_unlock":false},
			{"objectID":"13560000004"}
		]},
		{"station":"armory","level":1,"items":[]}
	]},"future_field":{"version":1}}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Request-Id", "crafting-request")
		fmt.Fprint(w, payload)
	}))
	defer s.Close()
	reply, err := testHTTPClient(t, s.URL).CraftingRecommendations(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	batch := reply.Body.Data
	if reply.Status != http.StatusOK || reply.RequestID != "crafting-request" || string(reply.RawBody) != payload ||
		batch.GeneratedAt != 1796732932 || batch.MarketReceivedAt == nil || *batch.MarketReceivedAt != 1796732931 || len(batch.Rankings) != 2 {
		t.Fatalf("unexpected crafting response: %+v", reply)
	}
	group := batch.Rankings[0]
	if group.Station != CraftingStationTech || group.Level != 3 || len(group.Items) != 3 ||
		batch.Rankings[1].Items == nil || len(batch.Rankings[1].Items) != 0 {
		t.Fatalf("unexpected crafting rankings: %+v", batch.Rankings)
	}
	item := group.Items[0]
	if item.ObjectID != "0013560000002" || item.ItemName != "强化导气" || item.OutputCount != 2 || item.DurationSeconds != 3600 ||
		item.MaterialCost != 4000000000 || item.EstimatedRevenue != 3999999990 || item.GrossProfit != -10 || item.GrossProfitPerHour != -10 ||
		item.RequiresExtraUnlock == nil || !*item.RequiresExtraUnlock ||
		group.Items[1].RequiresExtraUnlock == nil || *group.Items[1].RequiresExtraUnlock || group.Items[2].RequiresExtraUnlock != nil {
		t.Fatalf("unexpected crafting items: %+v", group.Items)
	}
}

func TestAmmoPackRecommendationsPayload(t *testing.T) {
	const payload = `{"data":{"generated_at":1796732932,"market_received_at":1796732931,"packages":[
		{"objectID":"32230000147","package_name":"4级子弹自选包","level":4,
		 "recommended":{"objectID":"37250400003","item_name":"龙息弹","grade":4,"quantity":150,"unit_price":1680,"total_value":252000},
		 "items":[{"objectID":"37250400003","item_name":"龙息弹","grade":4,"quantity":150,"unit_price":1680,"total_value":252000}],
		 "missing_prices":[{"objectID":"37250400005","item_name":"DART","grade":4,"quantity":150}]},
		{"objectID":"32230000211","package_name":"5级子弹自选包","level":5,"recommended":null,"items":[]}
	]}}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/df/ammo-packs/recommendations" || r.URL.RawQuery != "" || r.ContentLength != 0 ||
			r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Idempotency-Key") != "ammo-pack-test" {
			t.Errorf("unexpected ammo pack request: %s %s", r.Method, r.URL)
		}
		w.Header().Set("X-Request-Id", "ammo-request")
		fmt.Fprint(w, payload)
	}))
	defer s.Close()
	reply, err := testHTTPClient(t, s.URL).AmmoPackRecommendations(context.Background(), &RequestOptions{IdempotencyKey: "ammo-pack-test"})
	if err != nil {
		t.Fatal(err)
	}
	batch := reply.Body.Data
	if reply.Status != http.StatusOK || reply.RequestID != "ammo-request" || string(reply.RawBody) != payload ||
		batch.GeneratedAt != 1796732932 || batch.MarketReceivedAt != 1796732931 || len(batch.Packages) != 2 {
		t.Fatalf("unexpected ammo pack response: %+v", reply)
	}
	pack := batch.Packages[0]
	if pack.ObjectID != "32230000147" || pack.PackageName != "4级子弹自选包" || pack.Level != 4 ||
		pack.Recommended == nil || len(pack.Items) != 1 || *pack.Recommended != pack.Items[0] || len(pack.MissingPrices) != 1 {
		t.Fatalf("unexpected pack: %+v", pack)
	}
	choice := *pack.Recommended
	if choice.ObjectID != "37250400003" || choice.ItemName != "龙息弹" || choice.Grade != 4 || choice.Quantity != 150 ||
		choice.UnitPrice != 1680 || choice.TotalValue != 252000 ||
		pack.MissingPrices[0] != (AmmoPackCandidate{ObjectID: "37250400005", ItemName: "DART", Grade: 4, Quantity: 150}) {
		t.Fatalf("unexpected candidates: %+v, %+v", choice, pack.MissingPrices)
	}
	unpriced := batch.Packages[1]
	if unpriced.Recommended != nil || unpriced.Items == nil || len(unpriced.Items) != 0 || unpriced.MissingPrices != nil {
		t.Fatalf("unexpected unpriced pack: %+v", unpriced)
	}
}

func TestRecommendationsGatewayErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		call   func(*Client) error
	}{
		{http.StatusTooManyRequests, "account_rate_limit", func(c *Client) error {
			_, err := c.CraftingRecommendations(context.Background(), nil)
			return err
		}},
		{http.StatusServiceUnavailable, "ammo_pack_unavailable", func(c *Client) error {
			_, err := c.AmmoPackRecommendations(context.Background(), nil)
			return err
		}},
	} {
		t.Run(tc.code, func(t *testing.T) {
			payload := fmt.Sprintf(`{"error":%q}`, tc.code)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "3")
				w.Header().Set("X-Request-Id", "recommendations-error")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, payload)
			}))
			defer s.Close()
			err := tc.call(testHTTPClient(t, s.URL))
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != tc.status || apiErr.Code != tc.code ||
				apiErr.RequestID != "recommendations-error" || apiErr.RetryAfter != "3" || string(apiErr.Body) != payload {
				t.Fatalf("unexpected API error: %+v", err)
			}
		})
	}
}
