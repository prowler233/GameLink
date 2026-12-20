"""Generate the checked-in, machine-readable HTTP contract."""
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
def ref(name): return {"$ref": f"#/components/schemas/{name}"}
def obj(properties, required=None):
    return {"type": "object", "properties": properties, "required": required or list(properties)}
def text(**kw): return {"type": "string", **kw}
def integer(**kw): return {"type": "integer", **kw}
def array(items): return {"type": "array", "items": items}
uuid = text(format="uuid")
date = text(format="date-time")
nullable_uuid = {"type": ["string", "null"], "format": "uuid"}
region = text(enum=["asia", "europe", "america"])
schemas = {
    "Error": obj({"error": obj({"code": text(), "message": text()}), "request_id": uuid}),
    "User": obj({"id": integer(), "username": text(), "role": text(enum=["user", "admin"]), "current_room_id": nullable_uuid, "active_ticket_id": nullable_uuid, "created_at": date}),
    "Game": obj({"id": integer(), "slug": text(), "name": text(), "genre": text(), "description": text(), "match_size": integer(minimum=2, maximum=10), "enabled": {"type": "boolean"}, "created_at": date}),
    "Member": obj({"room_id": uuid, "user_id": integer(), "username": text(), "ready": {"type": "boolean"}, "online": {"type": "boolean"}, "joined_at": date}),
    "Room": obj({"id": uuid, "game_id": integer(), "owner_id": integer(), "name": text(), "region": region, "capacity": integer(), "status": text(enum=["open", "in_progress", "completed", "closed"]), "source": text(enum=["manual", "matchmaking"]), "created_at": date, "updated_at": date}),
    "Ticket": obj({"id": uuid, "user_id": integer(), "game_id": integer(), "region": region, "rating": integer(), "status": text(enum=["queued", "matched", "canceled", "expired"]), "room_id": nullable_uuid, "created_at": date, "expires_at": date}),
    "Message": obj({"id": integer(), "room_id": uuid, "user_id": integer(), "username": text(), "client_id": uuid, "content": text(), "created_at": date}),
    "Rank": obj({"game_id": integer(), "user_id": integer(), "username": text(), "score": integer(), "wins": integer(), "played": integer(), "rank": integer()}),
    "Register": obj({"username": text(pattern="^[a-zA-Z0-9_]{3,24}$"), "email": text(format="email"), "password": text(minLength=10, maxLength=72)}),
    "Login": obj({"email": text(format="email"), "password": text(maxLength=72)}),
    "GameInput": obj({"slug": text(pattern="^[a-z0-9-]{2,40}$"), "name": text(minLength=2, maxLength=80), "genre": text(minLength=1, maxLength=40), "description": text(maxLength=500), "match_size": integer(minimum=2, maximum=10), "enabled": {"type": "boolean"}}),
    "CreateRoom": obj({"game_id": integer(minimum=1), "name": text(minLength=2, maxLength=80), "region": region, "capacity": integer(minimum=2, maximum=10)}),
    "SendMessage": obj({"client_id": uuid, "content": text(minLength=1, maxLength=1000)}),
}
schemas["RoomView"] = {"allOf": [ref("Room"), obj({"game": ref("Game"), "members": array(ref("Member"))})]}
schemas["Session"] = obj({"user": ref("User"), "access_token": text()})
paths = {}
def operation(method, path, summary, response=None, body=None, auth=False, success=200, query=None, description=None):
    parameters = []
    for part in path.split("/"):
        if part.startswith("{"):
            name = part[1:-1]
            parameters.append({"name": name, "in": "path", "required": True, "schema": uuid if name == "id" else integer(minimum=1)})
    for name, schema in (query or {}).items():
        parameters.append({"name": name, "in": "query", "schema": schema})
    result = {"summary": summary, "operationId": method + "_" + path.replace("/", "_").replace("{", "").replace("}", ""), "tags": [path.strip("/").split("/")[0]], "security": [{"bearerAuth": []}, {"cookieAuth": []}] if auth else [], "responses": {str(success): {"description": "Success"}, "default": {"description": "Structured API error", "content": {"application/json": {"schema": ref("Error")}}}}}
    if parameters: result["parameters"] = parameters
    if response: result["responses"][str(success)]["content"] = {"application/json": {"schema": response}}
    if body: result["requestBody"] = {"required": True, "content": {"application/json": {"schema": body}}}
    if description: result["description"] = description
    paths.setdefault("/api/v1" + path, {})[method.lower()] = result

