WITH RECURSIVE up AS (
	SELECT id,parent_id,is_active,1 AS depth,ARRAY[id] AS path,false AS cycle
	FROM catalog.categories WHERE id=$1
	UNION ALL
	SELECT c.id,c.parent_id,c.is_active,u.depth+1,u.path || c.id,c.id=ANY(u.path)
	FROM up u JOIN catalog.categories c ON c.id=u.parent_id WHERE NOT u.cycle
), down AS (
	SELECT id,1 AS depth,ARRAY[id] AS path,false AS cycle
	FROM catalog.categories WHERE id=$1
	UNION ALL
	SELECT c.id,d.depth+1,d.path || c.id,c.id=ANY(d.path)
	FROM down d JOIN catalog.categories c ON c.parent_id=d.id WHERE NOT d.cycle
)
SELECT (SELECT array_agg(id ORDER BY depth) FROM up),
       ARRAY(SELECT id FROM down WHERE depth>1 ORDER BY depth,id),
       (SELECT max(depth) FROM up),
       (SELECT max(depth) FROM down),
       (SELECT bool_and(is_active) FROM up),
       EXISTS (SELECT 1 FROM up WHERE parent_id IS NULL)
           AND NOT EXISTS (SELECT 1 FROM up WHERE cycle)
           AND NOT EXISTS (SELECT 1 FROM down WHERE cycle)
WHERE EXISTS (SELECT 1 FROM up)
