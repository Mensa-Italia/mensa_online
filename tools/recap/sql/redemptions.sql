-- Tutti i riscatti dell'anno, uno per coppia socio-timbro (il primo, come
-- per il singolo socio), senza 5366 e senza utenti vuoti, e solo dei timbri
-- di un evento, come per il singolo socio (sql/stamps.sql). Niente filtri
-- della classifica: i conteggi del recap sono grezzi. Per ogni riga quel
-- che serve ai tratti dei profili: evento nazionale, regione vera
-- dell'evento, iscrizione attiva e area del registro del socio.
SELECT
  su.user AS user,
  su.stamp AS stamp,
  MIN(su.created) AS created,
  CAST(COALESCE(e.is_national, 0) AS INTEGER) AS national,
  COALESCE(p.state, '') AS state,
  CAST(COALESCE(u.is_membership_active, 0) AS INTEGER) AS active,
  COALESCE(mr.area, '') AS area
FROM stamp_users su
JOIN stamp st ON st.id = su.stamp
JOIN events e ON e.id = st.event
LEFT JOIN positions p ON p.id = e.position
LEFT JOIN users u ON u.id = su.user
LEFT JOIN members_registry mr ON mr.id = su.user
WHERE su.user != '' AND su.user != '5366'
GROUP BY su.user, su.stamp
HAVING MIN(su.created) >= {:start} AND MIN(su.created) < {:end}
