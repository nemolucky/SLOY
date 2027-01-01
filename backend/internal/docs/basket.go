package docs

import "strings"

const (
	basketExampleProduct  = "11111111-1111-4111-8111-111111111111"
	basketExampleRevision = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	basketExampleImage    = "22222222-2222-4222-8222-222222222222"
	basketUUIDPattern     = `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
	basketPriceMax        = 9007199254740991
)

func basketPaths() object {
	paths := object{}
	for _, route := range []struct {
		method, path, id, summary, schema, errors string
	}{
		{"get", "/basket", "basketGet", "Получить корзину", "", ""},
		{"post", "/basket/items", "basketAddItem", "Добавить количество товара", "AddBasketItemRequest", "409 415"},
		{"patch", "/basket/items/{product_id}", "basketSetQuantity", "Установить количество товара", "SetBasketQuantityRequest", "404 409 415"},
		{"delete", "/basket/items/{product_id}", "basketRemoveItem", "Удалить товар", "", "409"},
		{"delete", "/basket", "basketClear", "Очистить корзину", "", "409"},
	} {
		success := jsonResponse("Актуальные данные Catalog для снимка корзины.", "Basket", "")
		examples := basketExamples()
		if route.id == "basketClear" {
			examples = object{"empty": examples["empty"]}
		}
		success["content"].(object)["application/json"].(object)["examples"] = examples
		res := responses("200", success, "400", "401", "403", "500", "503")
		for _, status := range strings.Fields(route.errors) {
			res[status] = basketErrorResponse(status, route.id)
		}
		for _, status := range []string{"400", "500", "503"} {
			res[status] = basketErrorResponse(status, route.id)
		}
		if route.id == "basketGet" {
			res["403"] = basketErrorResponse("403", route.id)
		}
		security := object{"accessCookie": []string{}}
		params := []object{}
		description := "Account ID берётся из серверной сессии. Cache-Control: no-store."
		if route.method != "get" {
			security["csrfToken"] = []string{}
			description += " Требуется доверенный Origin либо Referer и X-CSRF-Token. При конфликте или неопределённом результате перечитайте корзину."
			params = append(params, ref("parameters", "Origin"), ref("parameters", "Referer"), object{
				"name": "X-Basket-Revision", "in": "header", "required": true,
				"description": "Ровно одно значение. Ненулевой канонический lowercase UUID либо empty для отсутствующей ревизии.",
				"schema": object{"type": "string", "pattern": "^(" + strings.Trim(basketUUIDPattern, "^$") + "|empty)$",
					"not": object{"enum": []string{"00000000-0000-0000-0000-000000000000"}}},
				"examples": object{"empty": object{"value": "empty"}, "existing": object{"value": basketExampleRevision}},
			})
		}
		if strings.HasSuffix(route.path, "{product_id}") {
			params = append(params, object{"name": "product_id", "in": "path", "required": true, "schema": basketUUID(false)})
		}
		op := operation("Basket", route.id, route.summary, []object{security}, res)
		if len(params) > 0 {
			op["parameters"] = params
		}
		if route.schema != "" {
			op["requestBody"] = jsonRequest(route.schema)
			description += " Один UTF-8 JSON object, максимум 1024 байта. Дубли и неизвестные поля отклоняются."
		} else {
			description += " Тело запроса отсутствует."
		}
		op["description"] = description + " Query parameters отсутствуют."
		path := "/api/v1" + route.path
		if paths[path] == nil {
			paths[path] = object{}
		}
		paths[path].(object)[route.method] = op
	}
	return paths
}

func basketUUID(nullable bool) object {
	schema := object{"type": "string", "format": "uuid", "pattern": basketUUIDPattern,
		"not": object{"enum": []string{"00000000-0000-0000-0000-000000000000"}}}
	if nullable {
		schema["nullable"] = true
	}
	return schema
}

func basketErrorResponse(status, id string) object {
	examples := object{}
	add := func(code, message string) { examples[code] = object{"value": object{"code": code, "message": message}} }
	switch status {
	case "400":
		add("invalid_request", "Invalid request")
		if id == "basketAddItem" || id == "basketSetQuantity" {
			add("invalid_quantity", "Invalid quantity")
		}
		if id != "basketGet" && id != "basketClear" {
			add("invalid_product_id", "Invalid product ID")
		}
	case "403":
		add("account_forbidden", "Access forbidden")
	case "404":
		add("basket_item_not_found", "Basket item not found")
	case "409":
		add("basket_revision_conflict", "Basket changed. Reload it before making another change.")
		if id == "basketAddItem" || id == "basketSetQuantity" {
			add("product_unavailable", "Product unavailable")
		}
		if id == "basketAddItem" {
			add("basket_quantity_limit_exceeded", "Basket quantity limit exceeded")
			add("basket_product_limit_exceeded", "Basket product limit exceeded")
		}
	case "415":
		add("unsupported_media_type", "Expected application/json")
	case "500":
		add("basket_corrupted", "Basket state could not be read")
		add("internal_error", "Internal server error")
	case "503":
		add("service_unavailable", "Service temporarily unavailable")
		add("basket_redis_unavailable", "Basket storage temporarily unavailable")
		if id != "basketClear" {
			add("basket_catalog_unavailable", "Catalog temporarily unavailable")
		}
		if id != "basketGet" {
			add("basket_mutation_outcome_unknown", "The basket may have changed. Reload it before making another change.")
		}
		if id != "basketGet" && id != "basketClear" {
			add("basket_mutation_committed_view_unavailable", "The basket changed, but its updated view is temporarily unavailable.")
		}
	}
	return object{"description": "Ошибка Basket. Клиент определяет исход по code.", "headers": responseHeaders(""),
		"content": object{"application/json": object{"schema": ref("schemas", "BasketErrorResponse"), "examples": examples}}}
}

func addBasketSchemas(schemas object) {
	quantity := object{"type": "integer", "minimum": 1, "maximum": 99}
	money := func(minimum int) object {
		return object{"type": "integer", "format": "int64", "nullable": true, "minimum": minimum, "maximum": basketPriceMax}
	}
	schemas["BasketItem"] = catalogObject(object{
		"product_id": basketUUID(false), "title": object{"type": "string", "nullable": true},
		"unit":       object{"type": "string", "nullable": true, "enum": []any{"piece", "set", nil}},
		"unit_price": money(1), "quantity": quantity, "total_price": money(1), "image_id": basketUUID(true),
		"is_available": object{"type": "boolean"},
	}, "product_id", "title", "unit", "unit_price", "quantity", "total_price", "image_id", "is_available")
	schemas["BasketCheckoutBlocker"] = object{"type": "string", "enum": []string{"empty_basket", "unavailable_items", "amount_overflow"}}
	schemas["Basket"] = catalogObject(object{
		"revision": basketUUID(true), "items": object{"type": "array", "maxItems": 50, "items": ref("schemas", "BasketItem")},
		"total_quantity": object{"type": "integer", "minimum": 0, "maximum": 4950},
		"subtotal_price": money(0), "can_checkout": object{"type": "boolean"},
		"checkout_blockers": object{"type": "array", "uniqueItems": true, "maxItems": 3, "items": ref("schemas", "BasketCheckoutBlocker")},
	}, "revision", "items", "total_quantity", "subtotal_price", "can_checkout", "checkout_blockers")
	add := catalogObject(object{"product_id": basketUUID(false), "quantity": quantity}, "product_id", "quantity")
	add["example"] = object{"product_id": basketExampleProduct, "quantity": 2}
	set := catalogObject(object{"quantity": quantity}, "quantity")
	set["example"] = object{"quantity": 3}
	schemas["AddBasketItemRequest"], schemas["SetBasketQuantityRequest"] = add, set

	// Keep the existing ErrorResponse enum and references stable for older APIs.
	schemas["BasketErrorResponse"] = catalogObject(object{
		"code": object{"type": "string", "enum": []string{
			"invalid_request", "invalid_product_id", "invalid_quantity", "unauthorized", "account_forbidden", "origin_not_allowed", "csrf_invalid",
			"basket_item_not_found", "basket_revision_conflict", "basket_product_limit_exceeded", "basket_quantity_limit_exceeded", "product_unavailable",
			"unsupported_media_type", "internal_error", "basket_corrupted", "service_unavailable", "basket_catalog_unavailable", "basket_redis_unavailable",
			"basket_mutation_outcome_unknown", "basket_mutation_committed_view_unavailable",
		}},
		"message": object{"type": "string", "minLength": 1},
	}, "code", "message")
}

func basketExamples() object {
	basket := func(revision any, items []object, quantity int, subtotal any, blockers []string) object {
		return object{"value": object{"revision": revision, "items": items, "total_quantity": quantity,
			"subtotal_price": subtotal, "can_checkout": len(blockers) == 0, "checkout_blockers": blockers}}
	}
	item := func(title, unit, price, total, image any, available bool) object {
		return object{"product_id": basketExampleProduct, "quantity": 2, "title": title, "unit": unit,
			"unit_price": price, "total_price": total, "image_id": image, "is_available": available}
	}
	return object{
		"empty":       basket(nil, []object{}, 0, 0, []string{"empty_basket"}),
		"available":   basket(basketExampleRevision, []object{item("Медовик", "piece", 150000, 300000, basketExampleImage, true)}, 2, 300000, []string{}),
		"unavailable": basket(basketExampleRevision, []object{item(nil, nil, nil, nil, nil, false)}, 2, nil, []string{"unavailable_items"}),
		"overflow":    basket(basketExampleRevision, []object{item("Медовик", "piece", basketPriceMax, nil, basketExampleImage, true)}, 2, nil, []string{"amount_overflow"}),
	}
}
