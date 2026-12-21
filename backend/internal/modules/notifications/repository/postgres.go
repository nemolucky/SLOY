package repository

import (
	"context"
	"database/sql"
	model "github.com/nemolucky/SLOY/backend/internal/modules/notifications/domain"
)

type Item = model.Item

type Store struct{ DB *sql.DB }

func (s *Store) List(ctx context.Context) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT id,name FROM mod_notifications ORDER BY id DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := []Item{}
	for rows.Next() {
		var v Item
		if err := rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
func (s *Store) Create(ctx context.Context, input model.Item) (Item, error) {
	name := input.Name
	var item Item
	err := s.DB.QueryRowContext(ctx, "INSERT INTO mod_notifications (name) VALUES ($1) RETURNING id,name", name).Scan(&item.ID, &item.Name)
	return item, err
}
