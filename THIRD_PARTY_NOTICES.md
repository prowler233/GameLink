# Third-party references and notices

GameLink's original code is licensed under Apache-2.0. Third-party materials retain their respective copyrights and licenses. This project is independent and is not endorsed by Heroic Labs, Google, or the Gorilla authors.

| Project | License | Use |
| --- | --- | --- |
| [Nakama](https://github.com/heroiclabs/nakama) | Apache-2.0 | Architectural reference for parties, room membership, and persistent leaderboard records. Not embedded as a server or dependency. |
| [Open Match](https://github.com/googleforgames/open-match) | Apache-2.0 | Conceptual reference for Ticket, Pool, Match Function, evaluation and Assignment. No Open Match service or source file is bundled into GameLink. |
| [Gorilla WebSocket](https://github.com/gorilla/websocket) | BSD-2-Clause | Runtime dependency; `internal/realtime/hub.go` adapts the single-reader/single-writer chat pump pattern with per-user routing, persistence, ACKs, presence and bounded queues. Original attribution is retained. |

The upstream license texts are in `licenses/NAKAMA-APACHE-2.0.txt`, `licenses/OPEN-MATCH-APACHE-2.0.txt`, and `licenses/GORILLA-WEBSOCKET.txt`.

The single-container distribution additionally runs the unmodified MySQL Community Server from the official `mysql:8.4` base image and the unmodified Redis executable and runtime libraries from `redis:7.4-alpine`. MySQL's upstream notices remain in the base image. Redis 7.4 is offered under RSALv2 or SSPLv1; its exact upstream terms are retained in `licenses/REDIS-LICENSE.txt`. These bundled programs retain their own licenses and are not relicensed under GameLink's Apache-2.0 license. Their upstream source is available from [MySQL](https://github.com/mysql/mysql-server) and [Redis](https://github.com/redis/redis/tree/7.4).

Go module license texts and frontend package license texts are collected by `scripts/collect_licenses.py` from the installed, version-locked dependencies. They are bundled in `licenses/go/` and `web/public/licenses/`. React and React DOM use MIT; lucide-react uses ISC, with the upstream icon notices retained in its license file. Module versions are recorded in `go.mod` / `go.sum`; frontend versions are in `web/package-lock.json`.

The platform uses text and geometric artwork rendered with CSS and licensed icon components. It does not redistribute game artwork or claim ownership of game titles. Game names are descriptive references to third-party products.
