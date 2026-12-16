package local

import (
	"context"
	"testing"
	"time"
)

func TestLocker(t *testing.T) {
	ctx := context.Background()
	l := NewLocker(time.Minute)
	now := time.Now()
	l.clock = func() time.Time { return now }
	if ok, _ := l.Acquire(ctx, "a"); !ok {
		t.Fatal("first")
	}
	if ok, _ := l.Acquire(ctx, "a"); ok {
		t.Fatal("second must fail")
	}
	now = now.Add(2 * time.Minute)
	if ok, _ := l.Acquire(ctx, "a"); !ok {
		t.Fatal("expired lock should be reacquired")
	}
	l.Release(ctx, "a")
	if ok, _ := l.Acquire(ctx, "a"); !ok {
		t.Fatal("after release")
	}
}

func TestVersioner(t *testing.T) {
	var v Versioner
	v.Bump(context.Background())
	if n, _ := v.Current(context.Background()); n != 1 {
		t.Fatal(n)
	}
}
