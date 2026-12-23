package lrucache

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func value(t *testing.T, m prometheus.Metric) float64 {
	t.Helper()
	var out dto.Metric
	if err := m.Write(&out); err != nil {
		t.Fatal(err)
	}
	if out.Gauge != nil {
		return out.Gauge.GetValue()
	}
	return out.Counter.GetValue()
}

func TestCacheCounts(t *testing.T) {
	c := New[string, int]("test", 2)
	c.Get("a") // miss
	c.Add("a", 1)
	c.Add("a", 2) // replaces, evicts nothing
	c.Add("b", 3)
	if v, ok := c.Get("a"); !ok || v != 2 { // hit; b is now the older
		t.Errorf("a = %d, %v; want 2, true", v, ok)
	}
	c.Add("c", 4)                // evicts b
	if _, ok := c.Get("b"); ok { // miss
		t.Error("b should have been evicted")
	}
	for _, tt := range []struct {
		name   string
		metric prometheus.Metric
		want   float64
	}{
		{"hits", c.hits, 1},
		{"misses", c.misses, 2},
		{"evictions", c.evictions, 1},
		{"entries", c.entries, 2},
		{"capacity", capacityGauge.WithLabelValues("test"), 2},
	} {
		if got := value(t, tt.metric); got != tt.want {
			t.Errorf("%s = %v, want %v", tt.name, got, tt.want)
		}
	}
}
