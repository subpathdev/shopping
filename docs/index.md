# Shopping list

A shopping list service: the list in SQLite, a spec-first HTTP API, an offline-first web app for the shop and MCP tools, so people and assistants use the same list. A household owns its items and categories; accounts are its members.

| Page | What it answers |
| :--- | :--- |
| [Architecture](architecture.md) | Layers and offline sync |
| [Running it](operations.md) | Configuration, login, state, tests |

The domain rules, households, the web app and the MCP tools are described in the [README](https://github.com/subpathdev/shopping/blob/main/README.md); the contracts are [`api/openapi.yaml`](https://github.com/subpathdev/shopping/blob/main/api/openapi.yaml) and [`api/mcp-tools.json`](https://github.com/subpathdev/shopping/blob/main/api/mcp-tools.json).
