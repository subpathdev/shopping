# Architecture

```mermaid
flowchart LR
    pwa["Web app (PWA)"] -->|"HTTP :8080"| httpapi["internal/httpapi"]
    agent["Assistant"] -->|"MCP :8081"| mcp["internal/mcpserver"]
    pwa -.-> webapp["internal/webapp<br/>embedded static files"]
    httpapi --> domain["internal/shopping<br/>rules and use cases"]
    mcp --> domain
    auth["internal/auth<br/>OIDC, sessions, MCP identity"] --- httpapi
    auth --- mcp
    domain -->|ports| sqlite["internal/sqlite"] --> db[("shopping.db")]
```

## Offline sync

The web app applies a change to its local copy at once and queues it. Each queued operation has an ID, and `POST /api/v1/sync` applies an ID at most once, so a lost answer is harmless: the app sends the whole queue again.

```mermaid
sequenceDiagram
    participant A as Web app
    participant S as Service
    A->>A: apply locally, queue with ID
    A->>S: POST /api/v1/sync (queue)
    S-->>A: result per operation and the list
    A->>A: replace copy, lay unsent queue on top
```
