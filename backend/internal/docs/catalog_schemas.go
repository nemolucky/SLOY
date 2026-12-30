package docs

import "sort"

func catalogObject(properties object, required ...string) object {
	result := object{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		result["required"] = required
	}
	return result
}
func catalogResponseObject(properties object) object {
	keys := make([]string, 0, len(properties))
	for k := range properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return catalogObject(properties, keys...)
}
func catalogUUID() object              { return object{"type": "string", "format": "uuid"} }
func catalogArray(items object) object { return object{"type": "array", "items": items} }
func catalogInt(minimum, maximum int64) object {
	return object{"type": "integer", "minimum": minimum, "maximum": maximum}
}
func catalogNullable(s object) object { s["nullable"] = true; return s }
func catalogRef(name string) object   { return ref("schemas", name) }
func catalogMerge(a, b object) object {
	result := object{}
	for k, v := range a {
		result[k] = v
	}
	for k, v := range b {
		result[k] = v
	}
	return result
}
func addCatalogComponents(components object) {
	schemas := components["schemas"].(object)
	date := object{"type": "string", "format": "date-time"}
	boolean := object{"type": "boolean"}
	title := func(maximum int) object { return object{"type": "string", "minLength": 1, "maxLength": maximum} }
	nullableID := catalogNullable(catalogUUID())
	basicCategory := object{"id": catalogUUID(), "title": title(100)}
	categoryState := object{"parent_id": nullableID, "is_active": boolean, "effective_active": boolean}
	dates := object{"created_at": date, "updated_at": date}
	schemas["CategoryRef"] = catalogResponseObject(basicCategory)
	schemas["PublicMembership"] = catalogResponseObject(catalogMerge(basicCategory, object{"path": catalogArray(catalogRef("CategoryRef"))}))
	schemas["AdminMembership"] = catalogResponseObject(catalogMerge(basicCategory, categoryState))
	schemas["CategoryNode"] = catalogResponseObject(catalogMerge(basicCategory, object{"children": catalogArray(catalogRef("CategoryNode"))}))
	adminCategory := catalogMerge(catalogMerge(basicCategory, categoryState), dates)
	adminCategory["children"] = catalogArray(catalogRef("AdminCategoryNode"))
	schemas["AdminCategoryNode"] = catalogResponseObject(adminCategory)
	schemas["CategoryTree"] = catalogArray(catalogRef("CategoryNode"))
	schemas["AdminCategoryTree"] = catalogArray(catalogRef("AdminCategoryNode"))
	schemas["CreateCategory"] = catalogObject(object{"title": title(100), "parent_id": nullableID}, "title")
	schemas["PatchCategory"] = catalogObject(object{"title": title(100), "parent_id": nullableID, "is_active": boolean})
	schemas["PatchCategory"].(object)["minProperties"] = 1
	price := catalogInt(1, 9007199254740991)
	price["format"] = "int64"
	weight := catalogNullable(catalogInt(1, 2147483647))
	weight["format"] = "int32"
	unit := object{"type": "string", "enum": []string{"piece", "set"}}
	description := catalogNullable(object{"type": "string", "maxLength": 5000})
	scalar := object{"id": catalogUUID(), "title": title(200), "price": price, "unit": unit, "weight_grams": weight}
	adminState := catalogMerge(dates, object{"is_active": boolean, "is_visible": boolean})
	card := catalogMerge(scalar, object{"image_id": catalogUUID()})
	schemas["ProductCard"] = catalogResponseObject(card)
	schemas["AdminProductCard"] = catalogResponseObject(catalogMerge(catalogMerge(card, adminState), object{"image_id": nullableID, "categories": catalogArray(catalogRef("AdminMembership"))}))
	schemas["GalleryImage"] = catalogResponseObject(object{"id": catalogUUID(), "sort_order": object{"type": "integer", "minimum": 0}})
	nutrition := func(scale string) object {
		calories := catalogNullable(object{"type": "string", "pattern": `^[0-9]{1,5}` + scale + `$`})
		grams := catalogNullable(object{"type": "string", "pattern": `^[0-9]{1,5}` + scale + `$`, "description": "От 0 до 100 граммов на 100 г."})
		return object{"calories": calories, "protein": grams, "fat": grams, "carbohydrates": grams}
	}
	schemas["Nutrition"] = catalogNullable(catalogResponseObject(nutrition(`\.[0-9]{2}`)))
	schemes := catalogNullable(catalogObject(nutrition(`(\.[0-9]{1,2})?`)))
	schemes["minProperties"] = 1
	schemas["NutritionInput"] = schemes
	detail := catalogMerge(scalar, object{"description": description, "nutrition": catalogRef("Nutrition"), "images": catalogArray(catalogRef("GalleryImage"))})
	schemas["ProductDetails"] = catalogResponseObject(catalogMerge(detail, object{"categories": catalogArray(catalogRef("PublicMembership"))}))
	schemas["AdminProductDetails"] = catalogResponseObject(catalogMerge(catalogMerge(detail, adminState), object{"categories": catalogArray(catalogRef("AdminMembership"))}))
	categories, images := catalogArray(catalogUUID()), catalogArray(catalogUUID())
	categories["maxItems"], categories["uniqueItems"] = 20, true
	images["maxItems"], images["uniqueItems"], images["description"] = 5, true, "Порядок определяет позиции галереи."
	input := object{"title": title(200), "price": price, "unit": unit, "description": description, "weight_grams": weight,
		"category_ids": categories, "image_ids": images, "nutrition": catalogRef("NutritionInput")}
	schemas["CreateProduct"] = catalogObject(input, "title", "price", "unit")
	schemas["CreateProduct"].(object)["example"] = object{"title": "Медовик", "price": 250000, "unit": "piece", "nutrition": object{"calories": "320.50"}}
	schemas["PatchProduct"] = catalogObject(catalogMerge(input, object{"is_active": boolean}))
	schemas["PatchProduct"].(object)["minProperties"] = 1
	sizes := object{"type": "integer", "format": "int64", "minimum": 1}
	uploaded := object{"id": catalogUUID(), "content_type": object{"type": "string", "enum": []string{"image/jpeg", "image/png"}}, "size_bytes": sizes, "created_at": date}
	schemas["UploadedImage"] = catalogResponseObject(uploaded)
	schemas["AdminImage"] = catalogResponseObject(catalogMerge(uploaded, object{"is_referenced": boolean}))
	schemas["CatalogPagination"] = catalogResponseObject(object{"offset": catalogInt(0, 10000), "limit": catalogInt(1, 100), "has_more": boolean})
	for name, item := range map[string]string{"ProductPage": "ProductCard", "AdminProductPage": "AdminProductCard", "AdminImagePage": "AdminImage"} {
		schemas[name] = catalogResponseObject(object{"items": catalogArray(catalogRef(item)), "pagination": catalogRef("CatalogPagination")})
	}
	schemas["CategoryTree"].(object)["example"] = []object{{"id": catalogExampleID, "title": "Торты", "children": []object{}}}
	schemas["ProductPage"].(object)["example"] = object{"items": []object{}, "pagination": object{"offset": 0, "limit": 20, "has_more": false}}
	schemas["UploadedImage"].(object)["example"] = object{"id": catalogExampleID, "content_type": "image/jpeg", "size_bytes": 123456, "created_at": "2026-12-30T10:00:00Z"}
	schemas["CatalogErrorResponse"] = catalogResponseObject(object{
		"code": object{"type": "string", "enum": []string{"invalid_request", "image_limit_exceeded", "unsupported_media_type", "not_found",
			"category_cycle", "category_depth_exceeded", "publication_requirements_not_met", "image_not_ready", "image_referenced",
			"request_timeout", "payload_too_large", "rate_limited"}},
		"message": object{"type": "string", "minLength": 1},
	})
	errors := components["responses"].(object)
	for name, description := range map[string]string{
		"CatalogBadRequest": "Неверный request или превышено число изображений.", "CatalogUnsupportedMediaType": "Тип тела не поддерживается этой операцией.",
		"CatalogNotFound": "Ресурс отсутствует или недоступен.", "CatalogConflict": "Цикл, глубина, невыполненные условия публикации, изображение не готово или используется.",
		"CatalogReadTimeout": "Истёк срок чтения тела.", "CatalogPayloadTooLarge": "Превышен размер тела или файла.", "CatalogUploadBusy": "Достигнут предел одновременных загрузок.",
	} {
		errors[name] = jsonResponse(description, "CatalogErrorResponse", "")
	}
}
