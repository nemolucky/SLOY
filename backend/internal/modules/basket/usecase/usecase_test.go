package usecase_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/repository"
	"github.com/nemolucky/SLOY/backend/internal/modules/basket/usecase"
)

var (
	account   = uuid.UUID{15: 1}
	x         = uuid.UUID{15: 2}
	y         = uuid.UUID{15: 3}
	rev       = uuid.UUID{15: 4}
	nextRev   = uuid.UUID{15: 5}
	errOutage = errors.New("dependency offline")
)

type repoStub struct {
	basket      domain.Basket
	getErr      error
	gets        int
	writes      []write
	result      repository.Mutation
	writeErr    error
	cleanup     repository.CleanupResult
	cleanupErr  error
	deletionErr error
	deleted     []uuid.UUID
	ordered     []uuid.UUID
}

type write struct {
	op        string
	account   uuid.UUID
	expected  *uuid.UUID
	candidate uuid.UUID
	product   uuid.UUID
	quantity  int
}

func (r *repoStub) Get(_ context.Context, id uuid.UUID) (domain.Basket, error) {
	if id != account {
		panic("unexpected account ID")
	}
	r.gets++
	return r.basket, r.getErr
}

func (r *repoStub) record(w write) (repository.Mutation, error) {
	r.writes = append(r.writes, w)
	return r.result, r.writeErr
}

func (r *repoStub) Add(_ context.Context, id uuid.UUID, expected *uuid.UUID, candidate, product uuid.UUID, qty int) (repository.Mutation, error) {
	return r.record(write{"add", id, expected, candidate, product, qty})
}

func (r *repoStub) SetQuantity(_ context.Context, id uuid.UUID, expected *uuid.UUID, candidate, product uuid.UUID, qty int) (repository.Mutation, error) {
	return r.record(write{"set", id, expected, candidate, product, qty})
}

func (r *repoStub) Remove(_ context.Context, id uuid.UUID, expected *uuid.UUID, candidate, product uuid.UUID) (repository.Mutation, error) {
	return r.record(write{"remove", id, expected, candidate, product, 0})
}

func (r *repoStub) Clear(_ context.Context, id uuid.UUID, expected *uuid.UUID) (repository.Mutation, error) {
	return r.record(write{op: "clear", account: id, expected: expected})
}

func (r *repoStub) ClearIfRevision(_ context.Context, id, revision uuid.UUID) (repository.CleanupResult, error) {
	if id != account {
		panic("unexpected account ID")
	}
	r.ordered = append(r.ordered, revision)
	return r.cleanup, r.cleanupErr
}

func (r *repoStub) Delete(_ context.Context, id uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	return r.deletionErr
}

type catalogReply struct {
	products []usecase.AvailableProduct
	err      error
}

type catalogStub struct {
	replies []catalogReply
	calls   [][]uuid.UUID
}

func (c *catalogStub) LookupAvailable(_ context.Context, ids []uuid.UUID) ([]usecase.AvailableProduct, error) {
	c.calls = append(c.calls, slices.Clone(ids))
	if len(c.calls) > len(c.replies) {
		panic("unexpected Catalog lookup")
	}
	reply := c.replies[len(c.calls)-1]
	return reply.products, reply.err
}

func available(id uuid.UUID, price int64) usecase.AvailableProduct {
	return usecase.AvailableProduct{ID: id, Title: "Cake", Unit: "piece", UnitPrice: price, MainImageID: uuid.UUID{15: 9}}
}

func products(values ...usecase.AvailableProduct) catalogReply {
	return catalogReply{products: values}
}

func stored(revision *uuid.UUID, items ...domain.Item) domain.Basket {
	return domain.Basket{Revision: revision, Items: items}
}

func one(revision *uuid.UUID, qty int) domain.Basket {
	return stored(revision, domain.Item{ProductID: x, Quantity: qty})
}

