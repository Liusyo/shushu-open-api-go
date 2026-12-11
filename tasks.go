package shushu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	parseLoadoutPath        = "/v1/df/gunmod/share-code/parse"
	loadoutImageQueriesPath = "/v1/df/gunmod/image/queries"
	playerQueriesPath       = "/v1/df/player/queries"
)

var (
	businessIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	playerUIDPattern  = regexp.MustCompile(`^[0-9]{16,21}$`)
)

// LoadoutImageMode selects the PNG dimensions or transparent-border cropping.
type LoadoutImageMode string

const (
	LoadoutImage1K   LoadoutImageMode = "1k"
	LoadoutImage2K   LoadoutImageMode = "2k"
	LoadoutImageCrop LoadoutImageMode = "crop"
)

// ParseLoadoutOptions controls cache refresh and optional image submission.
// Nil boolean pointers omit the corresponding options.
type ParseLoadoutOptions struct {
	Refresh        *bool
	IncludeImage   *bool // True also submits a billable image job.
	ImageMode      LoadoutImageMode
	IdempotencyKey string
}

// LoadoutImageOptions configures a standalone image submission.
type LoadoutImageOptions struct {
	ImageMode      LoadoutImageMode
	IdempotencyKey string
}

type loadoutRequest struct {
	Code         string           `json:"code"`
	IncludeImage *bool            `json:"include_image,omitempty"`
	ImageMode    LoadoutImageMode `json:"image_mode,omitempty"`
}

// ParsedLoadout describes a share code, its gun configuration and any image job.
type ParsedLoadout struct {
	Code            string          `json:"code"`
	Result          int64           `json:"result"`
	TS              *int64          `json:"ts,omitempty"`
	StyleLabel      json.RawMessage `json:"style_label,omitempty"`
	ImageBusinessID string          `json:"image_business_id,omitempty"`
	Gun             LoadoutGun      `json:"gun"`
}

// LoadoutGun contains a weapon and its attachments. Item IDs retain their exact
// decimal digits whether the response represents them as numbers or strings.
type LoadoutGun struct {
	WeaponID         json.Number   `json:"weapon_id,omitempty"`
	WeaponName       string        `json:"weapon_name,omitempty"`
	SkinID           json.Number   `json:"skin_id,omitempty"`
	SkinName         string        `json:"skin_name,omitempty"`
	MagazineCapacity *int64        `json:"magazine_capacity,omitempty"`
	Slots            []LoadoutSlot `json:"slots,omitempty"`
	Panel            *LoadoutPanel `json:"panel,omitempty"`
}

// LoadoutSlot is a node in the attachment tree. Tuning contains the original
// JSON for the node's tuning settings.
type LoadoutSlot struct {
	Slot     *int64          `json:"slot,omitempty"`
	Item     json.Number     `json:"item,omitempty"`
	ItemName string          `json:"item_name,omitempty"`
	Num      *int64          `json:"num,omitempty"`
	Tuning   json.RawMessage `json:"tuning,omitempty"`
	Children []LoadoutSlot   `json:"children,omitempty"`
}

// LoadoutPanel contains the calculated attributes for a configured weapon.
// An absent numeric attribute is nil. A reported value of zero is preserved.
type LoadoutPanel struct {
	Damage                    *int64                   `json:"damage,omitempty"`
	ArmorDamage               *int64                   `json:"armor_damage,omitempty"`
	RangeM                    *float64                 `json:"range_m,omitempty"`
	RecoilControl             *float64                 `json:"recoil_control,omitempty"`
	HipFire                   *float64                 `json:"hip_fire,omitempty"`
	Handling                  *float64                 `json:"handling,omitempty"`
	Stability                 *float64                 `json:"stability,omitempty"`
	FireRateRPM               *int64                   `json:"fire_rate_rpm,omitempty"`
	FireRateDisplay           string                   `json:"fire_rate_display,omitempty"`
	FireModes                 []int64                  `json:"fire_modes,omitempty"`
	MagazineCapacity          *int64                   `json:"magazine_capacity,omitempty"`
	MagazineDisplay           string                   `json:"magazine_display,omitempty"`
	MuzzleVelocityMPS         *float64                 `json:"muzzle_velocity_mps,omitempty"`
	SoundPropagationDistanceM *float64                 `json:"sound_propagation_distance_m,omitempty"`
	ProjectilesPerShot        *int64                   `json:"projectiles_per_shot,omitempty"`
	ModePanels                map[string]*LoadoutPanel `json:"mode_panels,omitempty"`
}

// LoadoutImageState is the state of a PNG rendering job.
type LoadoutImageState string

const (
	LoadoutImageQueued     LoadoutImageState = "queued"
	LoadoutImageProcessing LoadoutImageState = "processing"
	LoadoutImageSucceeded  LoadoutImageState = "succeeded"
	LoadoutImageFailed     LoadoutImageState = "failed"
	LoadoutImageExpired    LoadoutImageState = "expired"
)

