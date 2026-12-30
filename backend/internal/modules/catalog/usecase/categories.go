package usecase

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"
)

const maxDepth = 3

type CategoryNode struct {
	domain.CategoryState
	Children []*CategoryNode
}

func (u *UseCase) CreateCategory(ctx context.Context, in CreateCategoryInput) (*CategoryNode, error) {
	c, err := (domain.Category{Title: in.Title, ParentID: in.ParentID}).Normalized()
	if err != nil {
		return nil, err
	}
	var result *CategoryNode
	err = u.write(ctx, func(ctx context.Context) error {
		if err := u.repo.LockCategoryTree(ctx); err != nil {
			return err
		}
		if c.ParentID != nil {
			parent, err := u.parentHierarchy(ctx, *c.ParentID)
			if err != nil {
				return err
			}
			if parent.Depth >= maxDepth {
				return ErrCategoryDepthExceeded
			}
		}
		created, err := u.repo.CreateCategory(ctx, c.ParentID, c.Title)
		if err != nil {
			return err
		}
		result, err = u.categoryNode(ctx, created.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (u *UseCase) UpdateCategory(ctx context.Context, id uuid.UUID, in UpdateCategoryInput) (*CategoryNode, error) {
	if id == uuid.Nil || (!in.Title.Present && !in.ParentID.Present && !in.IsActive.Present) ||
		in.Title.Present && in.Title.Value == nil || in.IsActive.Present && in.IsActive.Value == nil {
		return nil, ErrInvalidUpdate
	}
	var result *CategoryNode
	err := u.write(ctx, func(ctx context.Context) error {
		if err := u.repo.LockCategoryTree(ctx); err != nil {
			return err
		}
		old, err := u.repo.GetCategory(ctx, id)
		if err != nil {
			return err
		}
		next := old
		if in.Title.Present {
			next.Title = *in.Title.Value
		}
		if in.IsActive.Present {
			next.IsActive = *in.IsActive.Value
		}
		if in.ParentID.Present {
			next.ParentID = in.ParentID.Value
		}
		if next.ParentID != nil && *next.ParentID == id {
			return ErrCategoryCycle
		}
		next, err = next.Normalized()
		if err != nil {
			return err
		}
		if !in.Title.Present {
			next.Title = old.Title
		}
		moved := !ptrEqual(old.ParentID, next.ParentID)
		if moved {
			h, err := u.repo.CategoryHierarchy(ctx, id)
			if err != nil {
				return err
			}
			if next.ParentID != nil {
				if slices.Contains(h.Descendants, *next.ParentID) {
					return ErrCategoryCycle
				}
				parent, err := u.parentHierarchy(ctx, *next.ParentID)
				if err != nil {
					return err
				}
				if parent.Depth+h.Height > maxDepth {
					return ErrCategoryDepthExceeded
				}
			}
		}
		if moved || old.Title != next.Title || old.IsActive != next.IsActive {
			if _, err = u.repo.UpdateCategory(ctx, next); err != nil {
				return err
			}
		}
		result, err = u.categoryNode(ctx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (u *UseCase) parentHierarchy(ctx context.Context, id uuid.UUID) (domain.Hierarchy, error) {
	h, err := u.repo.CategoryHierarchy(ctx, id)
	if errors.Is(err, domain.ErrCategoryNotFound) {
		err = errors.Join(domain.ErrInvalidParent, err)
	}
	return h, err
}

func (u *UseCase) ListPublicCategories(ctx context.Context) ([]*CategoryNode, error) {
	rows, err := u.repo.PublicCategories(ctx)
	if err != nil {
		return nil, err
	}
	roots, _, err := categoryTree(rows)
	return roots, err
}

func (u *UseCase) ListAdminCategories(ctx context.Context) ([]*CategoryNode, error) {
	rows, err := u.repo.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	roots, _, err := categoryTree(rows)
	return roots, err
}

func (u *UseCase) categoryNode(ctx context.Context, id uuid.UUID) (*CategoryNode, error) {
	rows, err := u.repo.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	_, nodes, err := categoryTree(rows)
	if err != nil {
		return nil, err
	}
	node := nodes[id]
	if node == nil {
		return nil, domain.ErrCategoryNotFound
	}
	return node, nil
}

func categoryTree(rows []domain.CategoryState) ([]*CategoryNode, map[uuid.UUID]*CategoryNode, error) {
	nodes := make(map[uuid.UUID]*CategoryNode, len(rows))
	for _, row := range rows {
		if row.ID == uuid.Nil || nodes[row.ID] != nil {
			return nil, nil, domain.ErrInvalidTree
		}
		nodes[row.ID] = &CategoryNode{CategoryState: row, Children: []*CategoryNode{}}
	}
	roots := make([]*CategoryNode, 0)
	// Repository order (title, ID) is preserved for siblings, using DB collation.
	for _, row := range rows {
		node := nodes[row.ID]
		if row.ParentID == nil {
			roots = append(roots, node)
			continue
		}
		parent := nodes[*row.ParentID]
		if parent == nil {
			return nil, nil, domain.ErrInvalidTree
		}
		parent.Children = append(parent.Children, node)
	}
	visited := 0
	var visit func([]*CategoryNode, int) bool
	visit = func(branch []*CategoryNode, depth int) bool {
		if len(branch) > 0 && depth > maxDepth {
			return false
		}
		for _, node := range branch {
			visited++
			if !visit(node.Children, depth+1) {
				return false
			}
		}
		return true
	}
	if !visit(roots, 1) || visited != len(rows) {
		return nil, nil, domain.ErrInvalidTree
	}
	return roots, nodes, nil
}
