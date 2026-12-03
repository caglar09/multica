-- Migration 634 owns these columns on healthy installations. Keep them when
-- reverting this repair so a previously complete schema is not downgraded.
SELECT 1;
