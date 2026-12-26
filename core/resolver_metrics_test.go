package core

import (
	"testing"
	"time"

	"github.com/getlantern/soar"
)

func TestResolverMetricsMergeRankAndShare(t *testing.T) {
	paths := []soar.PathStat{
		{Resolver: "1.1.1.1:53", Transport: "udp", Verified: true, Healthy: true, RTT: 40 * time.Millisecond, Loss: 0, Succ: 20, AnswerLimit: 1232, SizeSettled: true, Successes: 20, QueryBytes: 1000, AnswerBytes: 9000, DataBytes: 8000},
		{Resolver: "1.1.1.1:53", Transport: "tcp", Verified: true, Healthy: true, RTT: 80 * time.Millisecond, Loss: 0, Succ: 10, AnswerLimit: 512, Successes: 10, QueryBytes: 500, AnswerBytes: 4500, DataBytes: 4000},
		{Resolver: "8.8.8.8:53", Transport: "udp", Verified: true, Healthy: true, RTT: 40 * time.Millisecond, Loss: 0.5, Succ: 10, Expired: 10, AnswerLimit: 848, Successes: 10, QueryBytes: 1000, AnswerBytes: 4000, DataBytes: 3000},
		{Resolver: "9.9.9.9:53", Transport: "udp", Verified: false, RTT: time.Millisecond},
	}
	got := resolverMetricsFrom(paths)
	if len(got) != 2 {
		t.Fatalf("metrics=%d want 2: %+v", len(got), got)
	}
	if got[0].Addr != "1.1.1.1:53" || got[0].Rank != 1 || got[0].Transport != "udp+tcp" {
		t.Fatalf("first=%+v", got[0])
	}
	if got[0].CarriedBytes != 15000 || got[0].DataBytes != 12000 || got[0].AnswerLimit != 1232 {
		t.Fatalf("merged bytes=%+v", got[0])
	}
	if got[0].DataShare != 0.75 || got[1].DataShare != 0.25 {
		t.Fatalf("shares=%v %v", got[0].DataShare, got[1].DataShare)
	}
	if !(got[0].Quality > got[1].Quality) {
		t.Fatalf("quality order %v <= %v", got[0].Quality, got[1].Quality)
	}
}
