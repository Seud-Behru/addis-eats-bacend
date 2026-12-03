# Addis Eats API

Food-delivery API for Addis Ababa. Version **v1**, JSON over HTTP, money in **santim** (integers).

## Design decisions
- **Versioning:** URL path (`/v1/...`) from the first release. `/health` is unversioned.
- **Stateless:** no client state is held in process memory; state lives in the store.
- **Caching:** `GET /v1/dishes` and `GET /v1/dishes/{id}` send `Cache-Control: public, max-age=60` and an `ETag`; send `If-None-Match` to get `304`. Orders are `no-store`.
- **Pagination:** offset (`page` + `limit`). Chosen because the menu is small and stable and a dashboard needs page numbers.
- **Envelope:** success `{ "data": ..., "meta": ... }`; error `{ "error": "message" }`.

## Endpoints

### GET /health
Liveness probe. `200` -> `ok`.

### GET /v1/dishes
List dishes (a collection, never unbounded).

| Param   | Type | Default | Max / Allowed |
|---------|------|---------|---------------|
| fasting | bool | absent  | true / false  |
| sort    | enum | name    | name, -name, price, -price |
| page    | int  | 1       | min 1         |
| limit   | int  | 20      | 100 (larger values are clamped to 100) |

- `200` -> `{ data: [Dish], meta: { page, limit, total, pages } }`
- `304` -> `If-None-Match` matched; empty body
- `400` -> `page`/`limit` not a positive number, unknown `sort`, `fasting` not a bool

### GET /v1/dishes/{id}
- `200` -> `{ data: Dish }` (with `ETag`)
- `304` -> `If-None-Match` matched
- `404` -> no such dish, or malformed id

### POST /v1/orders
Body: `{ "area": string, "phone": string, "dish_ids": [string] }`
- `201` -> `{ data: Order }`, header `Location: /v1/orders/{id}`
- `400` -> body is not valid JSON, has unknown fields, or is over 1 MB; unknown dish id; area not served; empty `dish_ids`

### GET /v1/orders/{id}
- `200` -> `{ data: Order }` (`Cache-Control: no-store`)
- `404` -> no such order, or malformed id

### PATCH /v1/orders/{id}
Body: `{ "status": "placed|accepted|cooking|on_the_way|delivered" }` — only `status` is accepted.
- `200` -> `{ data: Order }`
- `400` -> bad JSON, unknown field, `status` missing or not a valid status
- `404` -> no such order
- `409` -> transition not allowed (status may only move one step forward)