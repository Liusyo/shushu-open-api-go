# 鼠鼠开放平台 Go SDK

在 Go 服务、机器人或云函数中调用鼠鼠开放平台的公开接口。支持 Go 1.22 及以上版本，仅依赖标准库。

## 安装

在已有 Go 项目的模块目录中执行：

```sh
go get github.com/Liusyo/shushu-open-api-go@latest
```

从 v0.2.0 升级时，交易行最新价、历史 K 线和行情快照的响应结构体字段由 `ItemID` 改为 `ObjectID`，方法仍接收字符串。改枪出图成功时可通过响应中的 `Image.AltURL` 读取备用下载链接。

在服务进程中设置环境变量 `SHUSHU_API_KEY`。客户端默认访问 `https://openapi.shushu.fan`，也可以通过 `Config.APIKey` 显式传入密钥，通过 `Config.BaseURL` 指向本地网关。

## 每日地图密码

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	shushu "github.com/Liusyo/shushu-open-api-go"
)

func main() {
	client, err := shushu.NewClient(shushu.Config{})
	if err != nil {
		log.Fatal(err)
	}

	reply, err := client.DailyPasswords(context.Background(), nil)
	if err != nil {
		var apiErr *shushu.APIError
		if errors.As(err, &apiErr) {
			log.Fatalf("查询失败 HTTP %d，错误码 %s，请求号 %s", apiErr.Status, apiErr.Code, apiErr.RequestID)
		}
		log.Fatal(err)
	}
	for _, row := range reply.Body.Passwords {
		fmt.Printf("%s：%s\n", row.Name, row.Password)
	}
}
```

密码为字符串，`0017` 会原样显示。可以在整个服务中复用同一个客户端，每次调用传入业务自己的 `context.Context`。默认单次请求超时为 30 秒，可用 `Config.Timeout` 调整。

## 可用方法

有选项参数的方法可传 `nil` 使用默认值。每日地图密码位于 `reply.Body.Passwords`，其余接口的业务数据位于 `reply.Body.Data`。

| 功能 | 方法 |
| --- | --- |
| 每日地图密码 | `DailyPasswords(ctx, nil)` |
| 研发中心每周集市 | `WeeklyBazaar(ctx, nil)` |
| 纵横巅峰赛排行榜 | `PeakRankLeaderboard(ctx, nil)` |
| 单件物品最新价 | `LatestPrice(ctx, objectID, nil)` |
| 交易行行情快照 | `MarketSnapshot(ctx, nil)` |
| 交易行单品历史 K 线 | `PriceHistory(ctx, objectID, opts)` |
| 曼德尔砖最新价 | `MandelLatest(ctx, opts)` |
| 曼德尔砖历史行情 | `MandelHistory(ctx, propID, opts)` |
| 制造推荐 | `CraftingRecommendations(ctx, opts)` |
| 子弹自选包推荐 | `AmmoPackRecommendations(ctx, nil)` |
| 改枪码解析 | `ParseLoadout(ctx, code, opts)` |
| 提交改枪出图 | `SubmitLoadoutImage(ctx, code, opts)` |
| 读取出图状态及结果 | `LoadoutImageResult(ctx, businessID)` |
| 提交战绩查询 | `SubmitPlayerQuery(ctx, input, opts)` |
| 查询战绩任务状态 | `PlayerQueryStatus(ctx, businessID)` |
| 读取战绩结果 | `PlayerQueryResult(ctx, businessID)` |

交易行最新价和历史 K 线接收字符串 `objectID`。两者的响应 ID 位于 `reply.Body.Data.ObjectID`，行情快照的 ID 位于 `reply.Body.Data.Items[i].ObjectID`，对应 JSON 字段 `objectID`。

历史行情使用 Unix 秒。连续翻页时固定 `To`，将返回的 `NextFrom` 用作下一页的 `From`，并沿用返回的 `Resolution`。曼德尔砖最新价用 `NextCursor` 填下一页的 `AfterPropID`。游标为 `nil` 时结束。

### 研发中心每周集市

从 v0.4.1 起，`WeeklyBazaar(ctx, nil)` 返回的 `reply.Body.Data.Items` 可读取当前兑换方案的 `ActiveCosts`，以及 `Costs`、`FishCosts`、`ActiveCosts` 中材料的四项价格。`MaxNetSalePrice` 和 `MaxNetProceeds` 是理论最优挂价和对应的预计到手金额。`RecommendedSalePrice` 和 `EstimatedNetProceeds` 是结合近期盘口的推荐挂价和对应的预计到手金额。每项金额均为单件哈夫币，以 `*int64` 表示，未返回时为 `nil`。下期预览没有这四项价格。

### 制造与子弹自选包推荐

v0.4.0 新增这两个免费接口。制造台与等级可独立筛选，例如 `CraftingRecommendations(ctx, &shushu.CraftingRecommendationsOptions{Station: shushu.CraftingStationTech, Level: 3})`。传 `nil` 可读取全部排行。结果位于 `reply.Body.Data.Rankings`，`MarketReceivedAt` 和配方的 `RequiresExtraUnlock` 可为 `nil`。

`AmmoPackRecommendations(ctx, nil)` 一次读取 `reply.Body.Data.Packages` 中全部已收录的自选包。整包无有效报价时 `Recommended` 为 `nil`。缺少报价的候选可在 `MissingPrices` 中查看。

## 异步任务与计费

**战绩查询。** 用 `PlayerQueryInput{Query: "玩家昵称"}` 提交，保存 `reply.Body.Data.BusinessID`。用同一把 API Key 查询状态和读取结果。换用同账号的另一把 Key 会收到 HTTP 404。每次轮询都有独立的 `RequestID`。

需要纵横巅峰赛战绩时，设置 `peak := true` 并传 `PlayerQueryInput{Query: "玩家昵称", IncludePeakRank: &peak}`。`Mode` 可省略或设为 `0`、`1`，同时查询双方计分板的 `DetailScope: "both_camps"` 不支持此参数。结果仍通过 `GameData` 读取，巅峰统计和历史分别位于 `stats.sol.peak_rank` 与 `history.peak_rank`。

- `pending`、`processing` 时按接口限流留出轮询间隔，并检查任务有效期。
- `completed` 时读取结果。`partial_details` 表示已有的战绩仍然可读。动态字段 `GameData` 使用 `json.RawMessage`，可以按产品需要解码到自己的结构体里。
- `failed`、`timeout` 时结束轮询并读取 `ErrorReason`。例如状态接口可返回 HTTP 200、`failed` 和 `history_unavailable`。此时直接取结果会收到 HTTP 404 和 `result_not_available`，正文仍保留业务原因。

**改枪出图。** 单独提交出图后保存 `reply.Body.Data.BusinessID`。解析时同时请求出图会额外计费，这种方式应保存 `reply.Body.Data.ImageBusinessID`。两种方式都用原 Key 调用 `LoadoutImageResult`。HTTP 202 表示还在处理。HTTP 200 时读取业务状态，`succeeded` 时优先通过 `Image.URL` 下载 PNG。主链接不可用且 `Image.AltURL` 非空时，可改用阿里云备用链接。两者共用 `Image.ExpiresAt`，下载签名图片无需携带 API Key。

解析结果中的可选面板属性使用指针，例如 `Gun.Panel.SoundPropagationDistanceM`。展示时先检查面板和属性是否为 `nil`，这样就能区分游戏省略的数值和实际返回的零值。

**幂等与诊断。** 为每项新操作分配一个 `IdempotencyKey`。网络中断、提交结果未知时，手动重试应沿用原 Key、原幂等键和原请求参数。收到 `409 request_already_submitted` 时，`APIError.RequestID` 是这次尝试的请求号，`APIError.Body` 里的 `request_id` 指向原调用。限流时可读取 `APIError.RetryAfter`。成功时也能读取 `reply.RequestID` 和保留原始字节的 `reply.RawBody`。

默认传输对每次调用使用独立的 HTTP/1 连接，避免底层在连接中断时重发可能计费的请求。轮询和翻页均由调用方发起。客户端将重定向作为 HTTP 错误返回。通过 `Config.Transport` 接入自己的连接池时，重试行为由该传输实现决定。

## 纵横巅峰赛排行榜

`PeakRankLeaderboard(ctx, nil)` 获取整个五分钟榜单快照，结果在 `reply.Body.Data`。`SeasonNo` 是赛季编号，`Total` 是榜单人数，有效期见 `ExpiresAt`。每行的 `PlayerRef` 是稳定的公开标识，`PeakScore` 是巅峰积分，`TotalFight` 为 `nil` 时表示场次未知，非空指针的 `0` 表示零场。段位名称和场次更新时间可能缺失。榜单尚未就绪或过期且未刷新时返回 HTTP 503。
