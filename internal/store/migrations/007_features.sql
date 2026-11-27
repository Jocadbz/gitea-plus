CREATE TABLE feature_flags (
    name TEXT PRIMARY KEY CHECK (name IN ('banners','statistics','badges','invitations')),
    enabled INTEGER NOT NULL CHECK (enabled IN (0,1))
);
