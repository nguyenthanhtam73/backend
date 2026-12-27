-- Drops only the Caro tables. Wallet and ledger rows stay, including
-- caro_stake, caro_payout, caro_refund, and caro_boss_first_win. A stake
-- still escrowed in an unfinished match is not refunded by this file. An API
-- built with these tables recreates them empty on its next boot.

DROP TABLE IF EXISTS caro_boss_wins;
DROP TABLE IF EXISTS caro_entries;
DROP TABLE IF EXISTS caro_matches;
