-- name: store.desired.3
-- mode: read
-- scope: catalog
-- tables: component_overrides, components
SELECT COALESCE(c.id, o.id) AS id, COALESCE(o.want, c.want) AS want,
       CASE WHEN o.hold_at IS NOT NULL THEN o.hold_by ELSE c.hold_by END AS hold_by,
       CASE WHEN o.hold_at IS NOT NULL THEN o.hold_at ELSE c.hold_at END AS hold_at,
       COALESCE(c.generation, 0) + COALESCE(o.generation, 0) AS generation
  FROM components c
  LEFT JOIN component_overrides o ON o.id = c.id AND o.node_id = $1
 WHERE COALESCE(o.want, c.want) IS NOT NULL
UNION ALL
SELECT o.id, o.want, o.hold_by, o.hold_at, o.generation
  FROM component_overrides o
 WHERE o.node_id = $1 AND o.want IS NOT NULL
   AND NOT EXISTS (SELECT 1 FROM components c WHERE c.id = o.id)
