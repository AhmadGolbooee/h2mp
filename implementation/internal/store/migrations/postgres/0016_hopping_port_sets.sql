-- Migration 0016: arbitrary UDP Port Set support for Hysteria 2 hopping
-- profiles. Existing range-based profiles are migrated losslessly to their
-- canonical single-interval port_set representation.
-- PostgreSQL dialect. Forward-only; migrations 0001-0015 unchanged.
-- h2mp:statement
ALTER TABLE hopping_profiles ADD COLUMN port_set TEXT NOT NULL DEFAULT '';
-- h2mp:statement
UPDATE hopping_profiles
SET port_set = CASE
    WHEN port_start = port_end THEN port_start::text
    ELSE port_start::text || '-' || port_end::text
END
WHERE port_set = '';
