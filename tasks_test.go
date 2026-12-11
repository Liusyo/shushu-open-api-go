package shushu

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const taskTestID = "9ebcb627-f31f-49fd-ae69-a7a4198efe12"

func TestParseLoadoutOptionsAndExactData(t *testing.T) {
	const code = " 游戏分享码+/# "
	const path = "/v1/df/gunmod/share-code/parse"
	const raw = `{"data":{"code":"SHORT","result":0,"style_label":18446744073709551615,"gun":{"weapon_id":18446744073709551615,"skin_id":"9007199254740993","slots":[{"item":13130000184,"children":[{"slot":6,"item_name":"附件","tuning":[{"extra":18446744073709551615}]}]}],"panel":{"range_m":16.5,"mode_panels":{"pump":{"damage":18}}},"future_gun_field":{"exact":18446744073709551615}}}}`
	table := []struct {
		target, key, body string
	}{
		{path, "", `{"code":" 游戏分享码+/# "}`},
		{path + "?refresh=false", "parse:1", `{"code":" 游戏分享码+/# ","include_image":false}`},
		{path + "?refresh=false", "parse:1", `{"code":" 游戏分享码+/# ","include_image":false}`},
		{path + "?refresh=true", "parse:2", `{"code":" 游戏分享码+/# ","include_image":true,"image_mode":"crop"}`},
	}
	var calls atomic.Int32
	client := newTaskClient(t, func(w http.ResponseWriter, r *http.Request) {
		index := int(calls.Add(1)) - 1
		if index >= len(table) {
			t.Error("extra parse request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		want := table[index]
		assertTaskRequest(t, r, http.MethodPost, want.target, want.key, want.body)
		w.Header().Set("X-Request-Id", "parse-attempt")
		if index == 3 {
			_, _ = io.WriteString(w, `{"data":{"image_business_id":"`+taskTestID+`"}}`)
			return
		}
		_, _ = io.WriteString(w, raw)
	})
	off, on := false, true
	options := &ParseLoadoutOptions{Refresh: &off, IncludeImage: &off, IdempotencyKey: "parse:1"}
	ctx := context.Background()
	for _, current := range []*ParseLoadoutOptions{nil, options, options} {
		response, err := client.ParseLoadout(ctx, code, current)
		if err != nil {
			t.Fatal(err)
		}
		result := response.Body.Data
		if response.Status != http.StatusOK || response.RequestID != "parse-attempt" || string(response.RawBody) != raw {
			t.Fatalf("incorrect response metadata: %+v", response)
		}
		if result.Code != "SHORT" || string(result.StyleLabel) != "18446744073709551615" ||
			result.Gun.WeaponID.String() != "18446744073709551615" ||
			result.Gun.SkinID.String() != "9007199254740993" {
			t.Fatalf("incorrect parse or numeric information: %+v", result)
		}
		if len(result.Gun.Slots) != 1 || len(result.Gun.Slots[0].Children) != 1 {
			t.Fatalf("incorrect attachment tree: %+v", result.Gun.Slots)
		}
		child := result.Gun.Slots[0].Children[0]
		if child.Slot == nil || *child.Slot != 6 || child.ItemName != "附件" || string(child.Tuning) != `[{"extra":18446744073709551615}]` {
			t.Fatalf("incorrect attachment node: %+v", child)
		}
		panel := result.Gun.Panel
		if panel == nil || panel.RangeM == nil || *panel.RangeM != 16.5 || panel.SoundPropagationDistanceM != nil ||
			panel.ModePanels["pump"] == nil || panel.ModePanels["pump"].Damage == nil || *panel.ModePanels["pump"].Damage != 18 {
			t.Fatalf("incorrect weapon panel: %+v", panel)
		}
	}
	response, err := client.ParseLoadout(ctx, code, &ParseLoadoutOptions{
		Refresh: &on, IncludeImage: &on, ImageMode: LoadoutImageCrop, IdempotencyKey: "parse:2",
	})
	if err != nil || response.Body.Data.ImageBusinessID != taskTestID || calls.Load() != 4 {
		t.Fatalf("combined image submission = %+v, %v, %d calls", response, err, calls.Load())
	}
}

func TestLoadoutImageTaskStates(t *testing.T) {
	const path = "/v1/df/gunmod/image/queries"
	const resultPath = path + "/" + taskTestID + "/result"
	const imageURL = "https://images.example.test/gun.png?token=a%2Bb%3D%3D&expires=1796495000"
	const altImageURL = "https://backup.example.test/gun.png?token=c%2Bd%3D%3D&expires=1796495000"
	const resultStart = `{"data":{"business_id":"` + taskTestID + `","image_mode":"crop","result_url":"` + resultPath + `",`
	const postBody = `{"code":"6K0ORA006UL44H3DJ4NK7","image_mode":"crop"}`
	const receipt = resultStart + `"status":"queued","reused":false}}`
	const reuseReceipt = resultStart + `"status":"queued","reused":true}}`
	const replay = `{"error":"request_already_submitted","request_id":"initial-request","business_id":"` + taskTestID + `","result_url":"` + resultPath + `"}`
	const png = resultStart + `"status":"succeeded","image":{"url":"` + imageURL + `","width":1200,"height":600,"size_bytes":2147483648,"uploaded_at":"2026-12-03T08:00:00Z","expires_at":"2026-12-04T08:00:00Z"}}}`
	const pngWithBackup = resultStart + `"status":"succeeded","image":{"url":"` + imageURL + `","altUrl":"` + altImageURL + `","width":1200,"height":600,"size_bytes":2147483648,"uploaded_at":"2026-12-03T08:00:00Z","expires_at":"2026-12-04T08:00:00Z"}}}`

	var posts, polls atomic.Int32
	client := newTaskClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			w.Header().Set("Location", resultPath)
			switch posts.Add(1) {
			case 1:
				assertTaskRequest(t, r, http.MethodPost, path, "image:1", postBody)
				w.Header().Set("X-Request-Id", "initial-request")
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, receipt)
			case 2:
				assertTaskRequest(t, r, http.MethodPost, path, "image:1", postBody)
				w.Header().Set("X-Request-Id", "retry-request")
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, replay)
			case 3:
				assertTaskRequest(t, r, http.MethodPost, path, "image:2", postBody)
				_, _ = io.WriteString(w, reuseReceipt)
			default:
				t.Error("extra image submission")
				w.WriteHeader(http.StatusBadRequest)
			}
		case http.MethodGet:
			assertTaskRequest(t, r, http.MethodGet, resultPath, "", "")
			switch polls.Add(1) {
			case 1:
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, resultStart+`"status":"processing"}}`)
			case 2:
				_, _ = io.WriteString(w, png)
			case 3:
				_, _ = io.WriteString(w, pngWithBackup)
			default:
				t.Error("extra image poll")
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	ctx := context.Background()
	opts := &LoadoutImageOptions{ImageMode: LoadoutImageCrop, IdempotencyKey: "image:1"}
	initial, err := client.SubmitLoadoutImage(ctx, "6K0ORA006UL44H3DJ4NK7", opts)
	if err != nil || initial.Status != http.StatusAccepted || initial.Location != resultPath ||
		initial.Body.Data.ResultURL != resultPath || initial.Body.Data.Reused || initial.Body.Data.Status != LoadoutImageQueued {
		t.Fatalf("initial receipt = %+v, %v", initial, err)
	}
	_, err = client.SubmitLoadoutImage(ctx, "6K0ORA006UL44H3DJ4NK7", opts)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict || apiErr.Code != "request_already_submitted" ||
		apiErr.RequestID != "retry-request" || string(apiErr.Body) != replay {
		t.Fatalf("idempotency replay error = %+v", err)
	}
	reused, err := client.SubmitLoadoutImage(ctx, "6K0ORA006UL44H3DJ4NK7", &LoadoutImageOptions{
		ImageMode: LoadoutImageCrop, IdempotencyKey: "image:2",
	})
	if err != nil || reused.Status != http.StatusOK || !reused.Body.Data.Reused {
		t.Fatalf("reuse receipt = %+v, %v", reused, err)
	}
	inProgress, err := client.LoadoutImageResult(ctx, initial.Body.Data.BusinessID)
	if err != nil || inProgress.Status != http.StatusAccepted || inProgress.Body.Data.Status != LoadoutImageProcessing || inProgress.Body.Data.Image != nil {
		t.Fatalf("image task in progress = %+v, %v", inProgress, err)
	}
	result, err := client.LoadoutImageResult(ctx, initial.Body.Data.BusinessID)
	if err != nil || result.Status != http.StatusOK || result.Body.Data.Status != LoadoutImageSucceeded ||
		result.Body.Data.Image == nil || result.Body.Data.Image.URL != imageURL || result.Body.Data.Image.AltURL != "" ||
		result.Body.Data.Image.SizeBytes != 2147483648 ||
		!result.Body.Data.Image.ExpiresAt.Equal(time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("ready image result = %+v, %v", result, err)
	}
	withBackup, err := client.LoadoutImageResult(ctx, initial.Body.Data.BusinessID)
	if err != nil || withBackup.Body.Data.Image == nil || withBackup.Body.Data.Image.URL != imageURL ||
		withBackup.Body.Data.Image.AltURL != altImageURL || withBackup.Body.Data.Image.ExpiresAt != result.Body.Data.Image.ExpiresAt {
		t.Fatalf("ready image result with backup = %+v, %v", withBackup, err)
	}
}

