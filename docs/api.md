# HTTP 与 WebSocket 接口

生产入口 `http://localhost:8088`，HTTP 前缀 `/api/v1`。请求/响应 JSON，时间为 UTC RFC3339。浏览器使用 Cookie，命令行客户端可使用 `Authorization: Bearer <access_token>`。Cookie 写请求须带 `Origin: http://localhost:8088`，开发环境对应 `http://localhost:5173`。

错误结构：

```json
{"error":{"code":"conflict","message":"房间人数已满"},"request_id":"uuid"}
```

400 参数无效，401 未认证，403 无权限或 Origin 不符，404 不存在，409 状态冲突，429 限流，500 内部异常，503 依赖不可用。限流响应包含 `Retry-After`。204 没有响应体。

## 认证与游戏

| 方法与路径 | 权限 | 请求 | 成功响应 |
| --- | --- | --- | --- |
| POST `/auth/register` | 公开 | username、email、password | 201 `{user,access_token}`，同时设置 Cookie |
| POST `/auth/login` | 公开 | email、password | 200 `{user,access_token}` |
| GET `/auth/me` | 登录 | 无 | 200 `{user}` |
| POST `/auth/logout` | 登录 | 无 | 204，撤销本 JWT 并清理 Cookie |
| GET `/games` | 公开 | 无 | 200 `{items:Game[]}`，只含启用游戏 |
| GET `/admin/games` | 管理员 | 无 | 200 `{items:Game[]}`，含停用游戏 |
| POST `/admin/games` | 管理员 | 游戏字段 | 201 Game |
| PUT `/admin/games/:game` | 管理员 | 全量游戏字段 | 200 Game |

用户名：3–24 位字母/数字/下划线，邮箱唯一，密码 10–72 字节。Token 有效 12 小时，不提供刷新 token，过期后重新登录。

User：`id,username,role,current_room_id,active_ticket_id,created_at`。不返回邮箱与密码散列。

Game：`id,slug,name,genre,description,match_size,enabled,created_at`。slug 为 2–40 位小写字母/数字/短横线，名称 2–80 字，分类 1–40 字，介绍最长 500 字，匹配人数 2–10。

```json
{"slug":"duel","name":"双人竞技","genre":"竞技","description":"寻找配合默契的队友","match_size":2,"enabled":true}
```

## 房间

| 方法与路径 | 权限 | 请求 | 成功响应 |
| --- | --- | --- | --- |
| GET `/rooms` | 公开 | `game_id?`、`region?`、`page?` | 200 `{items:RoomView[],total,page,page_size:24}` |
| GET `/rooms/:id` | 公开 | UUID | 200 RoomView |
| POST `/rooms` | 登录 | game_id、name、region、capacity | 201 Room |
| POST `/rooms/:id/join` | 登录 | 无 | 204；已在该房间时幂等 |
| POST `/rooms/:id/leave` | 成员 | 无 | 204；仅等待中 |
| DELETE `/rooms/:id/members/:uid` | 房主 | 无 | 204；仅等待中，不能踢自己 |
| PUT `/rooms/:id/ready` | 成员 | `{"ready":true}` | 204 |
| POST `/rooms/:id/start` | 房主 | 无 | 204；至少两人且全员准备 |
| POST `/rooms/:id/close` | 房主 | 无 | 204；仅等待中 |
| POST `/admin/rooms/:id/results` | 管理员 | `{"winner_ids":[1,2]}` | 204；仅进行中且尚未结算 |

region 枚举：`asia`、`europe`、`america`。capacity 2–10，房间名称 2–80 字。page 为 1–1000，仅列出等待中的房间，按创建时间倒序。

Room 字段：`id,game_id,owner_id,name,region,capacity,status,source,created_at,updated_at`。状态为 `open / in_progress / completed / closed`；来源 `manual / matchmaking`。

RoomView 增加 `game` 和 `members`；成员字段 `room_id,user_id,username,ready,online,joined_at`。房间公开信息不包含聊天内容。

```json
{"game_id":1,"name":"快乐上分，等你加入","region":"asia","capacity":5}
```

## 自动匹配