func assertError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func assertWrite(t *testing.T, r *repoStub, op string, expected *uuid.UUID, product uuid.UUID, qty int) {
	t.Helper()
	if len(r.writes) != 1 {
		t.Fatalf("writes = %v, want exactly one", r.writes)
	}
	got := r.writes[0]
	if got.op != op || got.account != account || !reflect.DeepEqual(got.expected, expected) || got.product != product || got.quantity != qty {
		t.Fatalf("unexpected mutation arguments: %+v", got)
	}
	if op != "clear" && (got.candidate == uuid.Nil || (expected != nil && got.candidate == *expected)) {
		t.Fatalf("invalid candidate revision: %v", got.candidate)
	}
}

func TestGet(t *testing.T) {
	for _, tt := range []struct {
		name     string
		basket   domain.Basket
		reply    []catalogReply
		getErr   error
		wantErr  error
		blockers []usecase.Blocker
		quantity int
		subtotal *int64
	}{
		{name: "empty", blockers: []usecase.Blocker{usecase.EmptyBasket}, subtotal: ptr(0)},
		{name: "one", basket: one(&rev, 2), reply: []catalogReply{products(available(x, 50))}, quantity: 2, subtotal: ptr(100)},
		{name: "two", basket: stored(&rev, domain.Item{ProductID: y, Quantity: 1}, domain.Item{ProductID: x, Quantity: 2}),
			reply: []catalogReply{products(available(y, 50), available(x, 20))}, quantity: 3, subtotal: ptr(90)},
		{name: "unavailable", basket: stored(&rev, domain.Item{ProductID: y, Quantity: 1}, domain.Item{ProductID: x, Quantity: 2}),
			reply: []catalogReply{products(available(x, 20))}, quantity: 3, blockers: []usecase.Blocker{usecase.UnavailableItems}},
		{name: "all unavailable", basket: one(&rev, 2), reply: []catalogReply{products()},
			quantity: 2, blockers: []usecase.Blocker{usecase.UnavailableItems}},
		{name: "Catalog failure", basket: one(&rev, 2), reply: []catalogReply{{err: errOutage}}, wantErr: usecase.ErrCatalogUnavailable},
		{name: "Redis failure", getErr: repository.ErrRedisUnavailable, wantErr: repository.ErrRedisUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repoStub{basket: tt.basket, getErr: tt.getErr}
			catalog := &catalogStub{replies: tt.reply}
			view, err := usecase.New(repo, catalog).Get(t.Context(), account)
			assertError(t, err, tt.wantErr)
			if repo.gets != 1 || len(repo.writes) != 0 || len(catalog.calls) != len(tt.reply) {
				t.Fatalf("gets=%d writes=%v Catalog=%v", repo.gets, repo.writes, catalog.calls)
			}
			if tt.wantErr != nil {
				if tt.wantErr == usecase.ErrCatalogUnavailable {
					assertError(t, err, errOutage)
				}
				return
			}
			if view.Items == nil || view.CheckoutBlockers == nil || view.TotalQuantity != tt.quantity ||
				!reflect.DeepEqual(view.SubtotalPrice, tt.subtotal) || !slices.Equal(view.CheckoutBlockers, tt.blockers) ||
				view.CanCheckout != (len(tt.blockers) == 0) || !reflect.DeepEqual(view.Revision, tt.basket.Revision) {
				t.Fatalf("unexpected view: %+v", view)
			}
			if len(view.Items) == 2 && (view.Items[0].ProductID != x || view.Items[1].ProductID != y) {
				t.Fatalf("items are not ordered: %+v", view.Items)
			}
			if len(catalog.calls) != 0 {
				ids := make([]uuid.UUID, 0, len(tt.basket.Items))
				for _, item := range tt.basket.Items {
					ids = append(ids, item.ProductID)
				}
				if !slices.Equal(catalog.calls[0], ids) {
					t.Fatalf("batch IDs %v, want %v", catalog.calls[0], ids)
				}
			}
			if slices.Contains(view.CheckoutBlockers, usecase.UnavailableItems) {
				item := view.Items[len(view.Items)-1]
				if item.IsAvailable || item.Title != nil || item.Unit != nil || item.UnitPrice != nil || item.ImageID != nil || item.TotalPrice != nil {
					t.Fatalf("unavailable item leaked metadata: %+v", item)
				}
			}
		})
	}
}

