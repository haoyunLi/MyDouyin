package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestXHSStreamBufferPromotionExpiryAndCancel(t *testing.T) {
	var streams xhsStreams
	t.Cleanup(streams.clear)
	waiting := make(chan struct{})
	resolve := func(ctx context.Context, id string) (plugin.ResolvedStream, error) {
		if id == "slow" {
			select {
			case <-waiting:
			case <-ctx.Done():
				return plugin.ResolvedStream{}, ctx.Err()
			}
		}
		return plugin.ResolvedStream{StreamURL: "https://example.test/" + id}, nil
	}
	warm := streams.lookup("slow", resolve)
	if promoted := streams.lookup("slow", resolve); promoted != warm {
		t.Fatal("swiping to a prefetched note started another lookup")
	}
	close(waiting)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stream, err := warm.wait(ctx)
	if err != nil || stream.StreamURL != "https://example.test/slow" {
		t.Fatalf("warm stream = %v, %v", stream, err)
	}
	for _, id := range []string{"b", "c"} {
		if _, err := streams.lookup(id, resolve).wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if back := streams.lookup("slow", resolve); back != warm {
		t.Fatal("back swipe lost recent stream")
	}
	warm.created = time.Now().Add(-time.Minute)
	replaced := streams.lookup("slow", resolve)
	if replaced == warm {
		t.Fatal("expired descriptor was reused")
	}
	if _, err := replaced.wait(ctx); err != nil {
		t.Fatal(err)
	}
	block := streams.lookup("blocked", func(ctx context.Context, _ string) (plugin.ResolvedStream, error) {
		<-ctx.Done()
		return plugin.ResolvedStream{}, ctx.Err()
	})
	streams.clear()
	if _, err := block.wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("leaving plugin did not cancel prefetch: %v", err)
	}
}
