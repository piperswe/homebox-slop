-- +goose Up
-- Hardened historical SQLite entity merges use a transaction completion marker
-- to recover if Goose cannot record its version immediately after commit.
-- By this revision Goose has recorded that historical version, so remove it.
-- Databases upgraded with the old implementation have no marker.
DROP TABLE IF EXISTS _homebox_20260416120001_completed;

-- +goose Down
-- No rollback needed: the marker was only necessary before Goose recorded the
-- historical migration version.
SELECT 1;
