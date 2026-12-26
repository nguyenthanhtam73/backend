-- Removes every AI buddy row, then restores the users foreign key from 032.
DELETE FROM mascot_room_members WHERE kind = 'ai';

ALTER TABLE mascot_room_members DROP CONSTRAINT IF EXISTS mascot_room_members_user_id_fkey;
ALTER TABLE mascot_room_members
    ADD CONSTRAINT mascot_room_members_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
