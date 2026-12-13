-- Gli eventi che cominciano nell'anno, con la posizione e la regione della
-- sede che li organizza. In ordine di data.
SELECT
  e.id AS id,
  COALESCE(e.name, '') AS name,
  e.when_start AS when_start,
  COALESCE(e.owner, '') AS owner,
  CAST(COALESCE(e.is_national, 0) AS INTEGER) AS national,
  CAST(p.id IS NOT NULL AS INTEGER) AS has_position,
  COALESCE(p.lat, 0) AS lat,
  COALESCE(p.lon, 0) AS lon,
  COALESCE(p.state, '') AS state,
  COALESCE(p.address, '') AS address,
  COALESCE(lo.region, '') AS office_region
FROM events e
LEFT JOIN positions p ON p.id = e.position
LEFT JOIN local_offices lo ON lo.id = e.local_office
WHERE e.when_start >= {:start} AND e.when_start < {:end}
ORDER BY e.when_start, e.id
