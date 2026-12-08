-- Limited, tenant-scoped feedback custom fields.
--
-- A custom field is bound to one or more tags (custom_field_tags). When a post is
-- created or edited with one of those tags selected, the field is validated for
-- requiredness and value type. Values are stored per post in
-- post_custom_field_values and are retained even after the field is taken offline
-- (custom_fields.is_active = false); the field row is never hard-deleted by the
-- application so historical values keep their metadata.

CREATE TABLE custom_fields (
    id            SERIAL PRIMARY KEY,
    tenant_id     INTEGER NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    field_key     VARCHAR(64) NOT NULL,
    name          VARCHAR(100) NOT NULL,
    field_type    VARCHAR(20) NOT NULL CHECK (field_type IN ('text', 'number', 'version', 'boolean')),
    is_required   BOOLEAN NOT NULL DEFAULT FALSE,
    is_admin_only BOOLEAN NOT NULL DEFAULT FALSE,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order    INTEGER NOT NULL DEFAULT 0,
    -- Optimistic concurrency revision bumped on every configuration update.
    revision      BIGINT NOT NULL DEFAULT 1,
    created_by_id INTEGER REFERENCES users (id) ON DELETE SET NULL,
    updated_by_id INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT custom_fields_tenant_key_uidx UNIQUE (tenant_id, field_key)
);

CREATE INDEX idx_custom_fields_tenant_active
    ON custom_fields (tenant_id, is_active, sort_order, id);

CREATE TABLE custom_field_tags (
    custom_field_id INTEGER NOT NULL REFERENCES custom_fields (id) ON DELETE CASCADE,
    tag_id          INTEGER NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    tenant_id       INTEGER NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT custom_field_tags_pkey PRIMARY KEY (custom_field_id, tag_id)
);

CREATE INDEX idx_custom_field_tags_tag
    ON custom_field_tags (tenant_id, tag_id);

CREATE TABLE post_custom_field_values (
    id              SERIAL PRIMARY KEY,
    tenant_id       INTEGER NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    post_id         INTEGER NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    -- RESTRICT: field configuration is deactivated, never deleted, so values
    -- always keep their field metadata.
    custom_field_id INTEGER NOT NULL REFERENCES custom_fields (id) ON DELETE RESTRICT,
    value           TEXT NOT NULL DEFAULT '',
    created_by_id   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    updated_by_id   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT post_custom_field_values_post_field_uidx UNIQUE (post_id, custom_field_id)
);

CREATE INDEX idx_post_custom_field_values_field
    ON post_custom_field_values (custom_field_id);

CREATE INDEX idx_post_custom_field_values_tenant_post
    ON post_custom_field_values (tenant_id, post_id);
