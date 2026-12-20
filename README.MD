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

### POST /v1/dishes
Requires `Authorization: Bearer <access_token>` (role: `restaurant`).
Body: `{ "name": string, "price_santim": int, "is_fasting": bool, "note": string? }`
- `restaurant_id` is taken from the token, never the request body.
- `price_santim`: > 0, <= 500000 (5,000.00 ETB), multiple of 25.
- `201` -> `{ data: Dish }`, header `Location: /v1/dishes/{id}`
- `400` -> malformed JSON or unknown field
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `403` -> caller is not a `restaurant`
- `422` -> `{ error: { message, fields } }`

### PATCH /v1/dishes/{id}
Requires `Authorization: Bearer <access_token>` (role: `restaurant`).
Body: pointer fields (`name?`, `price_santim?`, `is_fasting?`, `note?`); at least one field must be provided.
- `200` -> `{ data: Dish }`
- `400` -> malformed JSON or unknown field
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `403` -> caller is not a `restaurant`
- `404` -> no such dish, or dish belongs to another restaurant
- `422` -> `{ error: { message, fields } }`

### POST /v1/dishes/{id}/image
Requires `Authorization: Bearer <access_token>` (role: `restaurant`, owning restaurant only).
Body: `multipart/form-data` with field `file`.
- Accepted formats (determined by magic-byte sniffing, never filename): `image/jpeg`, `image/png`, `image/webp`.
- Limits: max **5 MiB** (`5 << 20`), max **4096×4096** pixels (**16 MP** cap).
- Storage keys are server-generated (`crypto/rand` + sniffed extension) inside `UPLOAD_DIR` (default `./uploads`) via atomic `CreateTemp` + `Rename`. Replacing an image deletes the previous file.
- `200` -> `{ data: Dish }` with `image_url: "/v1/dishes/{id}/image"` (never exposes raw key or filesystem path)
- `400` -> missing or malformed multipart upload
- `401` -> missing, invalid or expired access token
- `403` -> caller is not a `restaurant`
- `404` -> no such dish, or dish belongs to another restaurant
- `413` -> file exceeds 5 MiB
- `415` -> disallowed media type (e.g., SVG or script)
- `422` -> invalid or oversize image dimensions

### GET /v1/dishes/{id}/image
Public. Serves the dish's uploaded image by dish ID with stored `Content-Type`, `X-Content-Type-Options: nosniff`, and `Cache-Control: public, max-age=86400`.
- `200` -> raw image bytes
- `404` -> no such dish or dish has no image

### GET /v1/orders
Requires `Authorization: Bearer <access_token>` (any role).
Query: `status` (optional), `page` (default 1), `limit` (default 20, max 100).
- Scoped by the token's role (`customer`: own orders; `restaurant`: orders containing its dishes; `courier`: assigned orders). Query parameters such as `?user_id=` have no effect.
- `200` -> `{ data: [Order], meta: { page, limit, total, pages } }`
- `400` -> unusable `page`, `limit`, or `status`
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `403` -> unknown role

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
Requires `Authorization: Bearer <access_token>` (role: `customer`).
Body: `{ "area": string, "dish_ids": [string] }`
- Order `user_id` and `phone` come from the authenticated user's account, never the request body.
- `area` must be a served area (Bole, Kazanchis, Piassa, Megenagna). Surrounding spaces are trimmed.
- `dish_ids`: 1 to 50 entries, no duplicates.

- `201` -> `{ data: Order }`, header `Location: /v1/orders/{id}`
- `400` -> body is not valid JSON, has unknown fields, or is over 1 MB
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `403` -> caller is not a `customer`
- `422` -> `{ error: { message, fields: { area?, dish_ids? } } }` — every failing field at once; includes unknown dish ids and unserved areas

