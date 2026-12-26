-- AI buddies are mascot_room_members rows with kind 'ai'. Their user_id is a
-- fixed persona id with no users row, so the users foreign key from 032 has to
-- go. Account deletion deletes memberships explicitly and does not rely on the
-- cascade. Older code keeps working without the key. Safe to run again.

DO $$
DECLARE
    fk record;
BEGIN
    FOR fk IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'mascot_room_members'::regclass
          AND confrelid = 'users'::regclass
          AND contype = 'f'
    LOOP
        EXECUTE format('ALTER TABLE mascot_room_members DROP CONSTRAINT %I', fk.conname);
    END LOOP;
END $$;
