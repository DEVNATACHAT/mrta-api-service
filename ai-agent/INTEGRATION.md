# Frontend integration

Base URL: `http://localhost:8787`

## Create a conversation

`POST /v1/ai/sessions`

```json
{"title":"แชตใหม่"}
```

Returns `201` with `{ "id", "title", "model" }`. Keep `id` for subsequent messages.

## Send a message

`POST /v1/ai/sessions/{sessionId}/messages`

Headers: `Content-Type: application/json`, `Accept: text/event-stream`, and optional demo header `X-Demo-Role: viewer|analyst|admin`.

Body:

```json
{"content":"เดือนตุลาคม 2569 สายสีม่วงมีผู้โดยสารเฉลี่ยวันละเท่าไร"}
```

The response uses SSE events:

- `meta`: message id and model
- `status`: progress text while the agent calls tools
- `sources`: table or document names used
- `token`: answer text chunks; append each `text` value to the current answer
- `done`: token usage and latency
- `error`: problem details if processing fails

Use `fetch()` with `ReadableStream` for POST SSE. The sample implementation was in `chat.html`; the API does not depend on it.

## Quota

`GET /v1/ai/quota` returns demo counters. Sessions and counters are in memory and reset when the server restarts.

## Local development notes

CORS allows `http://localhost:5173` for the Vite frontend. The role header is only for local demo testing and is not authentication. The backend API key stays in `ai-demo/.env`; do not put it in frontend code or a ZIP.
