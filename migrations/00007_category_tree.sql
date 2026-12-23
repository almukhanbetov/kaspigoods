-- KASPIGOODS: дерево категорий — closure table, защита от циклов, level/is_leaf, проверка целостности.

-- +goose Up

-- BEFORE: блокировка дерева, проверка цикла, вычисление level
-- +goose StatementBegin
CREATE FUNCTION categories_tree_before() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  parent_level smallint;
BEGIN
  -- сериализуем изменения структуры дерева: параллельные перемещения не создадут цикл
  PERFORM pg_advisory_xact_lock(hashtext('kaspigoods.category_tree'));

  IF NEW.parent_id IS NULL THEN
    NEW.level := 0;
    RETURN NEW;
  END IF;

  IF TG_OP = 'UPDATE' AND EXISTS (
       SELECT 1 FROM category_closure
       WHERE ancestor_id = NEW.id AND descendant_id = NEW.parent_id) THEN
    RAISE EXCEPTION USING
      ERRCODE = 'check_violation',
      CONSTRAINT = 'categories_no_cycle',
      MESSAGE = format('CATEGORY_CYCLE: category %s cannot be placed under %s (it is its own descendant)', NEW.id, NEW.parent_id);
  END IF;

  SELECT level INTO parent_level FROM categories WHERE id = NEW.parent_id;
  IF FOUND THEN
    NEW.level := parent_level + 1;
  ELSE
    NEW.level := 1;  -- несуществующий родитель: запись отклонит FK
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- AFTER INSERT: пути в closure, родитель перестаёт быть листом
-- +goose StatementBegin
CREATE FUNCTION categories_tree_after_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO category_closure (ancestor_id, descendant_id, depth)
  SELECT NEW.id, NEW.id, 0
  UNION ALL
  SELECT ancestor_id, NEW.id, depth + 1 FROM category_closure WHERE descendant_id = NEW.parent_id;

  IF NEW.parent_id IS NOT NULL THEN
    UPDATE categories SET is_leaf = false WHERE id = NEW.parent_id AND is_leaf;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- AFTER UPDATE OF parent_id: перенос поддерева
-- +goose StatementBegin
CREATE FUNCTION categories_tree_after_move() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- 1. убрать пути от прежних внешних предков к узлам поддерева
  DELETE FROM category_closure c
  USING category_closure sub
  WHERE sub.ancestor_id = NEW.id
    AND c.descendant_id = sub.descendant_id
    AND c.ancestor_id NOT IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = NEW.id);

  -- 2. новые пути: (предки нового родителя) × (поддерево)
  INSERT INTO category_closure (ancestor_id, descendant_id, depth)
  SELECT sup.ancestor_id, sub.descendant_id, sup.depth + sub.depth + 1
  FROM category_closure sup
  JOIN category_closure sub ON sub.ancestor_id = NEW.id
  WHERE sup.descendant_id = NEW.parent_id;

  -- 3. уровни поддерева
  UPDATE categories c SET level = NEW.level + cc.depth
  FROM category_closure cc
  WHERE cc.ancestor_id = NEW.id AND cc.depth > 0 AND c.id = cc.descendant_id
    AND c.level <> NEW.level + cc.depth;

  -- 4. признаки листа у старого и нового родителя
  IF OLD.parent_id IS NOT NULL THEN
    UPDATE categories SET is_leaf = NOT EXISTS (SELECT 1 FROM categories ch WHERE ch.parent_id = OLD.parent_id)
    WHERE id = OLD.parent_id;
  END IF;
  IF NEW.parent_id IS NOT NULL THEN
    UPDATE categories SET is_leaf = false WHERE id = NEW.parent_id AND is_leaf;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION categories_tree_after_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.parent_id IS NOT NULL THEN
    UPDATE categories SET is_leaf = NOT EXISTS (SELECT 1 FROM categories ch WHERE ch.parent_id = OLD.parent_id)
    WHERE id = OLD.parent_id;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER categories_tree_before
  BEFORE INSERT OR UPDATE OF parent_id ON categories
  FOR EACH ROW EXECUTE FUNCTION categories_tree_before();
CREATE TRIGGER categories_tree_after_insert
  AFTER INSERT ON categories
  FOR EACH ROW EXECUTE FUNCTION categories_tree_after_insert();
