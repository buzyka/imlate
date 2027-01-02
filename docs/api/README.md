[Docs](../README.md) / API Reference

# API Reference

imlate exposes three API groups with different authentication requirements. The interactive Swagger UI is available at `/swagger/index.html` when the application is running.

## API Groups

### Public Endpoints

No authentication required.

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/ping` | Health check, returns `{"message":"pong"}` |
| `GET` | `/` | Reader terminal UI (HTML) |
| `GET` | `/swagger/*any` | Swagger UI |
| `GET` | `/admin` | Admin SPA |
| `GET` | `/admin/*` | Pages of the admin SPA (for example `/admin/reports`): every path without its own route returns `index.html`, so a reload or a bookmark works. A missing file under `/admin/assets/` is `404` |
| `GET` | `/search/:id` | Look up a visitor by key |
| `GET` | `/firelist/:grade` | Evacuation roster for one class (HTML); `:grade` is a year group number or `staff`. Returns data only while a fire alarm is active, otherwise `403` with a notice — see `/admin-api/fire-alarm` |
| `POST` | `/login` | Admin JWT authentication |
| `POST` | `/refresh` | Refresh JWT token |
| `POST` | `/logout` | Revoke a refresh token (end the session) |
| `POST` | `/change-time` | Override current time (development only) |
| `POST` | `/register-terminal` | Register a new terminal device |

### Terminal-Authenticated Endpoints

Require `Terminal-Name` header and `Authorization: Bearer <token>`.

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/track` | Record a visit by visitor ID and key |
| `POST` | `/find-and-track` | Look up visitor by key and record a visit |

### Admin API (JWT-Protected)

All under `/admin-api/*`. Require a valid JWT token with `admin` role.

**System**

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/dashboard` | Dashboard greeting |
| `GET` | `/admin-api/version` | Application version |
| `GET` | `/admin-api/current-user` | Currently authenticated user |

**User Management**

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/users` | List all users |
| `GET` | `/admin-api/users/:id` | Get user by ID |
| `POST` | `/admin-api/users` | Create a new user |
| `PUT` | `/admin-api/users/:id` | Update a user. 409 when you deactivate yourself, change your own role or leave no active admin |
| `PUT` | `/admin-api/users/:id/password` | Update user password |
| `DELETE` | `/admin-api/users/:id` | Delete a user (soft delete). 409 when you delete yourself or the last active admin |

**Visitor Management**

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/visitors` | List all visitors |
| `GET` | `/admin-api/visitors/form-groups` | List form groups in use with visitor counts (optional `?grade=N`), for autocomplete |
| `GET` | `/admin-api/visitors/:id` | Get visitor by ID |
| `GET` | `/admin-api/visitors/:id/tracks` | Tracks of a visitor on one day (optional `?date=YYYY-MM-DD`, today by default) |
| `POST` | `/admin-api/visitors` | Create a new visitor |
| `PUT` | `/admin-api/visitors/:id` | Update a visitor |
| `POST` | `/admin-api/visitors/:id/image` | Upload visitor photo |
| `POST` | `/admin-api/visitors/:id/key` | Add a key to a visitor |
| `DELETE` | `/admin-api/visitors/:id/key/:key` | Remove a key from a visitor |
| `DELETE` | `/admin-api/visitors/:id` | Delete a visitor (soft delete) |

Tracks of a visitor:

- The tracks are ordered by time, oldest first. `created_at` is in UTC.
- `source.type` is `terminal` for a scan at a terminal and `manual` for everything else. A `manual` source also has
  the `reason`, `null` when none was given.
- `source.name` is the terminal or the admin, also after that user was deleted. It is `null` when unknown, for
  example for scans made before terminals had accounts.
- The default date is today in `APP_LOCAL_TIMEZONE`, but the day itself runs from 00:00 to 24:00 UTC, like in the
  visits report. A scan just after local midnight can therefore belong to the previous day.
- The number of tracks equals `visits_count` of the visits report, which can be a few seconds behind.
- A deleted or unknown visitor returns 404.

**Theme Management**

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/theme` | Get current tracking-page theme and animation settings |
| `POST` | `/admin-api/theme/assets/:slot` | Upload a custom asset for a theme slot |
| `DELETE` | `/admin-api/theme/assets/:slot` | Reset a theme slot to its default asset |
| `PUT` | `/admin-api/theme/settings` | Update welcome/goodbye animation durations |

**Settings**

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/settings/attendance` | Attendance settings: `{"late_after": "09:00"}` (`09:00` until a value is saved) |
| `PUT` | `/admin-api/settings/attendance` | Save attendance settings; `late_after` must be `HH:MM`, `00:00`-`23:59` |

`late_after` is one school-wide threshold for students and staff. The first sign-in of the day is late
when its time is strictly after the threshold; signing in exactly at `09:00:00` is not late. The
threshold is in the application timezone (`APP_LOCAL_TIMEZONE`). Sign-in times are stored in UTC, so
the threshold is converted to UTC separately for each day, which takes daylight saving time into account.

**Reports and Tracking**

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/reports/visits` | Paginated attendance report with filters (deprecated, use `POST`) |
| `POST` | `/admin-api/reports/visits` | Paginated attendance report with multi-value filters, surname search, sorting and `status_counts` totals that ignore the `sign_status` filter |
| `POST` | `/admin-api/reports/attendance` | Attendance matrix: one row per visitor, one cell per school day, plus totals |
| `POST` | `/admin-api/reports/visits/export` | All rows of the visits report as a CSV file |
| `POST` | `/admin-api/reports/attendance/export` | The attendance matrix of all matching visitors as a CSV file |
| `POST` | `/admin-api/reports/erp-sync-errors` | Scans that were saved but not (fully) sent to iSAMS, with filters, sorting and `error_type_counts` |
| `POST` | `/admin-api/track/visit` | Manual sign-in/out on behalf of a visitor |

Sending scans to iSAMS (`erp_sync` in the responses of `/admin-api/track/visit` and `/find-and-track`):

- Once the scan is saved the response is always 200. **Do not repeat such a request:** it would record a second scan and
  turn a sign-in into a sign-out.
- `status` is `ok`, `failed` or `skipped`. It is `skipped` for staff, for visitors without an iSAMS ID and when the
  integration is off.
- `failed` comes with `error_type`, a `message` for the user and the `log_id` of the entry in the error log. `log_id` is
  missing when the entry could not be saved. The technical details are only in the log.

| `error_type` | Meaning |
|---|---|
| `client_init` | No access token, for example because of wrong credentials |
| `connection` | Network error, timeout (10 seconds per request) or 5xx on any step before the lessons |
| `periods_unavailable` | No division of the student returned its registration periods |
| `status_unavailable` | The current registration could not be read, so nothing was sent |
| `no_registration_period` | There is no main registration period today: weekend, holidays or no timetable |
| `student_schedule_not_found` | The student has no iSAMS division or no main period |
| `rejected` | iSAMS answered the main registration with 4xx |
| `partial` | The main registration was sent, but some lessons were not, or one of the divisions could not be read. `message` lists the periods and divisions |
| `internal` | Everything else, for example the default absence code is not loaded |

Error log rules:

- `from` and `to` are days in `APP_LOCAL_TIMEZONE`, both inclusive, max 92 days. Times are returned in the same timezone.
- `visitor` is `null` for a deleted visitor, `visitor_id` stays. Deleted visitors are not found by surname.
- `error_type_counts` ignores the `error_type` filter, `total` does not.
- `erp_response` is what iSAMS answered, cut to 16 KB. Entries are never deleted automatically.

Visits report times (UTC, `null` without scans):

- `signed_in` is the first scan of the day, `last_scan_at` is the last one.
- `signed_out` always equals `last_scan_at`, even while the visitor is still inside. Use `sign_status` to tell
  whether the visitor has left.

Visits report order by `sign_status`, also in the CSV export:

- `asc` lists the people in the building first: `signed_in`, `signed_out`, `not_signed`. `desc` is the reverse.
- Within a status the rows are always sorted by surname, then by name, A to Z. Visitors without a surname come first.
- The status belongs to a day, so in a range of several days one person can be in several status groups. Use a
  single day to see who is in the building.

Attendance matrix rules:

- School days are the weekdays of the range (max 45 days) up to and including today. There is no
  holiday calendar, so holidays count as absences.
- Cell states: `completed`, `late` (first sign-in after `late_after`), `signed_in` (today only: on time and
  still inside) and `absent`. An `absent` cell has only `date` and `state`.
- `hours` is the time from the first to the last scan, `clear_hours` excludes the breaks. Both are `null`
  for a visitor who is still inside today; `hours` is also `null` after a single scan.
- Days before the visitor was created are left out. Visitors created before this column existed have no
  creation date and get all days.
- Visitors created after the last school day of the range are not listed and not counted in `total`.
- `per_day` and `summary` cover all visitors matching the filters, not only the current page.

CSV export rules:

- The body is the same as for the report itself, without `page`, `limit` and `fields`. The range is limited to
  45 days for both reports. Validation errors are returned as JSON.
- The file is UTF-8 with BOM, comma-separated, with English headers. Its name contains the first day of the
  range: `fire-report-2026-12-23.csv`, `attendance-report-2026-08-31.csv`.
- Visits columns: `#`, `Name`, `Surname`, `Form group`, `Last activity`, `Student` (`Yes` or `No`),
  `Status`. `Last activity` is the last scan (`YYYY-MM-DD HH:MM`, application timezone), or only the day when
  there were no scans.
- Attendance columns: `#`, `Surname & First Name`, one per school day (`YYYY-MM-DD`), `Total hours`. A day holds
  the hours, or `Completed`, `Late`, `Signed in` or `Absent` when there are no hours. It is empty before the
  visitor was created. A late day that has hours shows only the hours.
- Names, surnames and form groups that start with `=`, `+`, `-`, `@`, a tab or a line break get a leading `'`,
  so that spreadsheets do not run them as formulas.
- Every export is logged with the admin's username, the filters and the number of rows.

**Fire Alarm**

The switch that opens and closes the public `/firelist/:grade` pages. State is held in memory
only, so a restart leaves the alarm off.

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/admin-api/fire-alarm` | Current alarm status, start time, duration and remaining time |
| `POST` | `/admin-api/fire-alarm` | Switch the alarm on for `default_duration` seconds (max 24h), or off |

## Authentication

### Admin JWT Auth

Used for all `/admin-api/*` endpoints.

**Login:**

```bash
curl -X POST http://localhost:8080/login \
  -H "Content-Type: application/json" \
  -d '{"username": "admin", "password": "your-password"}'
```

**Response:**

```json
{
  "access_token": "eyJhbG...",
  "expires_in": 1800,
  "refresh_token": "xHqQUuaBa0kW-IEfSd67Jwexea-7FNit8oPdjeiuyzo=",
  "token_type": "Bearer"
}
```

**Using the token:**

```bash
curl http://localhost:8080/admin-api/dashboard \
  -H "Authorization: Bearer eyJhbG..."
```

Token lookup order:
1. `Authorization: Bearer <token>` header
2. `token` query parameter
3. `jwt` cookie

**Session lifetime:**

- The access token expires after `AUTH_ACCESS_TOKEN_TTL` (default 30 minutes); `expires_in` is in seconds.
- The refresh token is valid for `AUTH_REFRESH_TOKEN_TTL` (default 14 days). `POST /refresh` with
  `{"refresh_token": "..."}` (JSON or form) returns a new token pair and revokes the old refresh token,
  so an active session never expires and an idle one ends after the TTL.
- Refresh tokens are stored in the `auth_refresh_tokens` table (SHA-256 hash only) and survive restarts.
- `POST /logout` with `{"refresh_token": "..."}` revokes the token. All sessions of a user are revoked on
  password change, deactivation, role change, deletion and terminal credential re-issue.
- A deactivated user is rejected on the next request, even with a non-expired access token.

### Terminal Auth

Used for `/track` and `/find-and-track` endpoints, called by physical terminal devices.

Requires two headers:
- `Terminal-Name` -- username of a user with `terminal` role
- `Authorization: Bearer <token>` -- the terminal user's password (validated via bcrypt)

```bash
curl -X POST http://localhost:8080/find-and-track \
  -H "Terminal-Name: terminal" \
  -H "Authorization: Bearer terminal-password" \
  -H "Content-Type: application/json" \
  -d '{"visit_key": "ABC123", "signed_in": true}'
```

The terminal's `admin_id` (UUID) is stored with each track record for audit purposes.

## Swagger Documentation

The API is documented with [swaggo/swag](https://github.com/swaggo/swag) annotations on handler functions. The generated spec is served at runtime and also available as static files.

### Regenerating Swagger

After modifying handler annotations:

```bash
make swag
```

This runs:

```bash
swag init -g cmd/app/main.go -o docs --parseDependency --parseInternal
```

Generated files:
- `docs/docs.go` -- embedded spec for runtime
- `docs/swagger.json` -- OpenAPI 2.0 (JSON)
- `docs/swagger.yaml` -- OpenAPI 2.0 (YAML)

### Adding Swagger Annotations

Template for a new handler:

```go
// HandlerName godoc
// @Summary      Short description
// @Description  Longer description of what this endpoint does.
// @Tags         tag-name
// @Accept       json
// @Produce      json
// @Param        request  body      RequestType   true  "Request body"
// @Param        id       path      int           true  "Resource ID"
// @Param        filter   query     string        false "Optional filter"
// @Success      200      {object}  ResponseType
// @Failure      400      {object}  ErrorResponse
// @Failure      401      {object}  ErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/resource [post]
```

## Error Response Format

All error responses follow a consistent JSON structure:

```json
{
  "error": "human-readable error message"
}
```

Authentication errors use a slightly different format:

```json
{
  "code": 401,
  "message": "incorrect Username or Password"
}
```

## Static Files

| Path | Serves |
|------|--------|
| `/assets/*` | Website static assets (CSS, JS, images) |
| `/storage/*` | Uploaded files (visitor photos, student images) |
| `/admin/assets/*` | Admin SPA assets |

Back to [Docs Index](../README.md)
