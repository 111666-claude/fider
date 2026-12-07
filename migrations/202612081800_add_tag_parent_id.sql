-- Optional parent tag for a two-level tag hierarchy within a single tenant.
-- Example: "Payment" (parent) -> "Invoice" / "Refund" (children).
ALTER TABLE tags ADD COLUMN IF NOT EXISTS parent_id INTEGER NULL;

-- Self reference. Deleting a parent detaches its children (parent_id becomes
-- NULL) instead of cascading the deletion, so child tags and their post
-- associations are preserved.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tags_parent_id_fkey') THEN
        ALTER TABLE tags
            ADD CONSTRAINT tags_parent_id_fkey
            FOREIGN KEY (parent_id) REFERENCES tags(id) ON DELETE SET NULL;
    END IF;
END $$;

-- Parent and child must belong to the same tenant. The unique index
-- tag_id_tenant_id_key on (tenant_id, id) backs this composite foreign key,
-- so a tag can never point at a parent owned by another tenant.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tags_parent_tenant_fkey') THEN
        ALTER TABLE tags
            ADD CONSTRAINT tags_parent_tenant_fkey
            FOREIGN KEY (tenant_id, parent_id) REFERENCES tags(tenant_id, id)
            ON DELETE NO ACTION;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS tags_parent_id_idx ON tags(parent_id);
