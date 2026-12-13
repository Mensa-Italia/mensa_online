-- Chi ha il timbro di ogni evento dell'anno, una riga per evento e socio,
-- riscattato quando che sia, senza 5366 e utenti vuoti: le persone portate
-- da chi organizza.
SELECT st.event AS event, su.user AS user
FROM stamp_users su
JOIN stamp st ON st.id = su.stamp
JOIN events e ON e.id = st.event
WHERE su.user != '' AND su.user != '5366'
  AND e.when_start >= {:start} AND e.when_start < {:end}
GROUP BY st.event, su.user
