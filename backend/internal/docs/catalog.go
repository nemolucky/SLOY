package docs

import "strings"

const catalogExampleID = "30000000-0000-4000-8000-000000000001"

func catalogPaths() object {
	paths := object{}
	for _, route := range []struct {
		method, path, id, summary, success, schema, body, query, errors string
	}{
		{"get", "/catalog/categories", "catalogCategories", "Получить публичное дерево", "200", "CategoryTree", "", "", "400"},
		{"get", "/catalog/products", "catalogProducts", "Получить публичный список товаров", "200", "ProductPage", "", "products", "400"},
		{"get", "/catalog/products/{id}", "catalogProduct", "Получить опубликованный товар", "200", "ProductDetails", "", "", "400 404"},
		{"get", "/admin/catalog/categories", "catalogAdminCategories", "Получить полное дерево", "200", "AdminCategoryTree", "", "", "400"},
		{"post", "/admin/catalog/categories", "catalogAdminCreateCategory", "Создать категорию", "201", "AdminCategoryNode", "CreateCategory", "", "400 404 409 413 415"},
		{"patch", "/admin/catalog/categories/{id}", "catalogAdminUpdateCategory", "Изменить категорию", "200", "AdminCategoryNode", "PatchCategory", "", "400 404 409 413 415"},
		{"get", "/admin/catalog/products", "catalogAdminProducts", "Получить административный список товаров", "200", "AdminProductPage", "", "adminProducts", "400"},
		{"get", "/admin/catalog/products/{id}", "catalogAdminProduct", "Получить товар для администратора", "200", "AdminProductDetails", "", "", "400 404"},
		{"post", "/admin/catalog/products", "catalogAdminCreateProduct", "Создать неактивный товар", "201", "AdminProductDetails", "CreateProduct", "", "400 404 409 413 415"},
		{"patch", "/admin/catalog/products/{id}", "catalogAdminUpdateProduct", "Изменить товар", "200", "AdminProductDetails", "PatchProduct", "", "400 404 409 413 415"},
		{"get", "/admin/catalog/images", "catalogAdminImages", "Получить готовые публичные изображения", "200", "AdminImagePage", "", "images", "400"},
		{"post", "/admin/catalog/images", "catalogAdminUploadImage", "Загрузить публичное изображение", "201", "UploadedImage", "multipart", "", "400 408 413 415 429"},
		{"delete", "/admin/catalog/images/{id}", "catalogAdminDeleteImage", "Логически удалить изображение без ссылок", "204", "", "", "", "400 404 409"},
	} {
		tag := "Catalog"
		sec := []object{}
		params := []object{}
		errors := append(strings.Fields(route.errors), "500", "503")
		description := "Публичная проекция доступна без авторизации. Cache-Control: no-store."
		if strings.HasPrefix(route.path, "/admin/") {
			tag = "Admin Catalog"
			sec = []object{{"accessCookie": []string{}}}
			errors = append(errors, "401", "403")
			description = "Требуется активная сессия с ролью admin. Cache-Control: no-store."
			if route.method != "get" {
				sec[0]["csrfToken"] = []string{}
				params = append(params, ref("parameters", "Origin"), ref("parameters", "Referer"))
				description += " Требуется доверенный Origin либо Referer по правилам middleware и X-CSRF-Token."
			}
		}
		if strings.HasSuffix(route.path, "/{id}") {
			params = append(params, object{"name": "id", "in": "path", "required": true, "schema": catalogUUID()})
		}
		if route.query != "" {
			params = append(params, catalogQuery(route.query)...)
		}
		success := emptyResponse("Операция завершена. Тело отсутствует.", "")
		if route.schema != "" {
			success = jsonResponse("Успешный ответ.", route.schema, "")
		}
		result := responses(route.success, success, errors...)
		for status, name := range map[string]string{"404": "CatalogNotFound", "409": "CatalogConflict", "408": "CatalogReadTimeout", "413": "CatalogPayloadTooLarge", "429": "CatalogUploadBusy", "400": "CatalogBadRequest", "415": "CatalogUnsupportedMediaType"} {
			if _, ok := result[status]; ok {
				result[status] = ref("responses", name)
			}
		}
		if route.body == "CreateProduct" {
			success["headers"].(object)["Location"] = object{"description": "Относительный URI созданного товара в admin API.", "schema": object{"type": "string"}}
		}
		op := operation(tag, route.id, route.summary, sec, result)
		if len(params) > 0 {
			op["parameters"] = params
		}
		switch route.body {
		case "multipart":
			description += " JPEG, PNG или WebP. Один файл; лимит по умолчанию 5242880 байт, настраивается IMAGES_MAX_SIZE_BYTES. Бинарная выдача через GET /api/v1/images/{id}."
			op["requestBody"] = object{"required": true, "content": object{"multipart/form-data": object{"schema": catalogObject(object{
				"file": object{"type": "string", "format": "binary", "description": "JPEG, PNG или WebP. Исходное имя не сохраняется."},
			}, "file")}}}
			success["links"] = object{"readImage": object{"operationId": "imagesGet", "parameters": object{"id": "$response.body#/id"}}}
		case "":
		default:
			op["requestBody"] = jsonRequest(route.body)
			description += " UTF-8 JSON, максимум 65536 байт."
			if route.body == "PatchProduct" {
				description += " Пропуск сохраняет поле. null очищает только nullable. Пустые массивы очищают связи, порядок image_ids задаёт позиции. Объект nutrition изменяет только переданные значения."
				op["requestBody"].(object)["content"].(object)["application/json"].(object)["examples"] = catalogPatchExamples()
			}
		}
		op["description"] = description
		path := "/api/v1" + route.path
		if paths[path] == nil {
			paths[path] = object{}
		}
		paths[path].(object)[route.method] = op
	}
	return paths
}

func catalogQuery(kind string) []object {
	parameter := func(name string, schema object) object { return object{"name": name, "in": "query", "schema": schema} }
	offset, limit := catalogInt(0, 10000), catalogInt(1, 100)
	offset["default"], limit["default"] = 0, 20
	params := []object{parameter("offset", offset), parameter("limit", limit)}
	if kind == "images" {
		return append(params, parameter("unused_only", object{"type": "boolean"}))
	}
	params = append(params, parameter("category_id", catalogUUID()), parameter("q", object{"type": "string", "maxLength": 200}),
		parameter("sort", object{"type": "string", "enum": []string{"newest", "title_asc", "title_desc", "price_asc", "price_desc"}, "default": "newest"}))
	if kind == "adminProducts" {
		params = append(params, parameter("is_active", object{"type": "boolean"}))
	}
	return params
}
func catalogPatchExamples() object {
	examples := object{}
	for key, value := range map[string]object{
		"activate": {"is_active": true, "category_ids": []string{catalogExampleID}, "image_ids": []string{catalogExampleID}},
		"price":    {"price": 250000}, "clearDescription": {"description": nil}, "categories": {"category_ids": []string{catalogExampleID}},
		"reorder":    {"image_ids": []string{catalogExampleID, "30000000-0000-4000-8000-000000000002"}},
		"nutrition":  {"nutrition": object{"calories": "320.50", "protein": nil}},
		"deactivate": {"is_active": false, "category_ids": []string{}, "image_ids": []string{}},
	} {
		examples[key] = object{"value": value}
	}
	return examples
}
