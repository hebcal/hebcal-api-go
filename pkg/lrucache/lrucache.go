// Package lrucache is a fixed-size LRU cache that counts its hits, misses and
// evictions in Prometheus, which is what choosing its size takes.
package lrucache

import (
	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// The label cache is the name given to New, a constant in the code, so its
// cardinality is bounded.
var (
	lookupsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_lookups_total",
		Help: "LRU cache lookups, by cache and result (hit or miss)",
	}, []string{"cache", "result"})

	evictionsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "cache_evictions_total",
		Help: "Entries dropped from an LRU cache because it was full",
	}, []string{"cache"})

	entriesGauge = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "cache_entries",
		Help: "Entries in an LRU cache as of its last insertion",
	}, []string{"cache"})

	capacityGauge = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "cache_capacity",
		Help: "The most entries an LRU cache holds",
	}, []string{"cache"})
)

// Cache is an LRU cache safe for concurrent use. Caches of the same name
// share one set of metrics, so a cache that replaces another carries its
// counters on.
type Cache[K comparable, V any] struct {
	lru                     *lru.Cache[K, V]
	hits, misses, evictions prometheus.Counter
	entries                 prometheus.Gauge
}

// New returns a cache of at most size entries, whose metrics are labelled
// name. It panics if size is not positive.
func New[K comparable, V any](name string, size int) *Cache[K, V] {
	c, err := lru.New[K, V](size)
	if err != nil {
		panic(err)
	}
	capacityGauge.WithLabelValues(name).Set(float64(size))
	return &Cache[K, V]{
		lru:       c,
		hits:      lookupsTotal.WithLabelValues(name, "hit"),
		misses:    lookupsTotal.WithLabelValues(name, "miss"),
		evictions: evictionsTotal.WithLabelValues(name),
		entries:   entriesGauge.WithLabelValues(name),
	}
}

// Get returns the value cached for key, marking it as just used, and counts a
// hit or a miss.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	v, ok := c.lru.Get(key)
	if ok {
		c.hits.Inc()
	} else {
		c.misses.Inc()
	}
	return v, ok
}

// Add caches value for key, dropping the least recently used entry if the
// cache is full.
func (c *Cache[K, V]) Add(key K, value V) {
	if c.lru.Add(key, value) {
		c.evictions.Inc()
	}
	c.entries.Set(float64(c.lru.Len()))
}