CREATE TRIGGER categories_tree_after_move
  AFTER UPDATE OF parent_id ON categories
  FOR EACH ROW WHEN (OLD.parent_id IS DISTINCT FROM NEW.parent_id)
  EXECUTE FUNCTION categories_tree_after_move();
CREATE TRIGGER categories_tree_after_delete
  AFTER DELETE ON categories
  FOR EACH ROW EXECUTE FUNCTION categories_tree_after_delete();

-- Сверка closure, level и is_leaf с эталоном, построенным Recursive CTE по parent_id.
-- Пустой результат = дерево согласовано.
-- +goose StatementBegin
CREATE FUNCTION catalog_check_closure()
RETURNS TABLE (ancestor_id bigint, descendant_id bigint, expected integer, actual integer, problem text)
LANGUAGE sql STABLE AS $$
  WITH RECURSIVE paths (ancestor_id, descendant_id, depth) AS (
    SELECT id, id, 0 FROM categories
    UNION ALL
    SELECT p.ancestor_id, c.id, p.depth + 1
    FROM paths p JOIN categories c ON c.parent_id = p.descendant_id
  ) CYCLE descendant_id SET is_cycle USING visited
  SELECT coalesce(e.ancestor_id, a.ancestor_id), coalesce(e.descendant_id, a.descendant_id),
         e.depth, a.depth::int,
         CASE WHEN e.ancestor_id IS NULL THEN 'extra_in_closure'
              WHEN a.ancestor_id IS NULL THEN 'missing_in_closure'
              ELSE 'depth_mismatch' END
  FROM (SELECT * FROM paths WHERE NOT is_cycle) e
  FULL JOIN category_closure a ON a.ancestor_id = e.ancestor_id AND a.descendant_id = e.descendant_id
  WHERE e.ancestor_id IS NULL OR a.ancestor_id IS NULL OR e.depth <> a.depth
  UNION ALL
  SELECT c.id, c.id, d.max_depth, c.level::int, 'level_mismatch'
  FROM categories c
  JOIN (SELECT cc.descendant_id, max(cc.depth)::int AS max_depth FROM category_closure cc GROUP BY 1) d
    ON d.descendant_id = c.id
  WHERE d.max_depth <> c.level
  UNION ALL
  SELECT c.id, c.id, (NOT EXISTS (SELECT 1 FROM categories ch WHERE ch.parent_id = c.id))::int, c.is_leaf::int, 'leaf_flag_mismatch'
  FROM categories c
  WHERE c.is_leaf <> NOT EXISTS (SELECT 1 FROM categories ch WHERE ch.parent_id = c.id)
$$;
-- +goose StatementEnd

-- Служебный корневой узел для категорий из плоских классификаторов (Kaspi), ещё не размещённых в дереве.
INSERT INTO categories (code, slug, is_active, is_system, placement_status, sort_order, data_source_id)
SELECT 'system.unplaced.kaspi', 'unplaced-kaspi', false, true, 'confirmed', 100000, id
FROM data_sources WHERE code = 'system';

INSERT INTO category_translations (category_id, locale, name, translation_method, translation_provider, translated_from, data_source_id)
SELECT c.id, t.locale, t.name, t.method, t.provider, t.src, c.data_source_id
FROM categories c,
     (VALUES ('ru', 'Неразмещённые категории Kaspi',       'source',  NULL,            NULL),
             ('kk', 'Орналастырылмаған Kaspi санаттары',   'machine', 'kaspigoods-dev', 'ru'),
             ('en', 'Unplaced Kaspi categories',           'machine', 'kaspigoods-dev', 'ru')) AS t(locale, name, method, provider, src)
WHERE c.code = 'system.unplaced.kaspi';

-- +goose Down
DELETE FROM categories WHERE code = 'system.unplaced.kaspi';
DROP FUNCTION catalog_check_closure();
DROP TRIGGER categories_tree_after_delete ON categories;
DROP TRIGGER categories_tree_after_move ON categories;
DROP TRIGGER categories_tree_after_insert ON categories;
DROP TRIGGER categories_tree_before ON categories;
DROP FUNCTION categories_tree_after_delete();
DROP FUNCTION categories_tree_after_move();
DROP FUNCTION categories_tree_after_insert();
DROP FUNCTION categories_tree_before();
