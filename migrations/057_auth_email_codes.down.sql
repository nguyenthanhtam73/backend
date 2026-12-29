-- Drops outstanding email codes and the rate-limit history.
DROP TABLE IF EXISTS auth_email_codes;
DROP TABLE IF EXISTS auth_email_limit_hits;