func TestPlayerQueryStatusAndResult(t *testing.T) {
	const base = "/v1/df/player/queries"
	const statusPath = base + "/" + taskTestID
	const resultPath = statusPath + "/result"
	const partialID = "12345678-90ab-cdef-0123-456789abcdef"
	const partialPath = base + "/" + partialID + "/result"
	const pending = `{"data":{"business_id":"` + taskTestID + `","status":"pending","queue_pos":0,"reused":false,"expires_at":"2026-12-03T08:01:00Z"}}`
	const failedData = `{"business_id":"` + taskTestID + `","status":"failed","error_reason":"history_unavailable","expires_at":"2026-12-03T08:01:00Z"}`
	const failedResult = `{"error":"result_not_available","data":` + failedData + `}`
	const gameData = `{"match_detail":{"18446744073709551615":{"score":18446744073709551615}},"future":{"value":9007199254740993}}`
	client := newTaskClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case base:
			assertTaskRequest(t, r, http.MethodPost, base, "player:1",
				`{"uid":"123456789012345678901","mode":0,"days":0,"room_id":"18446744073709551615","detail_scope":"both_camps","include_match_detail":false,"include_victory_unite":false,"include_peak_rank":false,"timeout_sec":60}`)
			w.Header().Set("Location", statusPath)
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, pending)
		case statusPath:
			assertTaskRequest(t, r, http.MethodGet, statusPath, "", "")
			_, _ = io.WriteString(w, `{"data":`+failedData+`}`)
		case resultPath:
			assertTaskRequest(t, r, http.MethodGet, resultPath, "", "")
			w.Header().Set("X-Request-Id", "failed-result")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, failedResult)
		case partialPath:
			assertTaskRequest(t, r, http.MethodGet, partialPath, "", "")
			_, _ = io.WriteString(w, `{"data":{"business_id":"`+partialID+`","status":"completed","error_reason":"partial_details","game_data":`+gameData+`}}`)
		default:
			t.Errorf("unexpected player query path: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	ctx := context.Background()
	zero, timeout, off := 0, 60, false
	input := PlayerQueryInput{
		UID: "123456789012345678901", Mode: &zero, Days: &zero,
		RoomID: "18446744073709551615", DetailScope: "both_camps",
		IncludeMatchDetail: &off, IncludeVictoryUnite: &off, IncludePeakRank: &off, TimeoutSec: &timeout,
	}
	receipt, err := client.SubmitPlayerQuery(ctx, input, &RequestOptions{IdempotencyKey: "player:1"})
	if err != nil || receipt.Status != http.StatusAccepted || receipt.Location != statusPath ||
		receipt.Body.Data.Status != PlayerQueryPending || receipt.Body.Data.QueuePos == nil || *receipt.Body.Data.QueuePos != 0 ||
		receipt.Body.Data.Reused == nil || *receipt.Body.Data.Reused {
		t.Fatalf("player query receipt = %+v, %v", receipt, err)
	}
	status, err := client.PlayerQueryStatus(ctx, receipt.Body.Data.BusinessID)
	if err != nil || status.Status != http.StatusOK || status.Body.Data.Status != PlayerQueryFailed ||
		status.Body.Data.ErrorReason != "history_unavailable" || status.Body.Data.ResultURL != "" {
		t.Fatalf("incomplete room search status = %+v, %v", status, err)
	}
	_, err = client.PlayerQueryResult(ctx, receipt.Body.Data.BusinessID)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound || apiErr.RequestID != "failed-result" ||
		apiErr.Code != "result_not_available" || string(apiErr.Body) != failedResult {
		t.Fatalf("incomplete room search result error = %+v", err)
	}
	var detail Data[PlayerQueryStatus]
	if err := json.Unmarshal(apiErr.Body, &detail); err != nil || detail.Data.ErrorReason != "history_unavailable" {
		t.Fatalf("lost error details: %+v, %v", detail, err)
	}
	partial, err := client.PlayerQueryResult(ctx, partialID)
	if err != nil || partial.Status != http.StatusOK || partial.Body.Data.Status != PlayerQueryCompleted ||
		partial.Body.Data.ErrorReason != "partial_details" || string(partial.Body.Data.GameData) != gameData {
		t.Fatalf("partial room search result = %+v, %v", partial, err)
	}
}

