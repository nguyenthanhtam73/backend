-- Care day for Bé Da missed days.
-- any_step_done is true when at least one stored morning or evening step is
-- ticked (domain.RoutineAnyStepDone).
-- Writers set it in RoutineEntry.BeforeSave. AutoMigrate backfills existing
-- rows once, then creates idx_routine_entries_care_day_live so
-- LatestCareRoutineDate is one index lookup:
--   user_id = ? AND any_step_done AND routine_date <= ? AND deleted_at IS NULL
--   ORDER BY routine_date DESC LIMIT 1
-- A care day is not a skin check, does not write the streak row and earns no
-- glow point.
-- Boot schema also comes from GORM AutoMigrate. Apply this file when
-- AutoMigrate is not the source of truth. The backfill and partial index
-- run from repository.applyRoutineCareDay on API boot.
--
-- all_steps_done from 033 is no longer read or written. It stays so a
-- rollback can use it. Before rolling back, drop
-- idx_routine_entries_full_day_live so the old boot backfills it again.

ALTER TABLE routine_entries
    ADD COLUMN IF NOT EXISTS any_step_done BOOLEAN NOT NULL DEFAULT FALSE;
