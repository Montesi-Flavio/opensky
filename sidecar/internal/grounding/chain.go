package grounding

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// chain tries grounders in order and returns the first answer.
type chain []Grounder

// Chain composes grounders: each is tried in order until one locates the
// target. Nil grounders are dropped; it returns nil when none is left.
//
// When all fail, the error is the most useful one for the model: an ambiguous
// or low-confidence answer first (the target exists but needs a better query),
// then "not found", then the last other failure.
func Chain(grounders ...Grounder) Grounder {
	var out chain
	for _, g := range grounders {
		if g != nil {
			out = append(out, g)
		}
	}
	switch len(out) {
	case 0:
		return nil
	case 1:
		return out[0]
	}
	return out
}

func (c chain) Locate(ctx context.Context, req Request) (Result, error) {
	var lowConfidence, notFound, other error
	for _, g := range c {
		result, err := g.Locate(ctx, req)
		if err == nil {
			return result, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Result{}, ctxErr
		}
		switch {
		case errors.Is(err, ErrLowConfidence):
			if lowConfidence == nil {
				lowConfidence = err
			}
		case errors.Is(err, ErrNotFound):
			if notFound == nil {
				notFound = err
			}
		default:
			other = err
		}
	}
	switch {
	case lowConfidence != nil:
		return Result{}, lowConfidence
	case notFound != nil:
		return Result{}, notFound
	case other != nil:
		return Result{}, other
	}
	return Result{}, ErrNotFound
}

// Names lists the grounders a chain is made of, for logs and docs.
func Names(g Grounder) string {
	if g == nil {
		return ""
	}
	if c, ok := g.(chain); ok {
		names := make([]string, 0, len(c))
		for _, item := range c {
			names = append(names, Names(item))
		}
		return strings.Join(names, " → ")
	}
	if named, ok := g.(interface{ Name() string }); ok {
		return named.Name()
	}
	return fmt.Sprintf("%T", g)
}
