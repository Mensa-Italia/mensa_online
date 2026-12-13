-- I timbri del socio nell'anno, uno per timbro: vale il primo riscatto,
-- quindi un timbro preso la prima volta l'anno prima non rientra anche se
-- riscattato di nuovo. Solo i timbri di un evento (relazione stamp.event,
-- non il nome): quelli liberi (celebrazioni, riconoscimenti) e quelli il cui
-- evento non c'e' piu' restano fuori dal recap, che racconta gli eventi a
-- cui il socio c'era.
SELECT
  st.id AS id,
  COALESCE(st.image, '') AS image,
  COALESCE(st.description, '') AS description,
  COALESCE(st.ink, '') AS ink,
  MIN(su.created) AS created,
  COALESCE(e.id, '') AS event_id,
  COALESCE(e.name, '') AS event_name,
  CAST(COALESCE(e.is_national, 0) AS INTEGER) AS national,
  CAST(p.id IS NOT NULL AS INTEGER) AS has_position,
  COALESCE(p.lat, 0) AS lat,
  COALESCE(p.lon, 0) AS lon,
  COALESCE(p.state, '') AS state,
  COALESCE(p.address, '') AS address
FROM stamp_users su
JOIN stamp st ON st.id = su.stamp
JOIN events e ON e.id = st.event
LEFT JOIN positions p ON p.id = e.position
WHERE su.user = {:user}
GROUP BY st.id
HAVING MIN(su.created) >= {:start} AND MIN(su.created) < {:end}
ORDER BY created, st.id