| 方法与路径 | 权限 | 请求 | 成功响应 |
| --- | --- | --- | --- |
| POST `/matchmaking/tickets` | 登录 | `{"game_id":1,"region":"asia"}` | 201 Ticket；重复相同入队返回原票据 |
| GET `/matchmaking/tickets/current` | 登录 | 无 | 200 `{"ticket":Ticket或null}`，返回最近票据，可能已完成 |
| DELETE `/matchmaking/tickets/:id` | 票据本人 | 无 | 204；已取消/过期幂等，已匹配则 409 |

Ticket 字段：`id,user_id,game_id,region,rating,status,room_id,created_at,expires_at`。status：`queued / matched / canceled / expired`。rating 来自服务端战绩，不接受客户端输入。票据 5 分钟超时，成功后 `room_id` 指向新建小队房间。

客户端应轮询当前票据，并接收 `matchmaking.matched` 实时提示。WebSocket 断线时仍可通过票据与 `/auth/me` 的房间指针恢复状态。

## 聊天、在线状态与排名

| 方法与路径 | 权限 | 请求 | 成功响应 |
| --- | --- | --- | --- |
| GET `/rooms/:id/messages` | 房间成员 | `after_id?`、`limit?` | 200 `{items:Message[],has_more}` |
| POST `/rooms/:id/messages` | 房间成员 | client_id、content | 201 Message，支持同 ID 重试 |
| GET `/presence` | 登录 | `user_ids=1,2,3`，最多 100 人 | 200 `{"online":{"1":true,"2":false}}` |
| GET `/leaderboards/:game` | 公开 | 游戏 ID | 200 `{items:Rank[],source:"redis"或"mysql"}` |

消息 content 为去除首尾空白后的 1–1000 字，client_id 必须为 UUID。Message：`id,room_id,user_id,username,client_id,content,created_at`。

不传 after_id 或传 0 时返回最近 N 条，按 ID 升序展示；传正整数 after_id 时从该消息之后按 ID 升序查询。limit 默认 50、最大 100。`has_more` 表示本页已达到 limit，可能需要继续查询；最终空页结束。不能用实时到达的最大 ID 直接覆盖历史游标，否则乱序可能漏消息。

Rank：`game_id,user_id,username,score,wins,played,rank`，最多前 100 位，积分倒序，同分用户 ID 倒序。排名投影最终一致；Redis 故障自动读 SQL。

## WebSocket

`GET /api/v1/ws`，浏览器会携带会话 Cookie，Origin 必须精确匹配 APP_ORIGIN。不接受 URL 参数中的 token。每位用户每个 API 实例最多 5 条连接；token 到期断开。

客户端发送：

```json
{"type":"chat.send","room_id":"room-uuid","client_id":"message-uuid","content":"队友准备好了吗？"}
```

服务端统一事件结构：

```json
{"id":"event-uuid","type":"chat.ack","data":{"id":123,"room_id":"room-uuid","user_id":1,"username":"player","client_id":"message-uuid","content":"队友准备好了吗？","created_at":"2026-12-20T12:00:00Z"},"occurred_at":"2026-12-20T12:00:00Z"}
```

| type | data | 行为 |
| --- | --- | --- |
| connected | connection_id、user_id | 连接就绪；补拉业务状态 |
| chat.ack | Message | 消息已在 SQL 提交，可移除发送方待确认项 |
| message.created | Message | 按消息 ID 去重展示，并补拉历史缺口 |
| room.updated | room_id | 重新获取房间与本人状态 |
| matchmaking.matched | ticket_id、room_id | 进入匹配成功房间 |
| matchmaking.updated | ticket_id、status | 更新取消或超时状态 |
| scores.updated | 游戏统计数组 | 重新获取排行榜 |
| error | code、message、client_id（若适用） | 显示错误；重试同一消息应复用 client_id |

事件可能重复、延迟或缺失实时通知。event_id 去重；聊天用历史接口恢复，房间和队列用状态接口恢复。服务端发 ping，浏览器自动 pong。慢连接会被关闭，前端退避重连。

## 健康检查

`GET /health/live`、`GET /health/ready` 不在 `/api/v1` 前缀下，分别检查进程与 MySQL/Redis 就绪，返回 200 或 503。
