package domain

import "errors"

var ErrInvalidNutrition = errors.New("invalid nutrition facts")

// Nutrition stores hundredths per 100 grams. An all-nil value represents
// absence and must not be persisted as a nutrition_facts row.
type Nutrition struct {
	Calories      *int32
	Protein       *int32
	Fat           *int32
	Carbohydrates *int32
}

func (n Nutrition) Empty() bool {
	return n.Calories == nil && n.Protein == nil && n.Fat == nil && n.Carbohydrates == nil
}

func (n Nutrition) Validate() error {
	if n.Calories != nil && (*n.Calories < 0 || *n.Calories > 9_999_999) {
		return ErrInvalidNutrition
	}
	for _, grams := range []*int32{n.Protein, n.Fat, n.Carbohydrates} {
		if grams != nil && (*grams < 0 || *grams > 10_000) {
			return ErrInvalidNutrition
		}
	}
	return nil
}
