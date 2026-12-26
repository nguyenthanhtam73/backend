-- Drops only the AI Companion activity tables. Wallet and ledger rows stay,
-- including credits already written for ai_quiz_daily, ai_lost_item_daily,
-- ai_wash_timer_daily, and ai_friendship_level. An API built with these
-- tables recreates them empty on its next boot.

DROP TABLE IF EXISTS ai_lobby_greets;
DROP TABLE IF EXISTS ai_room_visits;
DROP TABLE IF EXISTS ai_wash_sessions;
DROP TABLE IF EXISTS ai_lost_item_claims;
DROP TABLE IF EXISTS ai_quiz_answers;
DROP TABLE IF EXISTS user_ai_friendships;
