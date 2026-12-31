package usecase

import "github.com/nemolucky/SLOY/backend/internal/modules/catalog/domain"

func mergeNutrition(current *domain.Nutrition, field Field[NutritionUpdate]) (*domain.Nutrition, error) {
	if !field.Present {
		if current != nil {
			return current, current.Validate()
		}
		return nil, nil
	}
	if field.Value == nil {
		return nil, nil
	}
	var n domain.Nutrition
	if current != nil {
		n = *current
	}
	update := *field.Value
	for _, pair := range []struct {
		target **int32
		field  Field[int32]
	}{
		{&n.Calories, update.Calories}, {&n.Protein, update.Protein}, {&n.Fat, update.Fat}, {&n.Carbohydrates, update.Carbohydrates},
	} {
		if pair.field.Present {
			*pair.target = pair.field.Value
		}
	}
	if n.Empty() {
		return nil, nil
	}
	if err := n.Validate(); err != nil {
		return nil, err
	}
	return &n, nil
}

func nutritionEqual(a, b *domain.Nutrition) bool {
	if a == nil || b == nil {
		return a == b
	}
	return ptrEqual(a.Calories, b.Calories) && ptrEqual(a.Protein, b.Protein) &&
		ptrEqual(a.Fat, b.Fat) && ptrEqual(a.Carbohydrates, b.Carbohydrates)
}