func ptr(value int64) *int64 { return &value }

func TestInvalidCatalogProjection(t *testing.T) {
	good := available(x, 1)
	for _, tt := range []struct {
		name    string
		product usecase.AvailableProduct
		extra   []usecase.AvailableProduct
	}{
		{name: "duplicate", product: good, extra: []usecase.AvailableProduct{good}},
		{name: "unexpected", product: available(uuid.New(), 1)},
		{name: "zero price", product: available(x, 0)},
		{name: "too large price", product: available(x, 1<<53)},
		{name: "bad unit", product: usecase.AvailableProduct{ID: x, Title: "Cake", UnitPrice: 1, Unit: "kg", MainImageID: good.MainImageID}},
		{name: "missing title", product: usecase.AvailableProduct{ID: x, UnitPrice: 1, Unit: "set", MainImageID: good.MainImageID}},
		{name: "missing image", product: usecase.AvailableProduct{ID: x, Title: "Cake", UnitPrice: 1, Unit: "set"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repoStub{basket: stored(&rev, domain.Item{ProductID: x, Quantity: 1}, domain.Item{ProductID: y, Quantity: 1})}
			catalog := &catalogStub{replies: []catalogReply{products(append([]usecase.AvailableProduct{tt.product}, tt.extra...)...)}}
			_, err := usecase.New(repo, catalog).Get(t.Context(), account)
			assertError(t, err, usecase.ErrInvalidProjection)
		})
	}
}

func TestAdd(t *testing.T) {
	good := products(available(x, 10))
	for _, tt := range []struct {
		name      string
		qty       int
		replies   []catalogReply
		writeErr  error
		wantErr   error
		write     bool
		committed bool
	}{
		{name: "success", qty: 2, replies: []catalogReply{good, good}, write: true},
		{name: "unavailable", qty: 2, replies: []catalogReply{products()}, wantErr: usecase.ErrProductUnavailable},
		{name: "invalid quantity", qty: 0, wantErr: domain.ErrInvalidQuantity},
		{name: "preflight outage", qty: 2, replies: []catalogReply{{err: errOutage}}, wantErr: usecase.ErrCatalogUnavailable},
		{name: "conflict", qty: 2, replies: []catalogReply{good}, write: true, writeErr: repository.ErrRevisionConflict, wantErr: repository.ErrRevisionConflict},
		{name: "distinct limit", qty: 2, replies: []catalogReply{good}, write: true, writeErr: repository.ErrProductLimit, wantErr: repository.ErrProductLimit},
		{name: "quantity limit", qty: 2, replies: []catalogReply{good}, write: true, writeErr: repository.ErrQuantityLimit, wantErr: repository.ErrQuantityLimit},
		{name: "unknown", qty: 2, replies: []catalogReply{good}, write: true, writeErr: repository.ErrMutationUnknown, wantErr: repository.ErrMutationUnknown},
		{name: "committed with enrichment failure", qty: 2, replies: []catalogReply{good, {err: errOutage}}, write: true, wantErr: usecase.ErrCatalogUnavailable, committed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repoStub{writeErr: tt.writeErr, result: repository.Mutation{Basket: one(&nextRev, 2), Changed: true}}
			catalog := &catalogStub{replies: tt.replies}
			view, err := usecase.New(repo, catalog).Add(t.Context(), account, &rev, x, tt.qty)
			assertError(t, err, tt.wantErr)
			if tt.write {
				assertWrite(t, repo, "add", &rev, x, tt.qty)
			} else if len(repo.writes) != 0 {
				t.Fatalf("unexpected writes: %v", repo.writes)
			}
			if repo.gets != 0 || len(catalog.calls) != len(tt.replies) {
				t.Fatalf("gets=%d Catalog calls=%v", repo.gets, catalog.calls)
			}
			var committed *usecase.CommittedError
			if errors.As(err, &committed) != tt.committed {
				t.Fatalf("unexpected committed state: %v", err)
			}
			if tt.committed {
				assertError(t, err, errOutage)
				if committed.Revision == nil || *committed.Revision != nextRev {
					t.Fatalf("committed revision = %v", committed.Revision)
				}
			}
			if err == nil && (view.Revision == nil || *view.Revision != nextRev || view.TotalQuantity != 2) {
				t.Fatalf("did not enrich atomic mutation snapshot: %+v", view)
			}
		})
	}
}

