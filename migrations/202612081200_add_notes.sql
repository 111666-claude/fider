CREATE TABLE notes (
     id            serial primary key,
     tenant_id     int not null,
     post_id       int not null,
     content       text not null,
     user_id       int not null,
     created_at    timestamptz not null,
     edited_at     timestamptz null,
     edited_by_id  int null,
     deleted_at    timestamptz null,
     deleted_by_id int null,

     foreign key (tenant_id) references tenants(id),
     foreign key (post_id, tenant_id) references posts(id, tenant_id),
     foreign key (user_id, tenant_id) references users(id, tenant_id),
     foreign key (edited_by_id, tenant_id) references users(id, tenant_id),
     foreign key (deleted_by_id, tenant_id) references users(id, tenant_id)
);

CREATE UNIQUE INDEX notes_id_tenant_key ON notes (id, tenant_id);
CREATE INDEX notes_post_id_idx ON notes (tenant_id, post_id) WHERE deleted_at IS NULL;
