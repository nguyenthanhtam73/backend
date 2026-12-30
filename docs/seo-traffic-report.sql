-- SEO traffic per Vietnam day, traffic source and landing page: last 30 days.
-- Read only. Change 29 (both places) for a different window.
-- source_group "unknown" is an account without first-touch data (older clients,
-- or signups before this was released). "android" is the same, except that
-- registration came from the Android app.
-- @example.com test accounts are left out of signups.
WITH period AS (
    SELECT (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 29 AS first_day
),
events AS (
    SELECT t.day,
           t.source_group,
           t.landing_path,
           COALESCE(SUM(t.hits) FILTER (WHERE t.event = 'visit'), 0) AS visits,
           COALESCE(SUM(t.hits) FILTER (WHERE t.event = 'guide_view'), 0) AS guide_views,
           COALESCE(SUM(t.hits) FILTER (WHERE t.event = 'tool_use' AND t.tier = 'free'), 0) AS tool_uses_free,
           COALESCE(SUM(t.hits) FILTER (WHERE t.event = 'tool_use' AND t.tier = 'ai'), 0) AS tool_uses_ai,
           COALESCE(SUM(t.hits) FILTER (WHERE t.event = 'signup_cta_click'), 0) AS signup_cta_clicks
    FROM traffic_daily_counts t, period p
    WHERE t.day >= p.first_day
    GROUP BY t.day, t.source_group, t.landing_path
),
signups AS (
    SELECT (u.created_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS day,
           COALESCE(a.source_group,
               CASE WHEN (SELECT s.client_kind FROM refresh_sessions s WHERE s.user_id = u.id
                          ORDER BY s.created_at, s.id LIMIT 1) = 'android'
                    THEN 'android' ELSE 'unknown' END) AS source_group,
           COALESCE(a.landing_path, '') AS landing_path,
           COUNT(*) AS signups
    FROM users u
    CROSS JOIN period p
    LEFT JOIN signup_attributions a ON a.user_id = u.id
    WHERE u.created_at >= p.first_day::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh'
      AND LOWER(u.email) NOT LIKE '%@example.com'
    GROUP BY 1, 2, 3
)
SELECT day,
       source_group,
       landing_path,
       COALESCE(e.visits, 0) AS visits,
       COALESCE(e.guide_views, 0) AS guide_views,
       COALESCE(e.tool_uses_free, 0) AS tool_uses_free,
       COALESCE(e.tool_uses_ai, 0) AS tool_uses_ai,
       COALESCE(e.signup_cta_clicks, 0) AS signup_cta_clicks,
       COALESCE(s.signups, 0) AS signups
FROM events e
FULL OUTER JOIN signups s USING (day, source_group, landing_path)
ORDER BY day DESC, visits DESC, signups DESC, source_group, landing_path;