func TestSetQuantity(t *testing.T) {
	good := products(available(x, 10))
	for _, tt := range []struct {
		name     string
		qty      int
		current  domain.Basket
		replies  []catalogReply
		writeErr error
		wantErr  error
		write    bool
	}{
		{name: "increase", qty: 3, current: one(&rev, 2), replies: []catalogReply{good, good}, write: true},
		{name: "increase unavailable", qty: 3, current: one(&rev, 2), replies: []catalogReply{products()}, wantErr: usecase.ErrProductUnavailable},
		{name: "decrease unavailable", qty: 1, current: one(&rev, 2), replies: []catalogReply{products()}, write: true},
		{name: "same quantity", qty: 2, current: one(&rev, 2), replies: []catalogReply{good}, write: true},
		{name: "missing item", qty: 2, current: stored(&rev, domain.Item{ProductID: y, Quantity: 1}), wantErr: repository.ErrItemNotFound},
		{name: "invalid quantity", qty: 0, wantErr: domain.ErrInvalidQuantity},
		{name: "stale revision", qty: 2, current: one(&nextRev, 2), wantErr: repository.ErrRevisionConflict},
		{name: "mutation between Get and Set", qty: 3, current: one(&rev, 2), replies: []catalogReply{good}, write: true, writeErr: repository.ErrRevisionConflict, wantErr: repository.ErrRevisionConflict},
		{name: "atomic CAS also on no-op", qty: 2, current: one(&rev, 2), write: true, writeErr: repository.ErrRevisionConflict, wantErr: repository.ErrRevisionConflict},
		{name: "confirmed no-op with unavailable view", qty: 2, current: one(&rev, 2), replies: []catalogReply{{err: errOutage}}, write: true, wantErr: usecase.ErrCatalogUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			changed := tt.qty != 2
			snapshot := one(&rev, tt.qty)
			if changed {
				snapshot.Revision = &nextRev
			}
			repo := &repoStub{basket: tt.current, writeErr: tt.writeErr, result: repository.Mutation{Basket: snapshot, Changed: changed}}
			catalog := &catalogStub{replies: tt.replies}
			view, err := usecase.New(repo, catalog).SetQuantity(t.Context(), account, &rev, x, tt.qty)
			assertError(t, err, tt.wantErr)
			if tt.write {
				assertWrite(t, repo, "set", &rev, x, tt.qty)
			} else if len(repo.writes) != 0 {
				t.Fatalf("unexpected writes: %v", repo.writes)
			}
			wantGets := 1
			if tt.qty == 0 {
				wantGets = 0
			}
			if repo.gets != wantGets || len(catalog.calls) != len(tt.replies) {
				t.Fatalf("gets=%d Catalog calls=%v", repo.gets, catalog.calls)
			}
			var committed *usecase.CommittedError
			if errors.As(err, &committed) {
				t.Fatalf("unexpected committed error: %v", err)
			}
			if err == nil && (!reflect.DeepEqual(view.Revision, snapshot.Revision) || view.TotalQuantity != tt.qty) {
				t.Fatalf("unexpected mutation view: %+v", view)
			}
		})
	}
}