### PATCH /v1/orders/{id}
Requires `Authorization: Bearer <access_token>`.
- `200` -> `{ data: Order }`
- `400` -> bad JSON or unknown field
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `403` -> caller may view the order but cannot perform this status transition (customers may only `cancelled`; restaurants `accepted`, `cooking`, `cancelled`; couriers `on_the_way`, `delivered`)
- `404` -> no such order, or caller does not have access to this order
- `409` -> transition not allowed by the order state machine
- `422` -> `status` missing or not one of the valid values (`placed`, `accepted`, `cooking`, `on_the_way`, `delivered`, `cancelled`)

### GET /v1/orders/{id}
Requires `Authorization: Bearer <access_token>`.
- `200` -> `{ data: Order }` (`Cache-Control: no-store`)
- `401` -> missing, invalid or expired access token (`WWW-Authenticate: Bearer`)
- `404` -> no such order, malformed id, or caller does not have access to this order
## Authentication
- **Flow:** `POST /v1/auth/login` (phone + password) returns an access token (JWT, HS256, **15 minutes**) and an opaque refresh token (**7 days**, single use, stored hashed). Send the access token as `Authorization: Bearer <token>`. When it expires, `POST /v1/auth/refresh` returns a new pair and destroys the old refresh token.
- **Protected:** `POST /v1/dishes`, `PATCH /v1/dishes/{id}`, `GET /v1/orders`, `POST /v1/orders`, `GET /v1/orders/{id}`, and `PATCH /v1/orders/{id}`. Public routes: `GET /health`, `POST /v1/auth/login`, `POST /v1/auth/refresh`, `GET /v1/dishes`, `GET /v1/dishes/{id}`.
- **Orders** are placed for the logged-in user. `POST /v1/orders` no longer accepts `phone`; the order's phone comes from the account.
- **Failures:** every bad or missing access token gets the same `401`. An unknown phone and a wrong password get the same `401`, body and timing.
- **Where a client keeps the tokens (trade-off):** access token in memory, refresh token in `localStorage` (the common compromise). An XSS on the frontend would expose the refresh token and so give ongoing access until it rotates or expires; we accept that and limit it with a 15-minute access token and single-use rotation.
- **Revocation & stale-role window:** logging out will delete the refresh token. An already-issued access token stays valid for up to 15 minutes; similarly, a role revoked or changed mid-token stays honoured until the 15-minute access token expires. That is the cost of stateless tokens.
- **Demo users (development only, seeded at startup; no registration yet):** Almaz (customer) `0911223344` / `almaz-password-1`, Dawit (courier) `0712345678` / `dawit-password-1`, Kategna (restaurant) `0922334455` / `kategna-password-1`.
- **Config:** `JWT_SECRET` (required, at least 32 characters).

## Authorisation & Permission Matrix

| Endpoint | Unauthenticated | Customer | Courier | Restaurant |
|---|---|---|---|---|
| `GET /health` | 200 | 200 | 200 | 200 |
| `POST /v1/auth/login` | 200 | 200 | 200 | 200 |
| `POST /v1/auth/refresh` | 200 | 200 | 200 | 200 |
| `GET /v1/dishes` | 200 | 200 | 200 | 200 |
| `GET /v1/dishes/{id}` | 200 | 200 | 200 | 200 |
| `POST /v1/dishes` | 401 | 403 | 403 | 201 (own) |
| `PATCH /v1/dishes/{id}` | 401 | 403 | 403 | 200 (own) / 404 (other) |
| `GET /v1/orders` | 401 | 200 (own) | 200 (assigned) | 200 (for own dishes) |
| `POST /v1/orders` | 401 | 201 (own) | 403 | 403 |
| `GET /v1/orders/{id}` | 401 | 200 (own) / 404 (other) | 200 (assigned) / 404 (other) | 200 (own dishes) / 404 (other) |
| `PATCH /v1/orders/{id}` | 401 | 200 (`cancelled` on own) / 403 (other status) / 404 (other) | 200 (`on_the_way`/`delivered` on assigned) / 403 / 404 | 200 (`accepted`/`cooking`/`cancelled` on own dishes) / 403 / 404 |

