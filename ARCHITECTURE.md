# Knowledge Game Architecture

## Purpose and scope

Knowledge Game is a Go backend for account management, authorization, player presence, and matchmaking. The repository is organized as a layered modular monolith with one deliberately separated process: presence is exposed through gRPC and can run independently from the main HTTP application.

This document explains the design visible in the repository. It is an architectural guide to the current implementation, not a proposal for an entirely different system.

## System shape

The main application accepts HTTP requests, performs authentication and authorization, runs use cases, and persists data through MySQL and Redis. A presence server provides a gRPC boundary over the presence use case. The main application calls that boundary through an adapter, so matchmaking does not depend directly on the presence server's generated protobuf client.

```mermaid
flowchart LR
    Client[HTTP client] --> HTTP[Echo HTTP server]
    HTTP --> Middleware[JWT, access, presence middleware]
    Middleware --> Handlers[User, admin, matching handlers]
    Handlers --> Services[Application services]
    Services --> MySQL[(MySQL)]
    Services --> Redis[(Redis)]
    Services --> PresenceAdapter[Presence client adapter]
    PresenceAdapter --> GRPC[gRPC presence server]
    GRPC --> PresenceService[Presence service]
    PresenceService --> Redis
    Scheduler[Periodic scheduler] --> Matching[Matching service]
    Matching --> Redis
```

The main process is assembled in [`main.go`](main.go). The presence process is assembled in [`cmd/presenceserver/server.go`](cmd/presenceserver/server.go). Local infrastructure is defined in [`docker-compose.yml`](docker-compose.yml).

## Architectural layers

### Transport layer

The HTTP transport is built around Echo. [`transport/httpserver/httpserver.go`](transport/httpserver/httpserver.go) creates the router, installs request logging and panic recovery, registers feature handlers, and owns HTTP server lifecycle. Feature-specific routing and handlers live under:

- [`transport/httpserver/userhandler`](transport/httpserver/userhandler) for registration, login, and profile operations.
- [`transport/httpserver/adminhandler`](transport/httpserver/adminhandler) for administrative operations.
- [`transport/httpserver/matchinghandler`](transport/httpserver/matchinghandler) for waiting-list operations.
- [`transport/httpserver/middleware`](transport/httpserver/middleware) for cross-cutting request policies.

Handlers bind HTTP input into DTOs, obtain identity from JWT claims, call validators and services, then map domain or rich errors into HTTP responses. This keeps protocol concerns at the edge and makes the use-case services reusable by other transports.

The gRPC transport follows the same edge-adapter idea. [`transport/grpcserver/presenceserver/server.go`](transport/grpcserver/presenceserver/server.go) translates generated protobuf messages into DTOs, invokes the presence service, and translates the result back. Generated code is kept under [`rpcmessage/golang`](rpcmessage/golang), while the source contract is [`rpcmessage/presence.proto`](rpcmessage/presence.proto).

### Application services

The `service` packages contain feature use cases and their orchestration:

- `userservice` coordinates user persistence with authentication.
- `authnservice` issues and parses JWT-based identity tokens.
- `authzservice` evaluates permissions and access controls.
- `matchingservice` manages the waiting list and matching decisions.
- `presenceservice` records and reads player presence.
- `adminservice` provides the administrative application surface.

Services receive collaborators through constructors. For example, matching receives a matching repository and a presence abstraction, while presence receives a presence repository. This makes infrastructure replaceable at the composition root and prevents handlers from owning database or cache logic.

### DTOs and domain entities

[`dto`](dto) defines request and response shapes used between transports and services. This is an intentional boundary: protobuf messages and HTTP payloads do not become the internal application model by accident. [`entity`](entity) contains domain concepts such as users, roles, permissions, access controls, categories, games, questions, and waiting-list members.

Several domain enums expose validation helpers such as `IsValid`, keeping basic invariants close to the values they govern. Validators under [`validator`](validator) handle request-level validation, including user input and matching requests.

### Repository and adapter layers

The repository packages isolate persistence details:

- [`repository/mysql`](repository/mysql) owns the SQL connection and shared MySQL database handle.
- [`repository/mysql/mysqluser`](repository/mysql/mysqluser) implements user persistence.
- [`repository/mysql/mysqlac`](repository/mysql/mysqlac) implements permissions and access-control persistence.
- [`repository/redis`](repository/redis) owns the Redis client configuration.
- [`repository/redis/redismatching`](repository/redis/redismatching) implements waiting-list and matching state.
- [`repository/redis/redispresence`](repository/redis/redispresence) implements presence state.

The Redis client is further wrapped by [`adapter/redis`](adapter/redis), and the gRPC presence client is wrapped by [`adapter/presence`](adapter/presence). These adapters are useful anti-corruption boundaries: application services can depend on a focused capability rather than a vendor client or generated RPC type.

## Key request and background flows

### Authenticated HTTP request

1. Echo receives the request and applies request logging and recovery.
2. JWT middleware parses the token through `authnservice` and stores claims in the Echo context.
3. Optional access middleware asks `authzservice` whether the user's role has the required permission.
4. Presence middleware updates the user's Redis presence timestamp for activity-sensitive routes.
5. The feature handler binds and validates input, derives the user ID from claims, and invokes an application service.
6. The service reads or writes through a repository and returns a DTO or a typed/rich error.
7. The handler maps the result to the HTTP response.

This ordering centralizes security and activity tracking while leaving handlers focused on protocol translation.

