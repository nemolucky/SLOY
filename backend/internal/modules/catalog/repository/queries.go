package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
	"github.com/nemolucky/SLOY/backend/pkg/postgres"
)

const fields = "p.id,p.title,p.description,p.price,p.unit,p.weight_grams,p.is_active,p.created_at,p.updated_at"

const membershipProjection = `COALESCE((
	SELECT jsonb_agg(jsonb_build_object(
		'id',c.id,'title',c.title,'parent_id',c.parent_id,'is_active',c.is_active,
		'effective_active',COALESCE(t.effective_active,false),'path',COALESCE((
			SELECT jsonb_agg(jsonb_build_object('id',ancestor.id,'title',ancestor.title) ORDER BY path.position)
			FROM unnest(t.path) WITH ORDINALITY AS path(id,position)
			JOIN catalog.categories ancestor ON ancestor.id=path.id
		),'[]'::jsonb)) ORDER BY c.title,c.id)
	FROM catalog.product_categories pc
	JOIN catalog.categories c ON c.id=pc.category_id
	LEFT JOIN category_tree t ON t.id=c.id
	WHERE pc.product_id=p.id AND (NOT $2::boolean OR t.effective_active)
),'[]'::jsonb)`

const mainImage = `(
	SELECT pi.image_id FROM catalog.product_images pi JOIN public_images i ON i.id=pi.image_id
	WHERE pi.product_id=p.id
	ORDER BY pi.sort_order,pi.image_id LIMIT 1
)`

var searchEscape = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func (r *Postgres) GetAvailableProducts(ctx context.Context, ids []uuid.UUID) ([]domain.AvailableProduct, error) {
	const maxProductIDs = 50
	if len(ids) == 0 {
		return []domain.AvailableProduct{}, nil
	}
	if len(ids) > maxProductIDs {
		return nil, domain.ErrInvalidProductBatch
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; id == uuid.Nil || duplicate {
			return nil, domain.ErrInvalidProductBatch
		}
		seen[id] = struct{}{}
	}

	db, release, err := postgres.AcquireExecutor(ctx, r.pool)
	if err != nil {
		return nil, queryError("get available products", err)
	}
	defer release()
	// Keep the visibility probe scoped to each requested product so the batch
	// does not need to aggregate image links across the whole catalog.
	rows, err := db.Query(ctx, visibleProducts+`
		SELECT p.id,btrim(p.title),p.price,p.unit,`+mainImage+`
		FROM catalog.products p JOIN LATERAL (
			SELECT 1 FROM visible_products v WHERE v.id=p.id LIMIT 1
		) eligible ON true
		WHERE p.id=ANY($1::uuid[])
		ORDER BY p.id`, ids)
	if err != nil {
		return nil, queryError("get available products", err)
	}
	products, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AvailableProduct, error) {
		var p domain.AvailableProduct
		if err := row.Scan(&p.ID, &p.Title, &p.Price, &p.Unit, &p.MainImageID); err != nil {
			return p, err
		}
		title, err := domain.NormalizeProductTitle(p.Title)
		p.Title = title
		return p, err
	})
	if err != nil {
		return nil, queryError("get available products", err)
	}
	return products, nil
}

func (r *Postgres) ListPublicProducts(ctx context.Context, f domain.ListFilter) (domain.ProductPage, error) {
	return r.listProducts(ctx, f, true, nil)
}

func (r *Postgres) ListAdminProducts(ctx context.Context, f domain.ListFilter, active *bool) (domain.ProductPage, error) {
	return r.listProducts(ctx, f, false, active)
}

