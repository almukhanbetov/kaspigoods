-- KASPIGOODS: блокировка дерева категорий на уровне оператора.
-- Row-level BEFORE триггер (00007) срабатывает уже после блокировки строки, поэтому две транзакции,
-- встречно переносящие X под Y и Y под X, могли попасть в deadlock (40P01) вместо понятной ошибки
-- CATEGORY_CYCLE. BEFORE STATEMENT триггер берёт advisory lock до обработки строк: изменения
-- структуры дерева сериализуются, вторая транзакция видит результат первой и получает categories_no_cycle.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION categories_tree_lock() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(hashtext('kaspigoods.category_tree'));
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER categories_tree_lock
  BEFORE INSERT OR UPDATE OF parent_id OR DELETE ON categories
  FOR EACH STATEMENT EXECUTE FUNCTION categories_tree_lock();

GRANT EXECUTE ON FUNCTION categories_tree_lock() TO kaspigoods_api, kaspigoods_importer;

-- +goose Down
DROP TRIGGER categories_tree_lock ON categories;
DROP FUNCTION categories_tree_lock();
