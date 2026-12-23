package tests

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func closureProblems(t *testing.T, pool *pgxpool.Pool) int64 {
	return scalar[int64](t, pool, `SELECT count(*) FROM catalog_check_closure()`)
}

func TestTree_ClosureLevelsLeaves(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	a := f.category("t.a", 0)
	b := f.category("t.a.b", a)
	c := f.category("t.a.b.c", b)
	d := f.category("t.d", 0)

	require.EqualValues(t, 2, scalar[int16](t, pool, `SELECT level FROM categories WHERE id = $1`, c))
	require.False(t, scalar[bool](t, pool, `SELECT is_leaf FROM categories WHERE id = $1`, a))
	require.True(t, scalar[bool](t, pool, `SELECT is_leaf FROM categories WHERE id = $1`, c))
	// предки C: C(0), B(1), A(2)
	require.EqualValues(t, 3, scalar[int64](t, pool, `SELECT count(*) FROM category_closure WHERE descendant_id = $1`, c))
	require.EqualValues(t, 2, scalar[int16](t, pool, `SELECT depth FROM category_closure WHERE ancestor_id = $1 AND descendant_id = $2`, a, c))

	// перенос поддерева B под D
	exec(t, pool, `UPDATE categories SET parent_id = $1 WHERE id = $2`, d, b)
	require.EqualValues(t, 2, scalar[int16](t, pool, `SELECT level FROM categories WHERE id = $1`, c))
	require.True(t, scalar[bool](t, pool, `SELECT is_leaf FROM categories WHERE id = $1`, a), "A lost its only child")
	require.False(t, scalar[bool](t, pool, `SELECT is_leaf FROM categories WHERE id = $1`, d))
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM category_closure WHERE ancestor_id = $1 AND descendant_id = $2`, a, c))
	require.Zero(t, closureProblems(t, pool))

	// перенос в корень
	exec(t, pool, `UPDATE categories SET parent_id = NULL WHERE id = $1`, b)
	require.EqualValues(t, 0, scalar[int16](t, pool, `SELECT level FROM categories WHERE id = $1`, b))
	require.EqualValues(t, 1, scalar[int16](t, pool, `SELECT level FROM categories WHERE id = $1`, c))
	require.Zero(t, closureProblems(t, pool))

	// удаление: родителя с потомками удалить нельзя; удаление листа возвращает родителю is_leaf
	requireSQLState(t, tryExec(pool, `DELETE FROM categories WHERE id = $1`, b), "23503")
	exec(t, pool, `DELETE FROM categories WHERE id = $1`, c)
	require.True(t, scalar[bool](t, pool, `SELECT is_leaf FROM categories WHERE id = $1`, b))
	require.Zero(t, closureProblems(t, pool))
}

func TestTree_CycleRejected(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	a := f.category("c.a", 0)
	b := f.category("c.a.b", a)
	c := f.category("c.a.b.c", b)

	requireConstraint(t, tryExec(pool, `UPDATE categories SET parent_id = $1 WHERE id = $2`, c, a), "categories_no_cycle")
	requireConstraint(t, tryExec(pool, `UPDATE categories SET parent_id = $1 WHERE id = $2`, b, b), "categories_no_cycle")
	requireConstraint(t, tryExec(pool, `UPDATE categories SET parent_id = $1 WHERE id = $2`, c, b), "categories_no_cycle")
	// после отклонённых попыток дерево не изменилось
	require.Zero(t, closureProblems(t, pool))
	require.EqualValues(t, a, scalar[int64](t, pool, `SELECT parent_id FROM categories WHERE id = $1`, b))
}

// Две параллельные транзакции пытаются создать цикл X→Y и Y→X. Advisory lock сериализует их:
// одна проходит, вторая отклоняется.
func TestTree_ConcurrentCycleRejected(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	root := f.category("cc.root", 0)
	x := f.category("cc.x", root)
	y := f.category("cc.y", root)
	ctx := context.Background()

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	move := func(i int, child, parent int64) {
		defer wg.Done()
		<-start
		errs[i] = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE categories SET parent_id = $1 WHERE id = $2`, parent, child)
			return err
		})
	}
	wg.Add(2)
	go move(0, x, y)
	go move(1, y, x)
	close(start)
	wg.Wait()

	failed := 0
	for _, err := range errs {
		if err != nil {
			requireConstraint(t, err, "categories_no_cycle")
			failed++
		}
	}
	require.Equal(t, 1, failed, "exactly one move must be rejected")
	require.Zero(t, closureProblems(t, pool))
}

// Случайное дерево из 300 узлов и 150 случайных переносов: closure всегда совпадает с Recursive CTE.
func TestTree_RandomTreeMatchesRecursiveCTE(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	r := rand.New(rand.NewPCG(42, 7))
	ids := []int64{}
	for i := 0; i < 300; i++ {
		var parent int64
		if len(ids) > 0 && r.IntN(10) > 0 {
			parent = ids[r.IntN(len(ids))]
		}
		ids = append(ids, f.category(fmt.Sprintf("r.n%d", i), parent))
	}
	moved, rejected := 0, 0
	for i := 0; i < 150; i++ {
		child, parent := ids[r.IntN(len(ids))], ids[r.IntN(len(ids))]
		if err := tryExec(pool, `UPDATE categories SET parent_id = $1 WHERE id = $2`, parent, child); err != nil {
			requireConstraint(t, err, "categories_no_cycle")
			rejected++
			continue
		}
		moved++
	}
	t.Logf("moves applied=%d rejected as cycles=%d", moved, rejected)
	require.Zero(t, closureProblems(t, pool))

	// эталон: число пар предок-потомок по Recursive CTE = размер closure
	cte := scalar[int64](t, pool, `
	  WITH RECURSIVE p AS (SELECT id a, id d FROM categories UNION ALL
	                       SELECT p.a, c.id FROM p JOIN categories c ON c.parent_id = p.d)
	  SELECT count(*) FROM p`)
	require.Equal(t, cte, scalar[int64](t, pool, `SELECT count(*) FROM category_closure`))
}

func TestTree_SystemNodeForUnplacedKaspiCategories(t *testing.T) {
	pool := newDB(t)
	require.True(t, scalar[bool](t, pool, `SELECT is_system AND NOT is_active FROM categories WHERE code = 'system.unplaced.kaspi'`))
	require.EqualValues(t, 3, scalar[int64](t, pool, `SELECT count(*) FROM category_translations t
	   JOIN categories c ON c.id = t.category_id WHERE c.code = 'system.unplaced.kaspi'`))
}
