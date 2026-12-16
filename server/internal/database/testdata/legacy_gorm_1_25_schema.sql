-- pg_dump --schema-only of a DB created by GORM v1.25.5 (commit 95b3493 lineage), adapted to run in any schema.
CREATE TABLE assignments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    group_id uuid NOT NULL,
    giver_id uuid NOT NULL,
    receiver_id uuid NOT NULL,
    created_at timestamp with time zone
);

CREATE TABLE exclusions (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    group_id uuid NOT NULL,
    participant_a uuid NOT NULL,
    participant_b uuid NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE groups (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    description text,
    invite_code text NOT NULL,
    budget text,
    event_date timestamp with time zone,
    owner_id uuid NOT NULL,
    is_drawn boolean DEFAULT false,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    avatar_url text
);

CREATE TABLE members (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    group_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone,
    phone text,
    about text,
    address_line1 text,
    address_line2 text,
    city text,
    region text,
    postal_code text,
    country text,
    address_line1_en text,
    address_line2_en text,
    city_en text,
    region_en text,
    wishlist text,
    anti_wishlist text,
    giftee_id uuid,
    updated_at timestamp with time zone
);

CREATE TABLE messages (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    group_id uuid NOT NULL,
    santa_id uuid NOT NULL,
    giftee_id uuid NOT NULL,
    from_santa boolean NOT NULL,
    content text NOT NULL,
    read_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE user_profiles (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    phone text,
    about text,
    address_line1 text,
    address_line2 text,
    city text,
    region text,
    postal_code text,
    country text,
    address_line1_en text,
    address_line2_en text,
    city_en text,
    region_en text,
    wishlist text,
    anti_wishlist text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE users (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    email text NOT NULL,
    password text NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    google_id text,
    telegram_id bigint,
    avatar_url text,
    vk_id text,
    yandex_id text
);

ALTER TABLE ONLY assignments
    ADD CONSTRAINT assignments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY exclusions
    ADD CONSTRAINT exclusions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY groups
    ADD CONSTRAINT groups_pkey PRIMARY KEY (id);

ALTER TABLE ONLY members
    ADD CONSTRAINT members_pkey PRIMARY KEY (id);

ALTER TABLE ONLY messages
    ADD CONSTRAINT messages_pkey PRIMARY KEY (id);

ALTER TABLE ONLY user_profiles
    ADD CONSTRAINT user_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_google_id_key UNIQUE (google_id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_telegram_id_key UNIQUE (telegram_id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_vk_id_key UNIQUE (vk_id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_yandex_id_key UNIQUE (yandex_id);

CREATE INDEX idx_giftee_chat ON messages USING btree (giftee_id);

CREATE INDEX idx_group_chat ON messages USING btree (group_id);

CREATE INDEX idx_group_exclusion ON exclusions USING btree (group_id);

CREATE UNIQUE INDEX idx_groups_invite_code ON groups USING btree (invite_code);

CREATE INDEX idx_santa_chat ON messages USING btree (santa_id);

CREATE UNIQUE INDEX idx_user_profiles_user_id ON user_profiles USING btree (user_id);

CREATE UNIQUE INDEX idx_users_email ON users USING btree (email);

CREATE UNIQUE INDEX idx_users_google_id ON users USING btree (google_id);

CREATE UNIQUE INDEX idx_users_telegram_id ON users USING btree (telegram_id);

CREATE UNIQUE INDEX idx_users_vk_id ON users USING btree (vk_id);

CREATE UNIQUE INDEX idx_users_yandex_id ON users USING btree (yandex_id);

ALTER TABLE ONLY assignments
    ADD CONSTRAINT fk_assignments_giver FOREIGN KEY (giver_id) REFERENCES users(id);

ALTER TABLE ONLY assignments
    ADD CONSTRAINT fk_assignments_receiver FOREIGN KEY (receiver_id) REFERENCES users(id);

ALTER TABLE ONLY exclusions
    ADD CONSTRAINT fk_exclusions_group FOREIGN KEY (group_id) REFERENCES groups(id);

ALTER TABLE ONLY exclusions
    ADD CONSTRAINT fk_exclusions_member_a FOREIGN KEY (participant_a) REFERENCES members(id);

ALTER TABLE ONLY exclusions
    ADD CONSTRAINT fk_exclusions_member_b FOREIGN KEY (participant_b) REFERENCES members(id);

ALTER TABLE ONLY members
    ADD CONSTRAINT fk_groups_members FOREIGN KEY (group_id) REFERENCES groups(id);

ALTER TABLE ONLY groups
    ADD CONSTRAINT fk_groups_owner FOREIGN KEY (owner_id) REFERENCES users(id);

ALTER TABLE ONLY members
    ADD CONSTRAINT fk_members_giftee FOREIGN KEY (giftee_id) REFERENCES members(id);

ALTER TABLE ONLY members
    ADD CONSTRAINT fk_members_user FOREIGN KEY (user_id) REFERENCES users(id);

ALTER TABLE ONLY user_profiles
    ADD CONSTRAINT fk_user_profiles_user FOREIGN KEY (user_id) REFERENCES users(id);