func TestRemoveAndClear(t *testing.T) {
	for _, tt := range []struct {
		name     string
		op       string
		expected *uuid.UUID
		result   repository.Mutation
		replies  []catalogReply
		writeErr error
	}{
		{name: "remove available", op: "remove", expected: &rev, result: repository.Mutation{Changed: true, Basket: stored(&nextRev, domain.Item{ProductID: y, Quantity: 1})}, replies: []catalogReply{products(available(y, 20))}},
		{name: "remove with unavailable remaining", op: "remove", expected: &rev, result: repository.Mutation{Changed: true, Basket: stored(&nextRev, domain.Item{ProductID: y, Quantity: 1})}, replies: []catalogReply{products()}},
		{name: "remove missing", op: "remove", expected: &rev, result: repository.Mutation{Basket: stored(&rev, domain.Item{ProductID: y, Quantity: 1})}, replies: []catalogReply{products()}},
		{name: "remove last", op: "remove", expected: &rev, result: repository.Mutation{Changed: true}},
		{name: "remove conflict", op: "remove", expected: &rev, writeErr: repository.ErrRevisionConflict},
		{name: "clear nonempty", op: "clear", expected: &rev, result: repository.Mutation{Changed: true}},
		{name: "clear empty", op: "clear"},
		{name: "clear conflict", op: "clear", expected: &rev, writeErr: repository.ErrRevisionConflict},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repoStub{result: tt.result, writeErr: tt.writeErr}
			catalog := &catalogStub{replies: tt.replies}
			u := usecase.New(repo, catalog)
			var view usecase.View
			var err error
			if tt.op == "remove" {
				view, err = u.Remove(t.Context(), account, tt.expected, x)
				assertWrite(t, repo, "remove", tt.expected, x, 0)
			} else {
				view, err = u.Clear(t.Context(), account, tt.expected)
				assertWrite(t, repo, "clear", tt.expected, uuid.Nil, 0)
			}
			assertError(t, err, tt.writeErr)
			if repo.gets != 0 || len(repo.deleted) != 0 || len(catalog.calls) != len(tt.replies) {
				t.Fatalf("unexpected calls: gets=%d deletes=%v Catalog=%v", repo.gets, repo.deleted, catalog.calls)
			}
			if len(catalog.calls) > 0 && !slices.Equal(catalog.calls[0], []uuid.UUID{y}) {
				t.Fatalf("Catalog called for removed product: %v", catalog.calls)
			}
			if err == nil && (!reflect.DeepEqual(view.Revision, tt.result.Basket.Revision) || view.TotalQuantity != tt.result.Basket.TotalQuantity()) {
				t.Fatalf("unexpected mutation view: %+v", view)
			}
		})
	}
}

func TestCheckoutSnapshotAndCleanup(t *testing.T) {
	repo := &repoStub{basket: one(&rev, 2)}
	u := usecase.New(repo, &catalogStub{})
	snapshot, err := u.GetSnapshot(t.Context(), account, rev)
	assertError(t, err, nil)
	repo.basket.Items[0].Quantity = 9
	if snapshot.AccountID != account || snapshot.Revision != rev || snapshot.Items[0].ProductID != x || snapshot.Items[0].Quantity != 2 {
		t.Fatalf("snapshot not independent: %+v", snapshot)
	}
	_, err = u.GetSnapshot(t.Context(), account, nextRev)
	assertError(t, err, repository.ErrRevisionConflict)
	repo.basket = domain.Basket{}
	_, err = u.GetSnapshot(t.Context(), account, rev)
	assertError(t, err, usecase.ErrEmptyBasket)
	for _, want := range []repository.CleanupResult{repository.Cleared, repository.AlreadyEmpty, repository.RevisionMismatch} {
		repo.cleanup = want
		got, err := u.ClearIfRevision(t.Context(), account, rev)
		assertError(t, err, nil)
		if got != want {
			t.Fatalf("cleanup = %v, want %v", got, want)
		}
	}
	repo.cleanup = 0
	repo.cleanupErr = repository.ErrRedisUnavailable
	_, err = u.ClearIfRevision(t.Context(), account, rev)
	assertError(t, err, repository.ErrRedisUnavailable)
	if !slices.Equal(repo.ordered, []uuid.UUID{rev, rev, rev, rev}) || len(repo.deleted) != 0 {
		t.Fatalf("unexpected cleanup arguments: %v, %v", repo.ordered, repo.deleted)
	}
	assertError(t, u.DeleteAnonymizedAccountBasket(t.Context(), account), nil)
	repo.deletionErr = errOutage
	assertError(t, u.DeleteAnonymizedAccountBasket(t.Context(), account), errOutage)
	if !slices.Equal(repo.deleted, []uuid.UUID{account, account}) || len(repo.writes) != 0 {
		t.Fatalf("unexpected delete calls: %v; writes=%v", repo.deleted, repo.writes)
	}
}

