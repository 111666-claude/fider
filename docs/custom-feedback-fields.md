# Feedback Custom Fields (tag-scoped)

Fider can collect a small, tenant-scoped set of extra fields on posts. The
feature is deliberately limited: up to **25 fields per tenant**, each bound to
**1–10 tags**, with four value types (`text`, `number`, `version`, `boolean`).

The driving use case: the **Bug** tag requires a `version` field (a semantic
version such as `1.4.2`), while ordinary **Idea** posts need no extra field.

All entry points — post creation, post editing and field management — share
the same validation core (`app/pkg/customfield` +
`actions.validatePostCustomFields`), so the rules cannot diverge between APIs.

## Data model

| Table | Purpose |
|---|---|
| `custom_fields` | Field configuration: stable `key` (unique per tenant), display `name`, `field_type`, `is_required`, `is_admin_only`, `is_active` (offline flag), `sort_order`, optimistic-lock `revision` |
| `custom_field_tags` | Many-to-many binding between a field and tags |
| `post_custom_field_values` | One value per post/field (`UNIQUE(post_id, custom_field_id)`). Values are never deleted when a field is taken offline; the field row is retained with `is_active = false` |

Migration: `migrations/202612080900_add_custom_fields.sql` (up-only).

## Authentication & authorization

- Public read endpoints behave like `/api/v1/tags`: anonymous callers may read
  active, non-admin-only configuration and post values.
- Post create/edit (`/api/v1/posts`) require an authenticated user, exactly like
  the existing endpoints.
- Field management (`/api/v1/admin/custom-fields/...`) requires the
  **Administrator** role via the `adminApi` route group.
- `adminOnly` fields and their values are stripped from every response for
  non-staff viewers (visitors and anonymous users). Collaborators and
  administrators see them. This filtering happens in the read store, so it
  applies to `GET /posts/:number`, `GET /posts` search and the config endpoint.

## Management API (administrators)

All write requests accept `Content-Type: application/json` (required by the
global CSRF middleware for cookie-authenticated clients; API-key Bearer
requests are also accepted).

### List fields

`GET /api/v1/admin/custom-fields` → `200` `CustomField[]` (includes inactive and
admin-only fields; each field includes `tags: string[]` slugs and `tagIds`).

### Create field

`POST /api/v1/admin/custom-fields`

```json
{
  "key": "version",
  "name": "Affected Version",
  "type": "version",
  "required": true,
  "adminOnly": false,
  "sortOrder": 1,
  "tags": ["bug"]
}
```

- `key`: `^[a-z][a-z0-9_]{0,63}$`, unique per tenant, immutable after creation
  (it is the stable contract used in post payloads).
- `type`: one of `text | number | version | boolean`.
- `tags`: at least one existing public/private tag slug; unknown slugs → 400.
- Duplicate key or exceeding the 25-field limit → 400 with field errors.

Response `200` with the created `CustomField` (`revision: 1`).

### Update field (optimistic concurrency)

`PUT /api/v1/admin/custom-fields/:id`

Same body as create; optionally include `"revision": <last seen revision>`.
When supplied, the update is conditional (`WHERE revision = $expected`) and
bumps `revision` by one. A stale revision returns:

- `409 Conflict` with `{"errors":[{"field":"revision","message":"..."}],"current": <CustomField>,"revision": <current>}`.

Omitting `revision` performs an unconditional update (last write wins).

### Preview affected posts before taking a field offline

`GET /api/v1/admin/custom-fields/:id/affected-posts`

```json
{ "fieldId": 1, "total": 2, "posts": [
  { "postId": 1, "number": 1, "title": "...", "slug": "...", "value": "1.4.3",
    "authorName": "Jon Snow", "createdAt": "...", "updatedAt": "..." }
]}
```

### Take a field offline / bring it back

- `DELETE /api/v1/admin/custom-fields/:id` → sets `isActive = false`
  (**deactivation, not deletion**; stored values and the configuration are kept).
  Send a JSON body or an `Authorization: Bearer <api-key>` header so the CSRF
  middleware allows the request.
- `POST /api/v1/admin/custom-fields/:id/activate` → sets `isActive = true`.

## Public configuration API

`GET /api/v1/custom-fields` → all active, non-admin-only fields.

`GET /api/v1/custom-fields?tags=bug` (comma-separated slugs) → active fields
bound to any of the given tags. Staff callers additionally receive
`adminOnly` fields.

The post form uses this to render the fields applicable to the currently
selected tags.

## Post create / edit payload

Both `POST /api/v1/posts` and `PUT /api/v1/posts/:number` accept an optional
`customFields` value in either shape:

```json
{ "customFields": { "version": "1.4.2", "count": 3, "flag": true } }
```

or the array form

```json
{ "customFields": [ { "key": "version", "value": "1.4.2" } ] }
```

`custom_fields` (snake_case) is accepted as an alias. Non-string scalars are
coerced to their canonical string form before type validation.

### Validation rules

For a post, the applicable fields are the **active** fields whose tag bindings
intersect the post's selected tags (create: the `tags` slugs in the request;
edit: the post's current tags). For each applicable field visible to the caller:

- `required` and an empty value →
  `400 {"errors":[{"field":"customFields.<key>","message":"<Name> is required ..."}]}`.
- Type mismatch → same shape with a type-specific message:
  - `number`: parseable as a floating-point number;
  - `version`: `^[vV]?\d+\.\d+\.\d+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+...)?$`
    (SemVer core with optional leading `v`, prerelease/build suffixes).
    Examples accepted: `1.2.3`, `v2.0.0`, `1.4.2-rc.1`; rejected:
    `not-a-version`, `1.2`, `latest`.
  - `boolean`: `true/false/1/0/yes/no` (case-insensitive).
  - `text`: up to 1000 characters.

Entries for unknown/inactive/non-applicable fields, or admin-only fields sent
by non-staff callers, are ignored (never persisted, never disclosed). On edit,
fields omitted from the payload keep their stored values; requiredness is
evaluated against the merged existing values. Only supplied applicable values
are upserted, so a member edit cannot wipe an admin-only value.

Validation reads the field rows with `SELECT ... FOR UPDATE` inside the
request transaction, serializing submissions against concurrent configuration
updates.

## Post representation

`GET /api/v1/posts/:number` and `GET /api/v1/posts` return each post with an
additional `customFields` array (omitted when empty):

```json
"customFields": [
  { "fieldId": 1, "key": "version", "name": "Affected Version", "type": "version",
    "required": true, "adminOnly": false, "isActive": false, "revision": 3,
    "value": "1.4.3", "updatedAt": "..." }
]
```

After a field is taken offline, historical values remain visible with
`isActive: false` (for fields the viewer is allowed to see). Admin-only entries
are excluded for non-staff viewers at every read path.

## Verification

- Unit tests: `app/pkg/customfield/customfield_test.go`.
- DB integration tests (real PostgreSQL):
  `app/services/sqlstore/postgres/custom_field_test.go`
  (`TestCustomField_TagScopedValidationAndVisibility`,
  `TestCustomField_ConcurrentConfigCAS`).
- Handler tests (mock bus): `app/handlers/apiv1/customfield_test.go`.
- Live end-to-end scenario (Bug/Idea tags, illegal version, visibility, edit
  parity, offline preview/history, and a concurrent config change + CAS race):
  `artifacts/custom-fields-verification/verify_e2e.py` with the captured report
  `artifacts/custom-fields-verification/report.md` / `report.json`.
