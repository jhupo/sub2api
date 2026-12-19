CREATE TABLE IF NOT EXISTS beginner_guide_images (
    id UUID PRIMARY KEY,
    mime TEXT NOT NULL CHECK (mime IN ('image/png','image/jpeg','image/webp')),
    content BYTEA NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 4194304),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