func TestViewOverflowAndBlockerOrder(t *testing.T) {
	const maxPrice = 1<<53 - 1
	for _, tt := range []struct {
		name     string
		items    []domain.Item
		products []usecase.AvailableProduct
		blockers []usecase.Blocker
		line     *int64
		subtotal *int64
	}{
		{name: "exact bound", items: []domain.Item{{ProductID: x, Quantity: 1}}, products: []usecase.AvailableProduct{available(x, maxPrice)}, line: ptr(maxPrice), subtotal: ptr(maxPrice)},
		{name: "line overflow with unavailable", items: []domain.Item{{ProductID: x, Quantity: 2}, {ProductID: y, Quantity: 1}},
			products: []usecase.AvailableProduct{available(x, maxPrice)}, blockers: []usecase.Blocker{usecase.UnavailableItems, usecase.AmountOverflow}},
		{name: "subtotal overflow", items: []domain.Item{{ProductID: x, Quantity: 1}, {ProductID: y, Quantity: 1}},
			products: []usecase.AvailableProduct{available(x, maxPrice), available(y, 1)}, blockers: []usecase.Blocker{usecase.AmountOverflow}, line: ptr(maxPrice)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			u := usecase.New(&repoStub{basket: stored(&rev, tt.items...)}, &catalogStub{replies: []catalogReply{products(tt.products...)}})
			view, err := u.Get(t.Context(), account)
			assertError(t, err, nil)
			if !slices.Equal(view.CheckoutBlockers, tt.blockers) || !reflect.DeepEqual(view.SubtotalPrice, tt.subtotal) ||
				!reflect.DeepEqual(view.Items[0].TotalPrice, tt.line) || view.CanCheckout != (len(tt.blockers) == 0) ||
				view.Items[0].UnitPrice == nil || *view.Items[0].UnitPrice != maxPrice {
				t.Fatalf("unexpected monetary view: %+v, items: %+v", view, view.Items)
			}
		})
	}
}

func TestRejectInvalidArgumentsBeforeIO(t *testing.T) {
	repo := &repoStub{}
	catalog := &catalogStub{}
	u := usecase.New(repo, catalog)
	ctx := t.Context()
	nilRevision := uuid.Nil
	_, err := u.Get(ctx, uuid.Nil)
	assertError(t, err, usecase.ErrInvalidArguments)
	_, err = u.Add(ctx, account, &nilRevision, x, 1)
	assertError(t, err, usecase.ErrInvalidArguments)
	_, err = u.Add(ctx, account, nil, uuid.Nil, 1)
	assertError(t, err, domain.ErrInvalidProductID)
	_, err = u.SetQuantity(ctx, account, &rev, x, 100)
	assertError(t, err, domain.ErrInvalidQuantity)
	_, err = u.Remove(ctx, account, &rev, uuid.Nil)
	assertError(t, err, domain.ErrInvalidProductID)
	_, err = u.Clear(ctx, account, &nilRevision)
	assertError(t, err, usecase.ErrInvalidArguments)
	_, err = u.GetSnapshot(ctx, account, uuid.Nil)
	assertError(t, err, usecase.ErrInvalidArguments)
	_, err = u.ClearIfRevision(ctx, account, uuid.Nil)
	assertError(t, err, usecase.ErrInvalidArguments)
	assertError(t, u.DeleteAnonymizedAccountBasket(ctx, uuid.Nil), usecase.ErrInvalidArguments)
	if repo.gets != 0 || len(repo.writes) != 0 || len(repo.deleted) != 0 || len(repo.ordered) != 0 || len(catalog.calls) != 0 {
		t.Fatal("invalid input reached a dependency")
	}
}