operation("POST", "/auth/register", "注册并登录", ref("Session"), ref("Register"), success=201)
operation("POST", "/auth/login", "登录", ref("Session"), ref("Login"))
operation("GET", "/auth/me", "当前用户", obj({"user": ref("User")}), auth=True)
operation("POST", "/auth/logout", "注销 JWT 并清理 Cookie", auth=True, success=204)
operation("GET", "/games", "启用游戏列表", obj({"items": array(ref("Game"))}))
operation("GET", "/admin/games", "管理员游戏列表", obj({"items": array(ref("Game"))}), auth=True)
operation("POST", "/admin/games", "管理员新增游戏", ref("Game"), ref("GameInput"), True, 201)
operation("PUT", "/admin/games/{game}", "管理员更新游戏", ref("Game"), ref("GameInput"), True)
operation("GET", "/rooms", "等待中的房间", obj({"items": array(ref("RoomView")), "total": integer(), "page": integer(), "page_size": integer()}), query={"game_id": integer(minimum=1), "region": region, "page": integer(minimum=1, maximum=1000, default=1)})
operation("GET", "/rooms/{id}", "房间快照", ref("RoomView"))
operation("POST", "/rooms", "创建房间", ref("Room"), ref("CreateRoom"), True, 201)
for action, summary in [("join", "加入房间"), ("leave", "离开等待中的房间"), ("start", "房主开局"), ("close", "房主关闭房间")]:
    operation("POST", f"/rooms/{{id}}/{action}", summary, auth=True, success=204)
operation("DELETE", "/rooms/{id}/members/{uid}", "房主移除成员", auth=True, success=204)
operation("PUT", "/rooms/{id}/ready", "设置准备状态", body=obj({"ready": {"type": "boolean"}}), auth=True, success=204)
operation("POST", "/admin/rooms/{id}/results", "管理员核验并结算", body=obj({"winner_ids": array(integer(minimum=1))}), auth=True, success=204)
operation("POST", "/matchmaking/tickets", "创建或返回相同的活跃票据", ref("Ticket"), obj({"game_id": integer(minimum=1), "region": region}), True, 201)
operation("GET", "/matchmaking/tickets/current", "最近一次匹配票据", obj({"ticket": {"anyOf": [ref("Ticket"), {"type": "null"}]}}), auth=True)
operation("DELETE", "/matchmaking/tickets/{id}", "取消本人票据", auth=True, success=204)
operation("GET", "/rooms/{id}/messages", "聊天历史与游标补拉", obj({"items": array(ref("Message")), "has_more": {"type": "boolean"}}), auth=True, query={"after_id": integer(minimum=0), "limit": integer(minimum=1, maximum=100, default=50)}, description="无游标时返回最近 N 条并按 ID 升序排列；有游标时获取严格大于 after_id 的消息。")
operation("POST", "/rooms/{id}/messages", "幂等发送聊天消息", ref("Message"), ref("SendMessage"), True, 201)
operation("GET", "/presence", "批量在线状态", obj({"online": {"type": "object", "additionalProperties": {"type": "boolean"}}}), auth=True, query={"user_ids": text(description="逗号分隔，最多 100 位玩家")})
operation("GET", "/leaderboards/{game}", "游戏积分前 100 名", obj({"items": array(ref("Rank")), "source": text(enum=["redis", "mysql"])}))
operation("GET", "/ws", "升级 WebSocket", auth=True, success=101, description="精确校验 Origin，使用 Cookie 或 Bearer；实时事件协议见 docs/api.md。")
for endpoint in ["live", "ready"]:
    paths[f"/health/{endpoint}"] = {"get": {"summary": f"Health {endpoint}", "responses": {"200": {"description": "Healthy"}, "503": {"description": "Unavailable"}}}}
spec = {"openapi": "3.1.0", "info": {"title": "GameLink API", "version": "1.0.0", "description": "模块化单体实时组队平台。Cookie 写操作必须带 APP_ORIGIN 对应的 Origin。管理员接口还要求 user.role=admin。"}, "servers": [{"url": "http://localhost:8088"}], "paths": paths, "components": {"schemas": schemas, "securitySchemes": {"bearerAuth": {"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}, "cookieAuth": {"type": "apiKey", "in": "cookie", "name": "gamelink_session"}}}}
(ROOT / "docs" / "openapi.json").write_text(json.dumps(spec, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
print(f"Generated {len(paths)} OpenAPI paths.")
