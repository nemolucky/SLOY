package domain

import "errors"

var (
	ErrCategoryNotFound = errors.New("catalog category not found")
	ErrProductNotFound  = errors.New("catalog product not found")
	ErrInvalidTree      = errors.New("invalid catalog category tree")
	ErrInvalidList      = errors.New("invalid catalog list parameters")
)