- **404 for objects, 403 for routes:** A caller with the wrong role for a route gets `403 Forbidden`. A caller with the right role accessing an object they do not own (another user's order or another restaurant's dish) gets `404 Not Found` with the exact same body as a genuinely missing ID so attackers cannot probe whether an ID exists. If a caller *may* view an order but *may not* perform the requested status transition, the server returns `403 Forbidden` (and `409 Conflict` when the domain state machine forbids the transition).
- **Swagger UI exposure:** Generated OpenAPI docs (`docs/`) are kept in the repository for local development and tooling, and Swagger UI is not mounted on the production HTTP server so internal route schemas are not exposed unauthenticated.

## Security

### Audit Before & After (`addis-eats-api/scripts/audit.ps1`)

| Check | Before (`docs/security-before.txt`) | After (`docs/security-after.txt`) |
|---|---|---|
| 1. Brute-force login (200 attempts) | FAIL (`served=200, 429_limited=0`) | PASS (`served=3, 429_limited=197, Retry-After`) |
| 2. Global rate limit (35 burst) | FAIL (`429_count=0`) | PASS (`429_count=34, Retry-After`) |
| 3. Mass assignment `PATCH /v1/orders/{id}` (`total_santim`) | PASS (`400`, total unchanged) | PASS (`400`, total unchanged) |
| 4. Mass assignment `PATCH /v1/dishes/{id}` (`restaurant_id`) | PASS (`400`) | PASS (`400`) |
| 5. `MaxBytesReader` >1 MB `POST /v1/orders` | PASS (`400`) | PASS (`400`) |
| 6. Pagination limit clamp (`?limit=9999`) | PASS (`100`) | PASS (`100`) |
| 7. CORS exact-match unlisted origin | PASS (empty `Allow-Origin`) | PASS (empty `Allow-Origin`) |
| 8. Security headers (`nosniff`, `DENY`, `no-referrer`) | PASS | PASS |
| 9. No stack traces in error responses | PASS (`400`, no trace) | PASS (`400`, no trace) |

### Rate Limits
- **Global (`rateLimit`):** 5 requests/second, burst 20, keyed by authenticated `user_id` or `RemoteAddr` IP (`X-Forwarded-For` ignored), with background idle eviction every 1 minute (TTL 3 minutes).
- **Auth (`rateLimitAuth` on `POST /v1/auth/login` and `POST /v1/auth/refresh`):** 1 request per 12 seconds (5/minute), burst 5, returning `429` with `Retry-After`, `X-RateLimit-Limit`, and `X-RateLimit-Remaining`.

### Accepted Threats
- **Distributed credential stuffing:** A botnet rotating across many IPs can still probe up to 5 logins per IP until an edge WAF or account-level lockout is added.
- **In-memory limiter state:** Rate-limit buckets reset on server restart and are not shared across multiple API replicas until backed by Redis.
- **Shared NAT buckets:** Ignoring `X-Forwarded-For` prevents header spoofing, at the cost of users behind a shared NAT sharing one IP bucket when unauthenticated.

### File Upload Checklist (`TestEightEvilUploadsChecklist`)

| Case | Result |
|---|---|
| 1. Script named `.jpg` | `415 Unsupported Media Type` (refused) |
| 2. Traversal filename (`../../etc/passwd.sh`) | `415 Unsupported Media Type` (refused; key is also server-generated) |
| 3. SVG | `415 Unsupported Media Type` (refused) |
| 4. Decompression bomb (20,000×20,000 PNG) | `422 Unprocessable Entity` (refused) |
| 5. Oversize image (>5 MiB) | `413 Payload Too Large` (refused) |
| 6. Null byte in filename | `400 Bad Request` (refused by multipart parser & `LocalStore`) |
| 7. 400-character filename | `415 Unsupported Media Type` (refused; filename never touches disk) |
| 8. Valid photograph (JPEG) | `200 OK` (stored atomically, downloadable via `GET /v1/dishes/d1/image`) |