package usecase

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

func (u *UseCase) CreateProduct(ctx context.Context, in CreateProductInput) (domain.ProductDetails, error) {
	product, err := (domain.Product{Title: in.Title, Description: in.Description, Price: in.Price, Unit: in.Unit, WeightGrams: in.WeightGrams}).Normalized()
	if err != nil {
		return domain.ProductDetails{}, err
	}
	if err = domain.ValidateCategoryIDs(in.CategoryIDs); err != nil {
		return domain.ProductDetails{}, err
	}
	if _, err = domain.NewGallery(in.ImageIDs); err != nil {
		return domain.ProductDetails{}, err
	}
	if in.Nutrition != nil {
		if err = in.Nutrition.Validate(); err != nil {
			return domain.ProductDetails{}, err
		}
	}
	var result domain.ProductDetails
	err = u.write(ctx, func(ctx context.Context) error {
		if len(in.CategoryIDs) > 0 {
			if err := u.repo.LockCategoryTreeShared(ctx); err != nil {
				return err
			}
			if _, err := u.memberships(ctx, in.CategoryIDs); err != nil {
				return err
			}
		}
		created, err := u.repo.CreateProduct(ctx, product)
		if err != nil {
			return err
		}
		if len(in.ImageIDs) > 0 {
			if err := u.images.LockPublicAttachments(ctx, in.ImageIDs, in.ImageIDs); err != nil {
				return err
			}
			if err := u.repo.ReplaceProductGallery(ctx, created.ID, in.ImageIDs); err != nil {
				return err
			}
		}
		if in.Nutrition != nil && !in.Nutrition.Empty() {
			if err = u.repo.UpsertNutrition(ctx, created.ID, *in.Nutrition); err != nil {
				return err
			}
		}
		if len(in.CategoryIDs) > 0 {
			if err = u.repo.ReplaceProductCategories(ctx, created.ID, in.CategoryIDs); err != nil {
				return err
			}
		}
		result, err = u.repo.GetAdminProductDetails(ctx, created.ID)
		return err
	})
	if err != nil {
		return domain.ProductDetails{}, err
	}
	return result, nil
}

func (u *UseCase) UpdateProduct(ctx context.Context, id uuid.UUID, in UpdateProductInput) (domain.ProductDetails, error) {
	if id == uuid.Nil {
		return domain.ProductDetails{}, ErrInvalidUpdate
	}
	if err := in.validate(); err != nil {
		return domain.ProductDetails{}, err
	}
	activate := in.IsActive.Present && *in.IsActive.Value
	var result domain.ProductDetails
	err := u.write(ctx, func(ctx context.Context) error {
		if activate || in.CategoryIDs.Present {
			if err := u.repo.LockCategoryTreeShared(ctx); err != nil {
				return err
			}
		}
		current, err := u.repo.GetProductForUpdate(ctx, id)
		if err != nil {
			return err
		}
		before, err := u.repo.GetProductForMutation(ctx, id)
		if err != nil {
			return err
		}
		next, err := in.apply(current)
		if err != nil {
			return err
		}
		nutrition, err := mergeNutrition(before.Nutrition, in.Nutrition)
		if err != nil {
			return err
		}

		membershipsChanged := false
		effective := slices.ContainsFunc(before.Categories, func(c domain.Membership) bool { return c.EffectiveActive })
		if in.CategoryIDs.Present {
			ids := *in.CategoryIDs.Value
			effective, err = u.memberships(ctx, ids)
			if err != nil {
				return err
			}
			membershipsChanged = len(ids) != len(before.Categories) || slices.ContainsFunc(before.Categories, func(c domain.Membership) bool {
				return !slices.Contains(ids, c.ID)
			})
		}
		if next.IsActive && (activate || in.CategoryIDs.Present) && !effective {
			return ErrPublicationRequirements
		}
		gallery, galleryChanged, err := u.lockAndCheckGallery(ctx, before.Images, in.ImageIDs, activate, next.IsActive)
		if err != nil {
			return err
		}
		if galleryChanged {
			if err := u.repo.ReplaceProductGallery(ctx, id, gallery); err != nil {
				return err
			}
		}

		nutritionChanged := !nutritionEqual(before.Nutrition, nutrition)
		if nutritionChanged {
			if nutrition == nil {
				err = u.repo.DeleteNutrition(ctx, id)
			} else {
				err = u.repo.UpsertNutrition(ctx, id, *nutrition)
			}
			if err != nil {
				return err
			}
		}
		if membershipsChanged {
			if err = u.repo.ReplaceProductCategories(ctx, id, *in.CategoryIDs.Value); err != nil {
				return err
			}
		}
		switch {
		case !sameProductFields(current, next):
			_, err = u.repo.UpdateProduct(ctx, next)
		case nutritionChanged || membershipsChanged || galleryChanged:
			_, err = u.repo.TouchProduct(ctx, id)
		default:
			result = before
			return nil
		}
		if err != nil {
			return err
		}
		result, err = u.repo.GetAdminProductDetails(ctx, id)
		return err
	})
	if err != nil {
		return domain.ProductDetails{}, err
	}
	return result, nil
}

