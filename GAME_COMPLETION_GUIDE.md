# Knowledge Game — Step-by-Step Guide to a Functioning Multiplayer Trivia Game

This guide turns the current codebase into a working multiplayer trivia game while keeping **Phase 1 focused on functionality**. Security hardening is intentionally kept minimal here (only the essentials needed so the game itself works properly and doesn't break basic game rules), with a checklist at the end for **Phase 2 (Cybersecurity / AppSec Practice)**.

---

## Current Baseline (What Already Works vs. What's Missing)

Already implemented in the repo:
- **Config, MySQL & Redis wiring**: [`main.go`](main.go), [`config/load.go`](config/load.go), [`docker-compose.yml`](docker-compose.yml) (config validation for `.env`, YAML, and a 32+ byte `auth.sign_key` is already in place).
- **Auth & Users**: Registration, login, profile, and admin user list via [`transport/httpserver/userhandler`](transport/httpserver/userhandler) and [`transport/httpserver/adminhandler`](transport/httpserver/adminhandler).
- **Matchmaking entry & scheduler**: `POST /matching/add-to-waiting-list` ([`transport/httpserver/matchinghandler/add_to_wait_list.go`](transport/httpserver/matchinghandler/add_to_wait_list.go)) and periodic scheduler ([`scheduler/scheduler.go`](scheduler/scheduler.go)).
- **Presence write path**: Middleware calls `UpsertPresence` ([`transport/httpserver/middleware/upsert_presence.go`](transport/httpserver/middleware/upsert_presence.go)) to write `presence:<userID>` into Redis.
- **Stubbed / incomplete parts**:
  - [`service/presenceservice/service.go`](service/presenceservice/service.go) has a hardcoded `GetPresence` stub and a struct tag typo (`koans:"expire"` instead of `koanf:"expire"`).
  - [`service/matchingservice/service.go`](service/matchingservice/service.go) always queries `TechCat`, ignores `GetPresence` errors, mis-allocates `presenceUserIDs` with leading zeros, uses `<` instead of checking fresh presence, never removes matched/stale players, and only prints pairs with `fmt.Println(mu)`.
  - [`entity/game.go`](entity/game.go) and [`entity/question.go`](entity/question.go) exist, but there are **no migrations, repositories, services, handlers, or real-time transport** for questions or games yet.

---

## Step 1: Fix Presence (`presenceservice` + `redispresence`)

Right now, `UpsertPresence` writes keys to Redis with an expiry of `0` (because of the struct tag typo), and `GetPresence` ignores Redis and returns dummy IDs `1, 2, 3`.

1. **Fix the config struct tag** in [`service/presenceservice/service.go`](service/presenceservice/service.go):
   - Change `Expire time.Duration ` + `` `koans:"expire"` `` to `` `koanf:"expire"` `` so `config.yml`'s `presence.expire: "60m"` actually loads.
2. **Add batch presence lookup** in [`repository/redis/redispresence/presence.go`](repository/redis/redispresence/presence.go):
   - Add a method like `GetBatch(ctx context.Context, keys []string) (map[string]int64, error)` using Redis `MGet(ctx, keys...)`.
   - Skip `nil` values (missing/expired keys) and parse non-nil values into `int64` timestamps.
   - Update `Repository` interface in [`service/presenceservice/service.go`](service/presenceservice/service.go) to include it.
3. **Implement `GetPresence`** in [`service/presenceservice/service.go`](service/presenceservice/service.go):
   - Build keys `fmt.Sprintf("%s:%d", s.config.Prefix, userID)` for each ID in `req.UserIDs` (return empty slice immediately if `req.UserIDs` is empty).
   - Call `s.repo.GetBatch(...)` and map found entries into `[]dto.GetPresenceItem{UserID, Timestamp}`.

**Verify:** Start Redis + `cmd/presenceserver/server.go`, hit any presence-tracked HTTP route (e.g. `GET /users/profile`), then run `cmd/presenceclient/main.go` (or inspect Redis keys) and confirm you get back the real user ID and timestamp.

---

## Step 2: Fix Matchmaking Correctness (`matchingservice` + `redismatching`)

Right now, `matchingservice.match` has several bugs that prevent real matchmaking.

1. **Query the actual category** in [`service/matchingservice/service.go`](service/matchingservice/service.go):
   - Change `s.repo.GetWaitingListByCategory(ctx, entity.TechCat)` to `s.repo.GetWaitingListByCategory(ctx, cat)`.
2. **Handle `GetPresence` errors and fix the slice bug**:
   - Check `if err != nil { ...; return }` after `s.presenceClient.GetPresence(...)`.
   - Fix `presenceUserIDs := make([]uint, len(waitingMembers))` → `make([]uint, 0, len(presList.Items))` (or build a `map[uint]int64` of `userID -> presenceTimestamp`, which is cleaner and faster).
3. **Fix freshness & stale-user cleanup**:
   - Note the distinction between two timestamps:
     - **Waiting list score** (`wm.Timestamp`): when the player joined the queue. Remove them if older than `s.config.WaitTimeout` (e.g., `wm.Timestamp < timestamp.Now() - s.config.WaitTimeout.Microseconds()`).
     - **Presence timestamp** (`presMap[wm.UserID]`): when the player was last active. Keep them only if they appear in `presList` and their presence timestamp is recent (e.g., `>= timestamp.SecondBeforeNow(30)` — pick a window comfortable for your client polling/heartbeat).
   - Add `RemoveUsersFromWaitingList(ctx context.Context, cat entity.Category, userIDs []uint) error` in [`repository/redis/redismatching/matching_list.go`](repository/redis/redismatching/matching_list.go) using Redis `ZRem`.
   - Remove stale/offline players from the waiting list, and once pairs are matched, **remove matched `userIDs` from the waiting list** (or better yet, pop/claim pairs with a small Redis Lua script or `ZRem` before creating the match so two scheduler ticks don't match the same pair twice).
4. **Emit / trigger game creation instead of `fmt.Println(mu)`**:
   - Decide how matchmaking hands off to the game service:
     - **Simplest (recommended first):** Inject a `GameCreator` interface (`CreateGame(ctx context.Context, cat entity.Category, userIDs []uint) (entity.Game, error)`) directly into `matchingservice.Service` since both live in the main process.
     - **Optional event-driven:** Also publish `MatchedUsers` to Redis Pub/Sub (`matching.users_matched`, see [`cmd/redispubsubserver/server.go`](cmd/redispubsubserver/server.go) and [`rpcmessage/matching.proto`](rpcmessage/matching.proto)) so WebSocket/SSE connections get notified immediately when a match is created.

---

## Step 3: Add Game & Question Database Schema (Migrations + Seed Data)

Create new `sql-migrate` files under [`repository/mysql/migrations`](repository/mysql/migrations) (continuing after `0006_add_permissions_and_access_controls_to_tables.sql`):

1. **`0007_create_questions_tables.sql`**:
   - `questions`: `id`, `category` (`VARCHAR(64)` — matches `entity.Category` strings `"tech"`, `"history"`, `"sports"`, or a `categories` table if you prefer), `difficulty` (`TINYINT`), `content` (`TEXT`), `correct_choice` (`TINYINT`), `created_at`.
   - `possible_answers`: `id`, `question_id` (FK to `questions.id`), `choice` (`TINYINT`, 1..4), `content` (`VARCHAR(512)`), `UNIQUE(question_id, choice)`.
   - *Note on existing entities:* [`entity/question.go`](entity/question.go) has `CategoryID uint` and `CorrectAnswerID uint`, whereas [`entity/game.go`](entity/game.go) has `Category entity.Category` and `PlayerAnswer.Choice entity.PossibleAnswerChoice`. Aligning on `Category` (`entity.Category`) and `CorrectChoice` (`PossibleAnswerChoice`, or keeping `CorrectAnswerID` pointing to `possible_answers.id`) early will save lots of mapping friction.
2. **`0008_create_games_tables.sql`**:
   - `games`: `id`, `category` (`VARCHAR(64)`), `status` (`VARCHAR(32)`: `waiting`/`in_progress`/`finished`), `current_round` (`INT DEFAULT 0`), `round_started_at` (`TIMESTAMP NULL`), `round_ends_at` (`TIMESTAMP NULL`), `winner_id` (`INT NULL`), `created_at`, `finished_at` (`TIMESTAMP NULL`).
   - `game_questions`: `id`, `game_id`, `question_id`, `round_number` (`INT`), `UNIQUE(game_id, round_number)`.
   - `players` (participants in a game): `id`, `game_id`, `user_id`, `score` (`INT DEFAULT 0`), `UNIQUE(game_id, user_id)`.
   - `player_answers`: `id`, `game_id`, `player_id`, `question_id`, `choice` (`TINYINT`), `is_correct` (`BOOLEAN`), `points_awarded` (`INT`), `answered_at` (`TIMESTAMP`), `UNIQUE(player_id, question_id)`.
3. **`0009_seed_questions.sql`** (or a small Go seed command):
   - Insert at least 5–10 questions per category (`tech`, `history`, `sports`) with 4 `possible_answers` each so you can immediately play full matches.

---

## Step 4: Build Question & Game Repositories (`repository/mysql`)

Follow the exact pattern of [`repository/mysql/mysqluser`](repository/mysql/mysqluser):

1. **`repository/mysql/mysqlquestion`**:
   - `GetRandomByCategory(ctx context.Context, cat entity.Category, limit int) ([]entity.Question, error)` — pick `N` random questions (e.g., 5 per game) along with their `possible_answers`.
   - `Create(ctx context.Context, q entity.Question) (entity.Question, error)` (handy for adding questions via an admin endpoint later).
2. **`repository/mysql/mysqlgame`**:
   - `CreateGameWithPlayersAndQuestions(ctx context.Context, game entity.Game, userIDs []uint, questionIDs []uint) (entity.Game, error)` — wrap in a SQL transaction (`db.BeginTx`) so `games`, `players`, and `game_questions` are created atomically.
   - `GetGameByID(ctx context.Context, gameID uint) (entity.Game, error)` and `GetActiveGameForUser(ctx context.Context, userID uint) (entity.Game, error)`.
   - `UpdateRoundState(ctx context.Context, gameID uint, status string, round int, startedAt, endsAt time.Time) error` — use conditional `WHERE` checks or a transaction so round transitions happen cleanly once.
   - `SubmitAnswerAndAddScore(ctx context.Context, answer entity.PlayerAnswer, points int) error` — insert into `player_answers` (relying on `UNIQUE(player_id, question_id)` to reject duplicates) and increment `players.score` inside one transaction.
   - `FinishGame(ctx context.Context, gameID uint, winnerID uint) error`.

---

## Step 4a: Generate Questions Nightly with the Gemini API Free Tier

Keep the Step 3 seed data so a fresh installation can play immediately. Build a standalone Go worker in `cmd/questionworker` that runs once, targets **50 new questions per night** across all categories, and exits. Gameplay reads from MySQL even when Gemini is unavailable.

1. **Keep usage free.** Create a dedicated Google AI Studio project with billing disabled. Choose free models in priority order. Gemini uses low thinking and structured output. Gemma uses a JSON prompt. Check [Gemini pricing](https://ai.google.dev/gemini-api/docs/pricing) and [the project's active limits](https://aistudio.google.com/rate-limit) before deployment. Treat 50 as a target because quotas can change. Use standard generation requests and disable paid tools.
2. **Run the worker.** Apply migrations through `0010_question_generation.sql` and start MySQL. Create a private `.env.questionworker` in the project root with `GEMINI_API_KEY` and `GEMINI_MODELS` (for example, `gemini-3.6-flash`). Compose supplies the database settings. Run `docker compose build questionworker`, then `docker compose run --rm -e QUESTION_TARGET=5 questionworker`. Review each question and enter `y` to publish it. The target counts all questions published by the worker that UTC day.
   - After reviewing the first batches, schedule the following on a host using UTC. Replace the project path. Automatic approval publishes every candidate that passes validation, including any factual errors.

     ```cron
     0 2 * * * cd /path/to/knowledge-game && docker compose run --rm -T -e QUESTION_AUTO_APPROVE=true questionworker
     ```
3. **Generate five questions per request.** Rotate through `tech`, `history`, and `sports`, starting with the least populated category. Request [structured JSON](https://ai.google.dev/gemini-api/docs/structured-output) with category, difficulty (1–3), content, four distinct answers in choice order, and `correct_choice` (1–4). Ask for one unambiguous correct answer and stable facts. Send only trivia content to Gemini.
4. **Validate before publishing.** Reject invalid fields, blank or repeated answers, and duplicate prompts after normalizing case and whitespace. Compare against both existing questions and the current batch. Review the first few batches for factual errors and ambiguity before inserting them. Valid JSON alone cannot establish correctness.
5. **Make retries safe.** Use a follow-up migration for a generation log with a unique normalized prompt hash and a UTC run date. Include existing questions in duplicate checks. Serialize runs and save each log entry, question, and four answers in one transaction using the Step 4 repository. On restart, count committed entries for that date and generate only the remainder.
6. **Bound API usage.** Cap each nightly run at 15 requests including retries. List model IDs in priority order, separated by commas. On timeouts, HTTP 429, 404, 5xx or unusable responses, try the next model for the same batch. Each attempt counts toward the daily limit. Start each new batch with the first model. Log accepted, rejected, and missing counts and exit with an error if the target is missed. Keep the API key out of logs.

**Verify** with a five-question local run. Check that each new question has four choices and one matching answer key. Rerun for the same UTC date and confirm it makes zero additional requests. Simulate all models failing midway and confirm a retry fills only the shortfall.

---

## Step 5: Design & Implement the Game Loop (`service/gameservice`)

Define clear rules for a match (keep them simple first):
- **Match format**: 2 players, 5 rounds (questions), 20 seconds per round.
- **Game states**: `in_progress` → round 1..5 → `finished`.

Implement `service/gameservice`:
1. **`CreateGame(ctx, cat, userIDs)`**:
   - Check that neither user is already in an active game (or return the active one if needed).
   - Fetch `5` random questions for `cat` from `mysqlquestion`.
   - Persist the game, `players`, and `game_questions` via `mysqlgame`.
   - Start round 1 (`current_round = 1`, `round_started_at = now`, `round_ends_at = now + 20s`) and schedule/trigger round progression.
   - Notify both players via the real-time hub (Step 6) or let them fetch it via `GET /games/active`.
2. **`GetGameState(ctx, userID, gameID)`**:
   - Verify `userID` is one of the `players` in `gameID`.
   - Return current round, remaining time, current question + `possible_answers` (**without `CorrectAnswerID`/`correct_choice`**), and current scores.
3. **`SubmitAnswer(ctx, userID, gameID, questionID, choice)`**:
   - Validate `choice.IsValid()`.
   - Verify `userID` is a player in `gameID`, `game.Status == "in_progress"`, `questionID` matches `current_round`, and **server time `time.Now()` <= `round_ends_at`**.
   - Compare `choice` to the question's correct answer on the server.
   - Award 100 points for a correct answer and zero for a wrong or missed answer. Each player can answer once per round.
   - Save atomically via `SubmitAnswerAndAddScore`.
   - If **both players have answered** the current round early, immediately advance to the next round (or finish the game if it was the last round) instead of waiting for the 20s timer.
4. **Round timer / Game completion**:
   - Use a per-game timer goroutine (or Redis keyspace/scheduler check) that fires at `round_ends_at` if players haven't both answered yet.
   - When advancing: reveal the previous round's correct answer + updated scores, then send the next question (or if round 5 is done, compute `winner_id`—highest score, `0` for draw—call `FinishGame`, and send the final scoreboard).

---

## Step 6: Add Real-Time Transport + Game HTTP Endpoints

A multiplayer trivia game feels sluggish over plain polling, though having **both** HTTP endpoints (for initial state/fallback) and **WebSockets** (for live events) makes testing and frontend integration super easy.

1. **HTTP Endpoints** under a new `transport/httpserver/gamehandler` (protected by `middleware.Auth` + `middleware.UpsertPresence`):
   - `GET /games/active` — returns the player's current active game (so a client polling after `add-to-waiting-list` or reconnecting after a refresh immediately finds their match).
   - `GET /games/:id` — returns current game state, scores, and current question (without correct answer).
   - `POST /games/:id/answers` — fallback HTTP endpoint to submit `{ "question_id": ..., "choice": ... }` (deriving `UserID` from `claims.GetClaimsFromEchoContext`, just like `matchinghandler`).
   - `GET /games/:id/ws` — WebSocket upgrade endpoint.
2. **WebSocket Hub** (e.g., `transport/httpserver/wshub` or `gorilla/websocket` / `coder/websocket`):
   - Authenticate on the HTTP upgrade request using the existing JWT middleware (or query/header token passed at handshake) and verify the user is a player in `gameID` (or register user-level sockets at `/ws` so matchmaking can push `match_found` directly).
   - Server → Client events:
     - `match_found` `{ game_id, category, opponents }`
     - `round_started` `{ round, question, possible_answers, ends_at }` *(no correct answer!)*
     - `round_ended` `{ round, correct_choice, scores }`
     - `game_finished` `{ winner_id, final_scores }`
   - Client → Server events:
     - `submit_answer` `{ game_id, question_id, choice }` (calls the exact same `gameservice.SubmitAnswer` use case as the HTTP handler).
   - Keep a simple `sync.RWMutex`-protected map of `userID -> conn` (or `gameID -> map[userID]conn`) and broadcast updates on state transitions.
3. **Wire everything in [`main.go`](main.go) and [`transport/httpserver`](transport/httpserver)**:
   - Add `Game` (and `Question` if needed) to [`transport/httpserver/services.go`](transport/httpserver/services.go) and [`transport/httpserver/httpserver.go`](transport/httpserver/httpserver.go).
   - Register `gameHandler.SetRoutes(s.Router)`.

---

## Step 7: End-to-End Smoke Test Plan (Play a Full Match!)

Before moving on to security hardening, verify the entire game loop works locally:

1. **Start infrastructure & run migrations**:
   - Ensure `.env` exists (based on `.env.example`) with a 32+ char `GAMEAPP_AUTH__SIGN_KEY` and DB/Redis credentials.
   - `docker compose up -d`
   - Run `sql-migrate up -config=repository/mysql/dbconfig.yml -env=production`
2. **Start both Go processes**:
   - Terminal 1: `go run ./cmd/presenceserver/server.go`
   - Terminal 2: `go run ./main.go`
3. **Simulate two players** (via `curl` + `websocat` / Postman / a quick Go test script):
   - Register & login User A and User B (`POST /users/register`, `POST /users/login`).
   - Both call `POST /matching/add-to-waiting-list` with `{"category": "tech"}` (this also refreshes their presence via middleware).
   - Wait up to `scheduler.interval_second` (30s in `config.yml`, or temporarily lower to `3s` for dev).
   - Confirm both users receive `match_found` (or see the game via `GET /games/active`).
   - Play through all 5 rounds: submit answers for both players, test letting one round time out, verify scores update accurately, and confirm `game_finished` sets the `winner_id` in MySQL.

---

## Only Major Security Things Kept in Phase 1 vs. Deferred to Phase 2

### Kept in Phase 1 (Minimal essentials)
- **Secret hygiene**: Keep `.env` untracked in git and keep `GAMEAPP_AUTH__SIGN_KEY` required at startup (already enforced in [`config/load.go`](config/load.go)).
- **Actor identity from JWT**: Always take `UserID` from JWT claims in handlers, never trust a `user_id` field from the JSON body.
- **Game integrity**: Never include `CorrectAnswerID` / `correct_choice` in active question DTOs, enforce server receipt time against `round_ends_at`, and enforce `UNIQUE(player_id, question_id)` so a player can't answer twice.

### Intentionally Deferred to Phase 2 (Your AppSec Practice Backlog)
Once the game is fun and working end-to-end, come back to the security audit items as hands-on AppSec exercises:
1. **JWT & Auth**: Pin `WithValidMethods([]string{"HS256"})`, enforce `sub` (access vs refresh) and `exp`, add refresh token rotation/revocation & logout.
2. **AuthZ bug fix**: Combine user-specific and role-based permission IDs in [`repository/mysql/mysqlac/access_control.go`](repository/mysql/mysqlac/access_control.go) + [`service/authzservice/service.go`](service/authzservice/service.go).
3. **Abuse & Rate Limiting**: Redis-backed rate limits on register, login, matchmaking, and answer endpoints; request body size limits.
4. **gRPC & Network Boundary**: Add mTLS / service auth on `presenceserver`, make the dial address configurable instead of hardcoded `:8086` + `grpc.WithInsecure()`, bind Compose DB/Redis ports to `127.0.0.1`.
5. **WebSocket Hardening**: Origin checks, bounded message sizes, per-connection send buffers/backpressure, rate limits.
6. **Observability & Error Hygiene**: Redact phone numbers/JWT details from logs, normalize error messages returned by [`pkg/httpmessage/mapper.go`](pkg/httpmessage/mapper.go), add `/healthz` & `/readyz`, graceful shutdown for gRPC and HTTP error return.
7. **Supply Chain & Tests**: Upgrade Echo (CVE-2026-118263 hygiene), run `govulncheck ./...`, add unit/concurrency tests, and add a non-root multi-stage `Dockerfile`.