### Matchmaking

Players are added to a Redis-backed waiting list through the matching handler. A scheduler created in [`scheduler/scheduler.go`](scheduler/scheduler.go) invokes `MatchWaitedUsers` at the configured interval. The matching service can query presence through the presence adapter, allowing matching policy to consider player activity without coupling the matching service to Redis keys or gRPC messages.

The scheduler uses a bounded context for each matching run and stops its jobs during application shutdown. This makes matching a periodic background concern rather than part of the latency-sensitive HTTP request path.

### Presence

The presence service stores timestamps with an expiry policy. The standalone presence server uses the same service and Redis repository as the main process, while callers use the protobuf contract through the presence adapter. The result is a small service boundary that can be deployed or scaled independently if presence traffic grows faster than the rest of the API.

## Configuration and operations

Configuration is assembled by [`config/load.go`](config/load.go) with a clear precedence model:

1. Built-in defaults provide required application behavior such as token subjects and graceful shutdown timeout.
2. YAML supplies environment-specific operational defaults.
3. `GAMEAPP_` environment variables override YAML using `__` as a nesting separator.

This approach supports local development with [`config.yml`](config.yml), containerized deployment with [`docker-compose.yml`](docker-compose.yml), and secret injection through environment variables. Credentials and signing keys are represented in [`.env.example`](.env.example) rather than committed as runtime values.

Database schema evolution is migration-based under [`repository/mysql/migrations`](repository/mysql/migrations), using `sql-migrate`. This provides repeatable setup and makes schema history explicit instead of coupling schema creation to application startup.

The main process starts the HTTP server and scheduler concurrently, listens for interrupts, shuts down HTTP with a timeout, signals the scheduler, and waits for it to finish. This is a reasonable foundation for graceful termination, especially when deployed under a process supervisor.

## Design choices and benefits

### Layered modular monolith

The code keeps features in one deployable application while maintaining boundaries between transport, use cases, persistence, and shared concerns. This reduces operational complexity compared with starting every feature as a separate service, while retaining clear extraction points for future scaling.

### MySQL for durable relational data

Users, roles, permissions, access controls, and other durable relational concepts belong in MySQL. The migration history and dedicated repositories make relational consistency and long-term querying possible without leaking SQL into services.

### Redis for ephemeral and high-churn state

Presence and matchmaking are time-sensitive, frequently updated, and naturally represented as short-lived/cache-like state. Redis gives these operations low latency and native expiry support, while keeping the durable user and authorization model in MySQL.

### Explicit gRPC contract for presence

The protobuf contract gives presence a typed, language-neutral API and a controlled process boundary. Keeping conversion in the transport and adapter layers prevents generated message types from spreading through business code.

### Middleware-based security and activity tracking

JWT parsing, authorization checks, and presence refresh are cross-cutting policies. Implementing them as middleware avoids duplicating these rules in every handler and makes route policy visible in route construction.

### Constructor-based dependency wiring

[`setupServices`](main.go) is a composition root: concrete MySQL, Redis, and gRPC implementations are selected in one place and injected into services. The benefit is lower coupling and a straightforward path to unit testing with fakes once test coverage is added.

### Separate DTOs, validators, and entities

The separation prevents external payload shape, validation concerns, and domain state from collapsing into one model. It also allows HTTP and gRPC to evolve independently and keeps input validation explicit at the boundary.

## Current constraints and recommended next steps

These are observations about the current codebase, not reasons to discard its structure:

- The repository currently has no test files. Add unit tests around authentication, authorization, matching policy, presence expiry behavior, repository edge cases, and handler status mapping. Add integration tests for MySQL/Redis-backed flows.
- The presence client is dialed to `:8086` with insecure transport in [`main.go`](main.go), and the gRPC server has no visible authentication, TLS, health check, or graceful stop. Production deployment should make the endpoint configurable and add service-to-service security and lifecycle handling.
- The main HTTP server uses `log.Fatal` inside `Serve`, which exits the process from the serving goroutine. Returning the listen error to `main` would make startup and shutdown failures composable and testable.
- The shutdown path combines a context timeout, a channel signal, sleeps, and a wait group. A single coordinated context and explicit server stop paths would make termination behavior easier to reason about.
- Scheduler errors are logged but not surfaced through metrics or health signals. Instrument job duration, failures, queue depth, and match outcomes before relying on the scheduler for production operations.
- Configuration loading logs a missing YAML file as a warning and ignores `.env` loading errors. Decide which configuration is mandatory in each deployment mode and fail fast for missing secrets or unusable infrastructure settings.
- Redis and MySQL connection health, retry policy, and request-level timeouts should be made explicit as traffic and failure scenarios become better understood.
- The generated protobuf output and source `.proto` files should be kept reproducible in CI, with a documented generator version and a check that generated files match their sources.
- The repository contains a matching protobuf definition, but the currently visible transport boundary is presence. Document or complete the matching event/RPC path when that contract becomes active.

## Summary

The codebase chooses a pragmatic middle ground: modular boundaries and explicit interfaces without the operational cost of a fully distributed system. MySQL provides durable relational storage, Redis handles ephemeral game state, Echo exposes the HTTP API, and gRPC isolates presence behind a typed contract. The resulting design is easy to run locally, straightforward to extend by feature, and positioned for selective extraction later. The highest-value next investment is executable confidence: tests, observability, and production-grade lifecycle/security around the existing boundaries.