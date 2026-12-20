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

### POST /v1/auth/login
Body: `{ "phone": string, "password": string }`
- Phone is normalised first (`+251911223344` and `0911 22 33 44` become `0911223344`), then must match `0[79]` + 8 digits.
- `200` -> `{ data: { access_token, token_type: "Bearer", expires_in: 900, refresh_token, user: { id, role } } }` (`Cache-Control: no-store`)
- `400` -> malformed JSON
- `401` -> unknown phone or wrong password (identical status, body and timing)
- `422` -> `{ error: { message, fields: { phone?, password? } } }`

### POST /v1/auth/refresh
Body: `{ "refresh_token": string }`
- `200` -> `{ data: { access_token, token_type: "Bearer", expires_in: 900, refresh_token, user: { id, role } } }` (`Cache-Control: no-store`); old refresh token is destroyed (single use)
- `400` -> malformed JSON
- `401` -> unknown, expired or already-used refresh token
- `422` -> `refresh_token` missing

### POST /v1/orders
Requires `Authorization: Bearer <access_token>`.
Body: `{ "area": string, "dish_ids": [string] }`
- Order `user_id` and `phone` come from the authenticated user's account, never the request body.
- `area` must be a served area (Bole, Kazanchis, Piassa, Megenagna). Surrounding spaces are trimmed.
- `dish_ids`: 1 to 50 entries, no duplicates.

- `201` -> `{ data: Order }`, header `Location: /v1/orders/{id}`
- `400` -> body is not valid JSON, has unknown fields, or is over 1 MB
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `422` -> `{ error: { message, fields: { area?, dish_ids? } } }` — every failing field at once; includes unknown dish ids and unserved areas

### PATCH /v1/orders/{id}
Requires `Authorization: Bearer <access_token>`.
- `200` -> `{ data: Order }`
- `400` -> bad JSON or unknown field
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `404` -> no such order
- `409` -> transition not allowed
- `422` -> `status` missing or not one of the five valid values
### GET /v1/orders/{id}
- `200` -> `{ data: Order }` (`Cache-Control: no-store`)
- `404` -> no such order, or malformed id
## Authentication
- **Flow:** `POST /v1/auth/login` (phone + password) returns an access token (JWT, HS256, **15 minutes**) and an opaque refresh token (**7 days**, single use, stored hashed). Send the access token as `Authorization: Bearer <token>`. When it expires, `POST /v1/auth/refresh` returns a new pair and destroys the old refresh token.
- **Protected today:** `POST /v1/orders` and `PATCH /v1/orders/{id}`. Everything else is public until Day 62.
- **Orders** are placed for the logged-in user. `POST /v1/orders` no longer accepts `phone`; the order's phone comes from the account.
- **Failures:** every bad or missing access token gets the same `401`. An unknown phone and a wrong password get the same `401`, body and timing.
- **Where a client keeps the tokens (trade-off):** access token in memory, refresh token in `localStorage` (the common compromise). An XSS on the frontend would expose the refresh token and so give ongoing access until it rotates or expires; we accept that and limit it with a 15-minute access token and single-use rotation.
- **Revocation:** logging out will delete the refresh token. An already-issued access token stays valid for up to 15 minutes. That is the cost of stateless tokens.
- **Demo users (development only, seeded at startup; no registration yet):** Almaz (customer) `0911223344` / `almaz-password-1`, Dawit (courier) `0712345678` / `dawit-password-1`, Kategna (restaurant) `0922334455` / `kategna-password-1`.
- **Config:** `JWT_SECRET` (required, at least 32 characters).