func (r *Postgres) listProducts(ctx context.Context, f domain.ListFilter, public bool, active *bool) (domain.ProductPage, error) {
	order, ok := productSort(f.Sort)
	if !ok || f.Offset < 0 || f.Offset > 10000 || f.Limit < 1 || f.Limit > 100 {
		return domain.ProductPage{}, domain.ErrInvalidList
	}
	db, release, err := postgres.AcquireExecutor(ctx, r.pool)
	if err != nil {
		return domain.ProductPage{}, err
	}
	defer release()
	categories := membershipProjection
	if public {
		categories = "'[]'::jsonb"
	}
	statement := visibleProducts + `
	, selected_categories AS (
		SELECT id,ARRAY[id] AS path FROM catalog.categories WHERE id=$1
		UNION ALL
		SELECT c.id,s.path || c.id FROM catalog.categories c JOIN selected_categories s ON c.parent_id=s.id
		WHERE NOT c.id=ANY(s.path)
	), page AS (
		SELECT ` + fields + `,v.id IS NOT NULL AS visible
		FROM catalog.products p LEFT JOIN visible_products v ON v.id=p.id
		WHERE (NOT $2::boolean OR v.id IS NOT NULL)
		  AND ($3::bool IS NULL OR p.is_active=$3)
		  AND ($4::text='' OR p.title ILIKE $4 ESCAPE '!')
		  AND ($1::uuid IS NULL OR EXISTS (
			  SELECT 1 FROM catalog.product_categories pc JOIN selected_categories s ON s.id=pc.category_id
			  LEFT JOIN category_tree t ON t.id=s.id
			  WHERE pc.product_id=p.id AND (NOT $2 OR t.effective_active)
		  ))
		ORDER BY ` + order + ` LIMIT $5 OFFSET $6
	)
	SELECT ` + fields + `,p.visible,` + mainImage + `,` + categories + `
	FROM page p ORDER BY ` + order
	var pattern string
	if q := strings.TrimSpace(f.Search); q != "" {
		pattern = "%" + searchEscape.Replace(q) + "%"
	}
	rows, err := db.Query(ctx, statement, f.CategoryID, public, active, pattern, f.Limit+1, f.Offset)
	if err != nil {
		return domain.ProductPage{}, queryError("list products", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ProductCard, error) {
		var c domain.ProductCard
		err := row.Scan(&c.ID, &c.Title, &c.Description, &c.Price, &c.Unit, &c.WeightGrams, &c.IsActive, &c.CreatedAt, &c.UpdatedAt,
			&c.Visible, &c.ImageID, &c.Categories)
		return c, err
	})
	if err != nil {
		return domain.ProductPage{}, queryError("list products", err)
	}
	hasMore := len(items) > f.Limit
	if hasMore {
		items = items[:f.Limit]
	}
	return domain.ProductPage{Items: items, HasMore: hasMore}, nil
}

func productSort(sort string) (string, bool) {
	switch sort {
	case "", "newest":
		return "p.created_at DESC,p.id DESC", true
	case "title_asc":
		return "p.title ASC,p.id ASC", true
	case "title_desc":
		return "p.title DESC,p.id DESC", true
	case "price_asc":
		return "p.price ASC,p.id ASC", true
	case "price_desc":
		return "p.price DESC,p.id DESC", true
	default:
		return "", false
	}
}

func (r *Postgres) GetPublicProductDetails(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	return r.productDetails(ctx, id, true)
}

func (r *Postgres) GetAdminProductDetails(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	return r.productDetails(ctx, id, false)
}

func (r *Postgres) productDetails(ctx context.Context, id uuid.UUID, public bool) (domain.ProductDetails, error) {
	db, release, err := postgres.AcquireExecutor(ctx, r.pool)
	if err != nil {
		return domain.ProductDetails{}, err
	}
	defer release()
	d, err := readProductDetails(ctx, db, id, public)
	if err == nil && d.Nutrition != nil {
		if validation := d.Nutrition.Validate(); validation != nil {
			return domain.ProductDetails{}, queryError("product details", errors.Join(ErrInvalidNumeric, validation))
		}
	}
	return d, err
}

// GetProductForMutation reads representable historical nutrition after the
// caller takes the product row lock. The resulting aggregate is validated after PATCH.
func (r *Postgres) GetProductForMutation(ctx context.Context, id uuid.UUID) (domain.ProductDetails, error) {
	db, err := r.transaction(ctx)
	if err != nil {
		return domain.ProductDetails{}, err
	}
	return readProductDetails(ctx, db, id, false)
}

func readProductDetails(ctx context.Context, db postgres.DBTX, id uuid.UUID, public bool) (domain.ProductDetails, error) {
	statement := visibleProducts + `
	SELECT ` + fields + `,v.id IS NOT NULL,n.product_id IS NOT NULL,n.calories,n.protein,n.fat,n.carbohydrates,` + membershipProjection + `,
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('ImageID',pi.image_id,'SortOrder',pi.sort_order) ORDER BY pi.sort_order,pi.image_id)
		FROM catalog.product_images pi
		WHERE pi.product_id=p.id AND (NOT $2 OR EXISTS (SELECT 1 FROM public_images i WHERE i.id=pi.image_id))
	),'[]'::jsonb)
	FROM catalog.products p LEFT JOIN visible_products v ON v.id=p.id
	LEFT JOIN catalog.nutrition_facts n ON n.product_id=p.id
	WHERE p.id=$1 AND (NOT $2 OR v.id IS NOT NULL)`
	var d domain.ProductDetails
	var values [4]pgtype.Numeric
	var hasNutrition bool
	err := db.QueryRow(ctx, statement, id, public).Scan(
		&d.ID, &d.Title, &d.Description, &d.Price, &d.Unit, &d.WeightGrams, &d.IsActive, &d.CreatedAt, &d.UpdatedAt,
		&d.Visible, &hasNutrition, &values[0], &values[1], &values[2], &values[3], &d.Categories, &d.Images)
	if err != nil {
		return domain.ProductDetails{}, queryError("product details", missing(err, domain.ErrProductNotFound))
	}
	d.Nutrition, err = decodeStoredNutrition(values)
	if err == nil && hasNutrition && d.Nutrition == nil {
		err = ErrInvalidNumeric
	}
	return d, queryError("product details", err)
}