func TestPlayerQueryPeakRankOptIn(t *testing.T) {
	const base = "/v1/df/player/queries"
	const gameData = `{"stats":{"sol":{"peak_rank":{"current_season":{"peak_score":3500}}}},"history":{"peak_rank":{"list":[{"game_rule":16}]}},"match_detail":{"42":{"game_rule":16,"peak_scoreboard":{"team_record":[{"rank":1}]}}}}`
	on, zero, solo := true, 0, 1
	for _, tc := range []struct {
		name  string
		input PlayerQueryInput
		body  string
	}{
		{"all modes", PlayerQueryInput{Query: "示例", Mode: &zero, IncludePeakRank: &on}, `{"query":"示例","mode":0,"include_peak_rank":true}`},
		{"sol", PlayerQueryInput{Query: "示例", Mode: &solo, IncludePeakRank: &on}, `{"query":"示例","mode":1,"include_peak_rank":true}`},
		{"default room mode", PlayerQueryInput{Query: "示例", RoomID: "42", IncludePeakRank: &on}, `{"query":"示例","room_id":"42","include_peak_rank":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newTaskClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					assertTaskRequest(t, r, http.MethodPost, base, "peak:1", tc.body)
					w.WriteHeader(http.StatusAccepted)
					_, _ = io.WriteString(w, `{"data":{"business_id":"`+taskTestID+`","status":"pending"}}`)
					return
				}
				assertTaskRequest(t, r, http.MethodGet, base+"/"+taskTestID+"/result", "", "")
				_, _ = io.WriteString(w, `{"data":{"business_id":"`+taskTestID+`","status":"completed","game_data":`+gameData+`}}`)
			})
			ctx := context.Background()
			reply, err := client.SubmitPlayerQuery(ctx, tc.input, &RequestOptions{IdempotencyKey: "peak:1"})
			if err != nil || reply.Status != http.StatusAccepted {
				t.Fatalf("peak-rank submission: %+v, %v", reply, err)
			}
			result, err := client.PlayerQueryResult(ctx, reply.Body.Data.BusinessID)
			if err != nil || string(result.Body.Data.GameData) != gameData {
				t.Fatalf("peak-rank result: %+v, %v", result, err)
			}
		})
	}
}

func TestTaskValidation(t *testing.T) {
	client := newTaskClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input reached the transport: %s", r.RequestURI)
		w.WriteHeader(http.StatusBadRequest)
	})
	ctx := context.Background()
	if _, err := client.ParseLoadout(ctx, strings.Repeat("码", 1366), nil); err == nil {
		t.Error("accepted a share text larger than 4096 bytes")
	}
	if _, err := client.SubmitLoadoutImage(ctx, "code", &LoadoutImageOptions{ImageMode: "4k"}); err == nil {
		t.Error("accepted an invalid image mode")
	}
	if _, err := client.LoadoutImageResult(ctx, "../private"); err == nil {
		t.Error("accepted an invalid business ID")
	}
	on, zero, warfare, blast := true, 0, 2, 3
	for _, input := range []PlayerQueryInput{
		{},
		{Query: "name", Nick: "name"},
		{UID: "not-an-id"},
		{Query: "name", RoomID: "0001"},
		{Query: "name", RoomID: "18446744073709551616"},
		{Query: "name", DetailScope: "both_camps"},
		{Query: "name", Mode: &warfare, IncludePeakRank: &on},
		{Query: "name", Mode: &blast, IncludePeakRank: &on},
		{Query: "name", Mode: &zero, RoomID: "42", DetailScope: "both_camps", IncludePeakRank: &on},
	} {
		if _, err := client.SubmitPlayerQuery(ctx, input, nil); err == nil {
			t.Errorf("accepted invalid player query: %+v", input)
		}
	}
}

func TestLoadoutPanelOptionalValues(t *testing.T) {
	var panel LoadoutPanel
	if err := json.Unmarshal([]byte(`{"sound_propagation_distance_m":0}`), &panel); err != nil {
		t.Fatal(err)
	}
	if panel.SoundPropagationDistanceM == nil || *panel.SoundPropagationDistanceM != 0 || panel.MuzzleVelocityMPS != nil {
		t.Fatal("omitted attribute and measured zero must be distinguishable")
	}
}

func newTaskClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{APIKey: "task-test-key", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func assertTaskRequest(t *testing.T, req *http.Request, method, uri, key, body string) {
	t.Helper()
	gatewayBody, err := io.ReadAll(req.Body)
	if err != nil || req.Method != method || req.URL.RequestURI() != uri ||
		req.Header.Get("Authorization") != "Bearer task-test-key" ||
		req.Header.Get("Idempotency-Key") != key || string(gatewayBody) != body {
		t.Errorf("unexpected request %s %s key=%q body=%q readErr=%v", req.Method, req.URL.RequestURI(),
			req.Header.Get("Idempotency-Key"), gatewayBody, err)
	}
}
