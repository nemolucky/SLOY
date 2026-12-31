, public_images AS NOT MATERIALIZED (
 SELECT id FROM media.images
 WHERE status='ready' AND visibility='public' AND upload_completed
   AND content_type IN ('image/jpeg','image/png') AND size_bytes > 0
)
, visible_products AS (
	SELECT p.id FROM catalog.products p
	WHERE p.is_active
	  AND p.title ~ '[^[:space:]]' AND char_length(btrim(p.title)) <= 200
	  AND p.title !~ '[[:cntrl:]]'
	  AND p.price BETWEEN 1 AND 9007199254740991
	  AND p.unit IN ('piece','set')
	  AND EXISTS (
		  SELECT 1 FROM catalog.product_categories pc
		  JOIN category_tree c ON c.id=pc.category_id AND c.effective_active
		  WHERE pc.product_id=p.id
	  )
	  AND EXISTS (
		  SELECT 1 FROM catalog.product_images pi JOIN public_images i ON i.id=pi.image_id
		  WHERE pi.product_id=p.id
	  )
	  AND (SELECT count(*) FROM catalog.product_images pi WHERE pi.product_id=p.id) <= 5
)
