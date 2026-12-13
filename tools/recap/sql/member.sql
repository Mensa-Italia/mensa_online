-- Il socio del recap: l'account dell'app, la sua riga del registro soci
-- (stesso id) per regione e provincia, e se si e' nascosto dalla classifica
-- (users_metadata leaderboard_hidden = true, la scrive l'app; vedi
-- main/hooks/leaderboard_hidden.go).
SELECT
  u.id AS id,
  COALESCE(u.name, '') AS name,
  CAST(COALESCE(u.is_membership_active, 0) AS INTEGER) AS active,
  COALESCE(mr.name, '') AS registry_name,
  COALESCE(mr.area, '') AS area,
  COALESCE(mr.state, '') AS province,
  CAST(EXISTS (SELECT 1 FROM users_metadata um
               WHERE um.user = u.id AND um.key = 'leaderboard_hidden' AND um.value = 'true') AS INTEGER) AS hidden
FROM users u
LEFT JOIN members_registry mr ON mr.id = u.id
WHERE u.id = {:user}
