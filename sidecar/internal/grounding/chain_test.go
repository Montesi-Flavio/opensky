package grounding

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type fakeGrounder struct {
	name   string
	result Result
	err    error
	calls  *[]string
}

func (f fakeGrounder) Name() string { return f.name }

func (f fakeGrounder) Locate(context.Context, Request) (Result, error) {
	*f.calls = append(*f.calls, f.name)
	return f.result, f.err
}

func TestChainTriesInOrderUntilFound(t *testing.T) {
	var calls []string
	g := Chain(
		nil,
		fakeGrounder{name: "uia", err: fmt.Errorf("%w: nope", ErrNotFound), calls: &calls},
		fakeGrounder{name: "ocr", result: Result{NormX: 7, Label: "ocr"}, calls: &calls},
		fakeGrounder{name: "vision", result: Result{NormX: 9}, calls: &calls},
	)
	got, err := g.Locate(context.Background(), Request{Query: "Pausa"})
	if err != nil || got.Label != "ocr" {
		t.Fatalf("Locate = %+v, %v", got, err)
	}
	if fmt.Sprint(calls) != "[uia ocr]" {
		t.Fatalf("calls = %v", calls)
	}
	if Names(g) != "uia → ocr → vision" {
		t.Fatalf("Names = %q", Names(g))
	}
}

func TestChainPrefersAmbiguityOverNotFound(t *testing.T) {
	var calls []string
	other := errors.New("http 500")
	g := Chain(
		fakeGrounder{name: "a", err: fmt.Errorf("%w: x", ErrNotFound), calls: &calls},
		fakeGrounder{name: "b", err: fmt.Errorf("%w: 2 places", ErrLowConfidence), calls: &calls},
		fakeGrounder{name: "c", err: other, calls: &calls},
	)
	if _, err := g.Locate(context.Background(), Request{}); !errors.Is(err, ErrLowConfidence) {
		t.Fatalf("err = %v, want low confidence", err)
	}
	g = Chain(
		fakeGrounder{name: "a", err: other, calls: &calls},
		fakeGrounder{name: "b", err: fmt.Errorf("%w: x", ErrNotFound), calls: &calls},
	)
	if _, err := g.Locate(context.Background(), Request{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestChainSimplifies(t *testing.T) {
	if Chain() != nil || Chain(nil, nil) != nil {
		t.Fatal("empty chain must be nil")
	}
	var calls []string
	single := fakeGrounder{name: "only", calls: &calls}
	if _, ok := Chain(nil, single).(fakeGrounder); !ok {
		t.Fatal("a single grounder must be returned as is")
	}
}

func TestChainStopsWhenContextEnds(t *testing.T) {
	var calls []string
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g := Chain(
		fakeGrounder{name: "a", err: ErrNotFound, calls: &calls},
		fakeGrounder{name: "b", calls: &calls},
	)
	if _, err := g.Locate(ctx, Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls = %v", calls)
	}
}
