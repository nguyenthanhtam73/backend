DROP INDEX IF EXISTS idx_routine_entries_care_day_live;
DROP INDEX IF EXISTS idx_routine_entries_user_care_day;
ALTER TABLE routine_entries DROP COLUMN IF EXISTS any_step_done;