func (in UpdateProductInput) validate() error {
	if (!in.Title.Present && !in.Description.Present && !in.Price.Present && !in.Unit.Present &&
		!in.WeightGrams.Present && !in.Nutrition.Present && !in.CategoryIDs.Present && !in.ImageIDs.Present && !in.IsActive.Present) ||
		in.Title.Present && in.Title.Value == nil || in.Price.Present && in.Price.Value == nil ||
		in.Unit.Present && in.Unit.Value == nil || in.IsActive.Present && in.IsActive.Value == nil ||
		in.CategoryIDs.Present && in.CategoryIDs.Value == nil || in.ImageIDs.Present && in.ImageIDs.Value == nil ||
		in.Nutrition.Present && in.Nutrition.Value != nil && in.Nutrition.Value.empty() {
		return ErrInvalidUpdate
	}
	if in.CategoryIDs.Present {
		if err := domain.ValidateCategoryIDs(*in.CategoryIDs.Value); err != nil {
			return err
		}
	}
	if in.ImageIDs.Present {
		if _, err := domain.NewGallery(*in.ImageIDs.Value); err != nil {
			return err
		}
	}
	return nil
}

func (in UpdateProductInput) apply(p domain.Product) (domain.Product, error) {
	old := p
	if in.Title.Present {
		p.Title = *in.Title.Value
	}
	if in.Description.Present {
		p.Description = in.Description.Value
	}
	if in.Price.Present {
		p.Price = *in.Price.Value
	}
	if in.Unit.Present {
		p.Unit = *in.Unit.Value
	}
	if in.WeightGrams.Present {
		p.WeightGrams = in.WeightGrams.Value
	}
	if in.IsActive.Present {
		p.IsActive = *in.IsActive.Value
	}
	normalized, err := p.Normalized()
	if err != nil {
		return domain.Product{}, err
	}
	if !in.Title.Present {
		normalized.Title = old.Title
	}
	if !in.Description.Present {
		normalized.Description = old.Description
	}
	return normalized, nil
}

func (u *UseCase) memberships(ctx context.Context, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return false, nil
	}
	rows, err := u.repo.CategoriesByID(ctx, ids)
	if err != nil {
		return false, err
	}
	if len(rows) != len(ids) {
		return false, errors.Join(ErrInvalidMembership, domain.ErrCategoryNotFound)
	}
	return slices.ContainsFunc(rows, func(c domain.CategoryState) bool { return c.EffectiveActive }), nil
}

func sameProductFields(a, b domain.Product) bool {
	return a.Title == b.Title && a.Price == b.Price && a.Unit == b.Unit && a.IsActive == b.IsActive &&
		ptrEqual(a.Description, b.Description) && ptrEqual(a.WeightGrams, b.WeightGrams)
}

func ptrEqual[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}
