WITH RECURSIVE category_tree AS (
	SELECT id,parent_id,title,is_active,created_at,updated_at,
	       is_active AS effective_active,ARRAY[id] AS path
	FROM catalog.categories WHERE parent_id IS NULL
	UNION ALL
	SELECT c.id,c.parent_id,c.title,c.is_active,c.created_at,c.updated_at,
	       t.effective_active AND c.is_active,t.path || c.id
	FROM catalog.categories c JOIN category_tree t ON c.parent_id=t.id
	WHERE cardinality(t.path)<3 AND NOT c.id=ANY(t.path)
)