// LoadoutImageAsset contains the signed PNG download URLs and image metadata.
// URL and any AltURL can be used without the platform API key until ExpiresAt.
type LoadoutImageAsset struct {
	URL        string    `json:"url"`
	AltURL     string    `json:"altUrl,omitempty"` // Optional Alibaba Cloud backup URL.
	Width      int64     `json:"width"`
	Height     int64     `json:"height"`
	SizeBytes  int64     `json:"size_bytes"`
	UploadedAt time.Time `json:"uploaded_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// LoadoutImageResult reports progress or the outcome of an image job.
type LoadoutImageResult struct {
	BusinessID string             `json:"business_id"`
	Status     LoadoutImageState  `json:"status"`
	ImageMode  LoadoutImageMode   `json:"image_mode"`
	ResultURL  string             `json:"result_url"`
	Image      *LoadoutImageAsset `json:"image,omitempty"`
}

// LoadoutImageReceipt is the result of submitting a new or reusing an existing image job.
type LoadoutImageReceipt struct {
	LoadoutImageResult
	Reused bool `json:"reused"`
}

// PlayerQueryInput requires exactly one of Query, Nick, UID and Username.
// UID and RoomID use decimal strings. Nil pointers omit optional scalars.
type PlayerQueryInput struct {
	Query               string `json:"query,omitempty"`
	Nick                string `json:"nick,omitempty"`
	UID                 string `json:"uid,omitempty"`
	Username            string `json:"username,omitempty"`
	Mode                *int   `json:"mode,omitempty"`
	Days                *int   `json:"days,omitempty"`
	RoomID              string `json:"room_id,omitempty"`
	DetailScope         string `json:"detail_scope,omitempty"`
	IncludeMatchDetail  *bool  `json:"include_match_detail,omitempty"`
	IncludeVictoryUnite *bool  `json:"include_victory_unite,omitempty"`
	IncludePeakRank     *bool  `json:"include_peak_rank,omitempty"` // True requires mode 0 or 1 and excludes both_camps.
	TimeoutSec          *int   `json:"timeout_sec,omitempty"`
}

// PlayerQueryState is the state of a player query job.
type PlayerQueryState string

const (
	PlayerQueryPending    PlayerQueryState = "pending"
	PlayerQueryProcessing PlayerQueryState = "processing"
	PlayerQueryCompleted  PlayerQueryState = "completed"
	PlayerQueryFailed     PlayerQueryState = "failed"
	PlayerQueryTimeout    PlayerQueryState = "timeout"
)

// PlayerQueryStatus reports the state of a player query job. ErrorReason is
// the business reason. A completed job with partial_details still has results.
type PlayerQueryStatus struct {
	BusinessID          string           `json:"business_id"`
	Status              PlayerQueryState `json:"status"`
	ExpiresAt           time.Time        `json:"expires_at"`
	QueuePos            *int64           `json:"queue_pos,omitempty"`
	ResultURL           string           `json:"result_url,omitempty"`
	ErrorReason         string           `json:"error_reason,omitempty"`
	CreatedAt           *time.Time       `json:"created_at,omitempty"`
	ProcessingStartedAt *time.Time       `json:"processing_started_at,omitempty"`
	FinishedAt          *time.Time       `json:"finished_at,omitempty"`
	Reused              *bool            `json:"reused,omitempty"`
}

// PlayerQueryReceipt is the submission response. Its Reused field reports
// whether an existing job was reused.
type PlayerQueryReceipt struct {
	PlayerQueryStatus
}

// PlayerQueryResult contains a completed job and its variable game data.
// GameData preserves the original JSON and the precision of large integers.
type PlayerQueryResult struct {
	PlayerQueryStatus
	GameData json.RawMessage `json:"game_data"`
}

// ParseLoadout parses a code or the complete sharing text and can also start
// an image job. Poll a returned ImageBusinessID with LoadoutImageResult.
func (c *Client) ParseLoadout(ctx context.Context, code string, opts *ParseLoadoutOptions) (*Response[Data[ParsedLoadout]], error) {
	if err := validateLoadoutCode(code); err != nil {
		return nil, err
	}
	if opts == nil {
		opts = &ParseLoadoutOptions{}
	}
	var query url.Values
	if opts.Refresh != nil {
		query = url.Values{"refresh": {strconv.FormatBool(*opts.Refresh)}}
	}
	if opts.IncludeImage != nil && *opts.IncludeImage {
		if err := validateImageMode(opts.ImageMode); err != nil {
			return nil, err
		}
	}
	body := loadoutRequest{Code: code, IncludeImage: opts.IncludeImage, ImageMode: opts.ImageMode}
	return request[Data[ParsedLoadout]](ctx, c, http.MethodPost, parseLoadoutPath, query, body, opts.IdempotencyKey)
}

// SubmitLoadoutImage starts a PNG job or reuses a current job or valid image.
func (c *Client) SubmitLoadoutImage(ctx context.Context, code string, opts *LoadoutImageOptions) (*Response[Data[LoadoutImageReceipt]], error) {
	if err := validateLoadoutCode(code); err != nil {
		return nil, err
	}
	if opts == nil {
		opts = &LoadoutImageOptions{}
	}
	if err := validateImageMode(opts.ImageMode); err != nil {
		return nil, err
	}
	body := loadoutRequest{Code: code, ImageMode: opts.ImageMode}
	return request[Data[LoadoutImageReceipt]](ctx, c, http.MethodPost, loadoutImageQueriesPath, nil, body, opts.IdempotencyKey)
}

// LoadoutImageResult reads an image job using the submission key. HTTP 202
// means work is pending. HTTP 200 carries the final business status.
func (c *Client) LoadoutImageResult(ctx context.Context, businessID string) (*Response[Data[LoadoutImageResult]], error) {
	path, err := taskBusinessPath(loadoutImageQueriesPath, businessID, "/result")
	if err != nil {
		return nil, err
	}
	return request[Data[LoadoutImageResult]](ctx, c, http.MethodGet, path, nil, nil, "")
}

// SubmitPlayerQuery submits a player query. Poll the returned BusinessID with
// PlayerQueryStatus using the same API key.
func (c *Client) SubmitPlayerQuery(ctx context.Context, input PlayerQueryInput, opts *RequestOptions) (*Response[Data[PlayerQueryReceipt]], error) {
	if err := input.validate(); err != nil {
		return nil, err
	}
	return request[Data[PlayerQueryReceipt]](ctx, c, http.MethodPost, playerQueriesPath, nil, input, opts.key())
}

// PlayerQueryStatus reads the current state of a player query.
func (c *Client) PlayerQueryStatus(ctx context.Context, businessID string) (*Response[Data[PlayerQueryStatus]], error) {
	path, err := taskBusinessPath(playerQueriesPath, businessID, "")
	if err != nil {
		return nil, err
	}
	return request[Data[PlayerQueryStatus]](ctx, c, http.MethodGet, path, nil, nil, "")
}

// PlayerQueryResult reads completed results, including partial_details results.
// An unavailable result returns an HTTP 404 API error with the service body.
func (c *Client) PlayerQueryResult(ctx context.Context, businessID string) (*Response[Data[PlayerQueryResult]], error) {
	path, err := taskBusinessPath(playerQueriesPath, businessID, "/result")
	if err != nil {
		return nil, err
	}
	return request[Data[PlayerQueryResult]](ctx, c, http.MethodGet, path, nil, nil, "")
}

func validateLoadoutCode(code string) error {
	if strings.TrimSpace(code) == "" || len(code) > 4096 {
		return errors.New("shushu: code must be nonempty and at most 4096 bytes")
	}
	return nil
}

func validateImageMode(mode LoadoutImageMode) error {
	switch mode {
	case "", LoadoutImage1K, LoadoutImage2K, LoadoutImageCrop:
		return nil
	default:
		return errors.New("shushu: image_mode must be 1k, 2k or crop")
	}
}

func taskBusinessPath(base, id, suffix string) (string, error) {
	if !businessIDPattern.MatchString(id) {
		return "", errors.New("shushu: business_id must be the UUID returned by the API")
	}
	return base + "/" + id + suffix, nil
}

func (input PlayerQueryInput) validate() error {
	identities := 0
	for _, field := range []string{input.Query, input.Nick, input.UID, input.Username} {
		if field == "" {
			continue
		}
		if strings.TrimSpace(field) == "" {
			return errors.New("shushu: player identity cannot be blank")
		}
		identities++
	}
	if identities != 1 {
		return errors.New("shushu: provide exactly one of query, nick, uid or username")
	}
	if input.UID != "" && !playerUIDPattern.MatchString(input.UID) {
		return errors.New("shushu: uid must be a string of 16 to 21 digits")
	}
	if input.RoomID != "" {
		roomID, err := strconv.ParseUint(input.RoomID, 10, 64)
		if err != nil || roomID == 0 || input.RoomID[0] == '0' {
			return errors.New("shushu: room_id must be a nonzero uint64 decimal string without leading zeros")
		}
	}
	if input.Mode != nil && (*input.Mode < 0 || *input.Mode > 3) {
		return errors.New("shushu: mode must be between 0 and 3")
	}
	if input.Days != nil && *input.Days < 0 {
		return errors.New("shushu: days must be nonnegative")
	}
	if input.IncludePeakRank != nil && *input.IncludePeakRank &&
		((input.Mode != nil && *input.Mode != 0 && *input.Mode != 1) || input.DetailScope == "both_camps") {
		return errors.New("shushu: include_peak_rank requires mode 0 or 1 and does not support both_camps")
	}
	switch input.DetailScope {
	case "", "squad":
	case "both_camps":
		if input.RoomID == "" || (input.Mode != nil && *input.Mode != 0 && *input.Mode != 2) {
			return errors.New("shushu: both_camps requires room_id and mode 0, 2 or omitted")
		}
	default:
		return errors.New("shushu: detail_scope must be squad or both_camps")
	}
	if input.TimeoutSec != nil && (*input.TimeoutSec < 10 || *input.TimeoutSec > 120) {
		return errors.New("shushu: timeout_sec must be between 10 and 120")
	}
	return nil
}
