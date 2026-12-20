# GameLink

多游戏实时组队与智能匹配平台。采用 Go / Gin / GORM / MySQL / Redis / Lua / Gorilla WebSocket / JWT 和 React / TypeScript，使用模块化单体架构。

实现了注册登录、管理员游戏管理、房间创建与加入、房主转移、踢人、准备与开局、自动匹配及取消、房间实时聊天、断线消息补拉、多连接在线状态、管理员结果结算和游戏积分排行榜。页面适配桌面和手机。

## 启动

默认部署只运行一个名为 **gamelink** 的容器，内部包含网页、Go API、MySQL 和 Redis。需要 Docker Desktop 或 Docker Engine + Compose。Windows 可一键启动并打开网页：

```powershell
.\scripts\start.ps1
```

也可以在项目根目录手动执行：

```powershell
.\scripts\setup.ps1
docker compose up -d --build --wait
```

Linux / macOS：

```sh
sh scripts/setup.sh
docker compose up -d --build --wait
```

打开 **http://localhost:8088**。网页与 API 共用此入口，API 前缀 `/api/v1`；就绪检查：`http://localhost:8088/health/ready`。以后在 Docker Desktop 中启动 **gamelink** 这一个容器即可，或执行 `docker start gamelink`。

![GameLink 组队大厅](docs/screenshots/lobby-desktop.png)

首次启动自动执行版本化 SQL 迁移并初始化 VALORANT、英雄联盟、APEX 三款游戏。可直接在界面注册普通玩家。管理员邮箱默认为 `admin@gamelink.local`，随机密码在本机 `.env` 的 `ADMIN_PASSWORD` 中；没有写死的默认密码。管理员从右上角菜单进入游戏管理，在进行中的房间中核验并提交结果。

`.env` 由初始化脚本生成，已有文件会保留。不要提交该文件。当前机器的 Docker 镜像源曾返回 403，因此本机 `.env` 已配置官方备用主机名。可通过 `GO_IMAGE`、`NODE_IMAGE`、`MYSQL_IMAGE`、`REDIS_IMAGE` 覆盖构建阶段的基础镜像；它们用于组装最终镜像，不会分别启动为业务容器。

```powershell
docker compose ps
docker compose logs --tail 100 app
docker stop gamelink
docker start gamelink
docker compose down
```

`down` 保留两个数据卷，分别保存 MySQL 数据和 Redis AOF，重启或重建容器不会清空数据。测试使用独立的 `gamelink-test` 项目，不访问业务库。

## 本地开发

Go 1.25+、Node.js 24+。两个终端分别运行：

```powershell
# 终端一：启动数据库、Redis 和 Go API
.\scripts\dev.ps1
```

```powershell
# 终端二：启动 Vite
cd web
npm ci
npm run dev
```

访问 `http://localhost:5173`。Vite 代理到本机 8080 的 API 与 WebSocket。开发依赖使用独立的 `compose.dev.yaml` 与开发数据卷；默认正式部署仍只有一个 `gamelink` 容器。

## 设计与使用

1. **手动组队**：创建房间 → 其他玩家加入 → 所有人准备 → 房主开局。
2. **智能匹配**：选择游戏、地区 → 加入队列 → 满足人数和实力条件后自动建房。5 分钟超时，可主动取消。
3. **聊天**：只允许房间成员发送。服务端持久化后返回 ACK；相同 `client_id` 重试不会重复保存。前端显示未确认消息并提供重试，重连通过历史接口补拉。
4. **积分**：游戏在平台外进行；管理员核验实际结果后提交获胜成员。胜者 +25，其他参与者 +5。普通玩家不能自行加分。
5. **约束**：一个玩家同时只能处于一个活跃房间或一个匹配队列；游戏进行时禁止退出；房主在等待阶段退出会自动转移房主。

## 文档

- [需求与架构](docs/architecture.md)
- [HTTP 与 WebSocket 接口](docs/api.md)
- [OpenAPI 3.1](docs/openapi.json)
- [Go 后端实习面试技术讲解](docs/interview.md)
- [实际验证记录](docs/verification.md)
- [开源参考与第三方声明](THIRD_PARTY_NOTICES.md)

## 检查命令

```powershell
go test ./...
go vet ./...
cd web
npm test
npm run build
```

真实 MySQL / Redis 集成测试和 Linux race detector：

```powershell
docker compose -f compose.test.yaml run --build --rm test
```

浏览器测试已提供，需先启动完整平台：

```powershell
cd web
npx playwright install chromium
npm run test:e2e
```

未设置 `INTEGRATION=1` 时，普通 `go test ./...` 明确跳过外部依赖集成测试。运行集成测试需使用独立 `gamelink_test` 数据库与显式 Redis 地址；测试会清空该测试库和 Redis 的 DB 15。

## 代码结构

```text
cmd/server/              启动、依赖组装、优雅关闭
internal/auth/           JWT 签发与严格校验
internal/config/         环境配置
internal/httpapi/        Gin 路由、鉴权、限流、参数和错误处理
internal/model/          GORM 数据模型
internal/service/        用户、游戏、房间、匹配、聊天、在线状态、积分、outbox
internal/service/scripts/ 原子预占、租约释放、索引重建、积分投影 Lua
internal/matching/       可独立测试的匹配候选生成
internal/realtime/       WebSocket 连接、读写协程、用户消息分发
migrations/             内嵌版本化 MySQL 迁移
tests/integration/      真实数据库、Redis 和 WebSocket 集成用例
web/                    React / TypeScript 页面与浏览器用例
docs/                   接口、架构、面试和验证说明
```

适合课程项目、实习面试与小型团队部署。当前匹配对象是单个玩家，房间即组队小队；未实现预组队整体排队、语音、反作弊、游戏服务器分配或真实对局结果自动验证。智能匹配采用可解释的规则与等待时间扩窗，没有调用机器学习模型。
