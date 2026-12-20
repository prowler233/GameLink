# GameLink 需求与架构

## 范围与开源融合

GameLink 为不同游戏的玩家提供找队友、组队、聊天和积分展示。游戏对局运行在各自游戏客户端中，平台负责连接玩家；结果由管理员人工核验。

| 参考 | 借鉴内容 | GameLink 落地 |
| --- | --- | --- |
| [Nakama party_handler.go](https://github.com/heroiclabs/nakama/blob/master/server/party_handler.go) | 小队容量、成员与房主生命周期 | `service/rooms.go`，等待、进行、结算、关闭状态机，房主转移 |
| [Nakama leaderboard_rank_cache.go](https://github.com/heroiclabs/nakama/blob/master/server/leaderboard_rank_cache.go) | 持久记录与排名缓存分离，稳定排序 | SQL 记分流水 + Redis ZSET 排名投影 |
| [Open Match Matchmaking](https://open-match.dev/site/docs/guides/matchmaker/) | Ticket、Pool、Match Function、Assignment | 持久票据、游戏/地区池、Go 候选生成、Lua 排他预占、SQL 房间分配 |
| [Gorilla chat](https://github.com/gorilla/websocket/tree/main/examples/chat) | Hub 与独立读写 pump、心跳、有界发送队列 | 按用户分发，多标签页，过期断开，ACK、落库和补拉 |

Nakama 与 Open Match 作为设计参考，没有把这两个大型服务引入运行时。Gorilla WebSocket 是实际使用的依赖。默认把 Go、React 构建产物、MySQL 和 Redis 装入一个镜像，只启动一个 `gamelink` 容器，不引入 Kubernetes、消息队列或微服务间 RPC。

## 系统结构

```mermaid
flowchart LR
  UI[浏览器 / React + TypeScript] --> N[Go 静态页面与路由入口]
  N --> H[Gin HTTP API]
  N --> W[WebSocket Hub]
  H --> S[模块化业务服务]
  W --> S
  S --> DB[(MySQL / InnoDB)]
  S --> R[(Redis)]
  M[匹配 Worker] --> S
  O[Outbox Worker] --> DB
  O --> R
  R -->|Pub/Sub 实时提示| W
```

模块放在同一个 Go module 中。HTTP 只负责输入、权限与输出，业务事务在 `service` 中；候选生成在纯函数包 `matching`；Hub 管理连接而不持有业务真相。

MySQL 保存用户、游戏、房间、成员、票据、消息、积分流水与发件箱。Redis 保存可恢复的队列索引、短期租约、在线状态、限流计数、JWT 注销记录与排行榜投影。Redis 不是房间成员或消息的唯一存储。

## 数据关系与约束

| 表 | 关键约束 |
| --- | --- |
| users | 用户名、邮箱唯一；`current_room_id` 和 `active_ticket_id` 在用户行锁下维护 |
| games | slug 唯一；匹配人数 2–10 |
| rooms | UUID；容量 2–10；状态检查约束；关联游戏与房主 |
| room_members | `(room_id,user_id)` 主键；保留已结束房间的最终成员 |
| tickets | UUID；queued/matched/canceled/expired；创建与过期时间；房间分配 |
| messages | 自增消息 ID；`(room_id,user_id,client_id)` 唯一；历史游标索引 |
| game_stats | `(game_id,user_id)` 主键；累计积分、胜场、场次 |
| score_entries | `(room_id,user_id)` 主键，防止重复记分 |
| outbox | 稳定 event_id 唯一；pending 索引；提交后异步推送 |

活跃成员唯一性由用户行锁与事务维护，而非只靠进程内锁。关闭或结算房间时清除活跃指针，历史成员仍用于聊天历史授权和结算审计。主动退出或被踢的成员会被移除，随后无法访问该房间聊天历史。

迁移使用 MySQL 命名锁防止多实例同时执行。MySQL DDL 自动提交，因此每个建表语句可重入，所有语句成功后才登记迁移版本；不把 DDL 包在一个虚假的原子事务中。后续结构修改应添加新的编号迁移，而不修改已应用脚本。

## 房间事务

加入房间先锁房间行，再锁用户行，检查房间状态、容量、玩家当前房间/票据，再写成员与活跃指针。容量检查与成员插入在同一事务中，多个 API 实例也不能超卖。

创建房间锁用户，创建新房间与成员，同时写 outbox。离开时在房间锁内删除成员、清空指针，房主退出则转交给最早加入的剩余成员；无人则关闭。开始对局要求房主操作、至少两人、全员准备。进行中禁止退出。

涉及多个玩家时按 user_id 升序锁用户；SQL 错误 1213/1205 最多重试三次，使用短间隔并尊重 context 取消。重试边界内不执行网络推送，防止事务回滚后消息已发出。

## 匹配与跨存储一致性

1. 入队时锁用户。若已有相同游戏/地区票据则返回原票据；有其他票据或房间则拒绝。实力值从游戏战绩计算，客户端不能指定。
2. 票据先写 SQL，设置用户活跃票据指针。Redis 建索引失败时票据仍然有效，Worker 从 SQL 修复索引。
3. 每秒读取最多 2000 张最老 queued 票据，按游戏和地区分池。超时或停用游戏的票据转为 expired 并释放用户。
4. `matching.Propose` 优先最老玩家，并按与锚点的实力差挑选。所有玩家两两满足双方容忍窗口：初始 100，每等待 10 秒扩大 50，最大 1000；票据最多保留 5 分钟。
5. Lua 一次检查整组候选是否仍在池中、是否没有活跃租约；全部满足才一起移出队列、设置 15 秒租约。任何候选失效都不会只取走半组。
6. SQL 事务按顺序锁用户与票据，再次验证 queued、未过期、活跃票据一致、没有房间，创建完整房间、成员和分配，并写 outbox。Lua 成功不等于匹配已提交。
7. 提交后释放租约；异常或崩溃由 TTL 和 SQL 索引修复恢复。释放脚本比较持有者 token，旧 Worker 不会删除新 Worker 的租约。

取消和分配争用同一用户/票据行锁：取消先提交则分配验证失败，匹配先提交则取消返回 409。Redis 租约过期而旧 Worker 仍运行时，SQL 锁与状态校验继续阻止重复分配。

不宣称 Redis 与 MySQL 存在分布式原子事务。Redis 提供排他预占与加速，SQL 是最终裁决，持久票据负责失败恢复。2000 张/轮的上限保护单体资源；这是小规模队列实现，不是超大规模匹配调度器。

## 聊天与消息可靠性

发送方提供 UUID `client_id`。服务端检查房间成员及状态，在一个 SQL 事务中写消息和 outbox；提交后才返回 ACK。相同 client_id、相同内容返回原记录；换内容则 409。

Outbox Worker 用 `FOR UPDATE SKIP LOCKED` 领取待发事件，先更新必要的排名投影，再发布 Redis Pub/Sub，最后标记 delivered。如果发布成功而 SQL 标记失败，会重发相同 event_id，客户端按事件 ID 和消息 ID 去重。

Pub/Sub 是在线提示通道，没有离线持久队列，也不保证所有浏览器收到每个通知。聊天通过 `after_id` 历史接口补齐；房间、票据通过状态接口恢复。前端的历史游标只由历史拉取推进，乱序的实时消息不会跳过缺口。发送后未确认消息保留在当前标签页 sessionStorage 中，可用相同 client_id 重试。

每条连接只有一个读协程和一个写协程。写协程负责数据帧与 ping；读协程负责读取与 pong deadline。发送缓冲 64 条，慢连接满队列时断开，不阻塞整个 Hub。关闭使用 `sync.Once` 和 done channel，避免关闭发送通道与并发发送的竞态。

## 在线状态与积分

在线状态按“用户下的连接集合”计时，心跳 20 秒、在线租期 60 秒。断开一个标签页只删除该连接；进程崩溃后在线状态最多延迟约 60 秒失效。

管理员对进行中的房间提交获胜者。房间行锁、状态变更、唯一积分流水和累计统计处在同一事务里，重复提交返回 409。胜者 25 分，其余 5 分。

排行榜用 Redis ZSET，成员是补零的 20 位用户 ID，分数倒序、同分时用户 ID 倒序。SQL 回退使用相同排序。Outbox 携带绝对积分和累计场次，Lua 只接受更大的场次版本，重复或旧事件不能覆盖较新积分。Redis 丢失后首次查询从 SQL 重建，正常读取只获取前 100 位并查询展示字段；Redis 故障时回退 SQL。排行榜投影是最终一致的，可能短暂落后于结算。

## 认证、边界与运维

密码 bcrypt；JWT HS256，校验算法、签发者、受众、有效期、subject 与 jti。浏览器使用 HttpOnly / SameSite=Strict Cookie，不把 token 放进 localStorage。注销将 jti 写入 Redis，直到原 token 过期。Cookie 写请求必须包含配置中的 Origin；WebSocket Origin 必须精确相同。API 客户端也可用 Bearer token。

JSON 禁止未知字段，限制请求体 32 KiB，SQL 使用绑定参数；错误响应不暴露 SQL、密码或 token，记录 request_id。注册、登录、变更和聊天均有限流。MySQL/Redis 连接设超时。默认没有反向代理，不信任客户端伪造的代理 IP 头。Go 静态入口提供 CSP、内容类型保护和资源缓存，未知 API 路径不回退到网页。

Compose 只运行一个容器，映射本机 8088 到 Go 的 8080。MySQL 和 Redis 只监听容器内回环地址，存储使用两个数据卷。初始化程序与 Bash 脚本管理子进程；MySQL 使用官方初始化入口，Go 和 Redis 以 mysql 用户运行。任何子进程异常退出会结束整套应用，由 Docker 重启。停止时向所有子进程发送 SIGTERM 并等待退出，Compose 提供 45 秒关闭时间。`/health/ready` 同时检查数据库与 Redis。

默认使用单实例 API 和单机 Redis；多 API 实例可共享 SQL/Redis，由 outbox 的跳锁和 Lua 预占协调，但没有提供多实例容量基准。Lua 使用多 key，部署要求单机 Redis，不支持直接切换 Redis Cluster。公网部署需配置真实域名、TLS、`COOKIE_SECURE=true`、备份与数据库最小权限。当前版本未提供邮件验证、密码找回、封禁后台、语音或反作弊，不把这些功能描述成已完成。
