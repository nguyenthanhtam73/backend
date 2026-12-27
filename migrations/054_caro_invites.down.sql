-- Drops friend invites and the columns they added. Matches already played
-- stay.
DROP TABLE IF EXISTS caro_invites;
ALTER TABLE caro_entries DROP COLUMN IF EXISTS unranked;
ALTER TABLE caro_matches DROP COLUMN IF EXISTS guest_name;
ALTER TABLE caro_matches DROP COLUMN IF EXISTS guest_seat;
