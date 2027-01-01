-- Append after catalog/repository/sql/category_tree.sql and visible_products.sql.
-- Reports identifiers and sizes only. No row is modified or locked for writing.
SELECT p.id, octet_length(p.title) AS raw_bytes, char_length(p.title) AS raw_runes
FROM visible_products AS v
JOIN catalog.products AS p ON p.id = v.id
WHERE octet_length(p.title) > 800 OR char_length(p.title) > 200
ORDER BY p.id;
