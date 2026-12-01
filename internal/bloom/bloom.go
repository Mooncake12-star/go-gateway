// Package bloom 实现并发安全的布隆过滤器，用于在访问 Redis/MySQL 之前
// 以 O(1) 时间拦截绝大多数不存在的短码，避免缓存穿透。
package bloom

import (
	"hash/fnv"
	"math"
	"sync"
)

type Filter struct {
	bits []uint64
	m    uint64 // bit 位数
	k    uint64 // hash 函数个数
	mu   sync.RWMutex
}

// New 根据预计元素数量 n 与可接受误判率 p 计算最优参数：
// m = -n*ln(p)/(ln2)^2，k = (m/n)*ln2。
func New(expectedItems uint, fpRate float64) *Filter {
	if expectedItems == 0 {
		expectedItems = 1
	}
	if fpRate <= 0 || fpRate >= 1 {
		fpRate = 0.0001
	}
	m := math.Ceil(-float64(expectedItems) * math.Log(fpRate) / (math.Ln2 * math.Ln2))
	k := math.Ceil((m / float64(expectedItems)) * math.Ln2)
	return &Filter{
		bits: make([]uint64, (uint64(m)+63)/64),
		m:    uint64(m),
		k:    uint64(k),
	}
}

// hashes 用双哈希法（Kirsch-Mitzenmacher）由两个基础 hash 生成 k 个探测位置，
// 比做 k 次独立 hash 更快，效果等价。
func (f *Filter) hashes(item string) (uint64, uint64) {
	h1 := fnv.New64a()
	_, _ = h1.Write([]byte(item))
	h2 := fnv.New64()
	_, _ = h2.Write([]byte(item))
	a, b := h1.Sum64(), h2.Sum64()
	if b == 0 {
		b = 1
	}
	return a, b
}

func (f *Filter) Add(item string) {
	h1, h2 := f.hashes(item)
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := uint64(0); i < f.k; i++ {
		pos := (h1 + i*h2) % f.m
		f.bits[pos/64] |= 1 << (pos % 64)
	}
}

// MightContain 返回 false 表示「一定不存在」，true 表示「可能存在」（有误判概率）。
func (f *Filter) MightContain(item string) bool {
	h1, h2 := f.hashes(item)
	f.mu.RLock()
	defer f.mu.RUnlock()
	for i := uint64(0); i < f.k; i++ {
		pos := (h1 + i*h2) % f.m
		if f.bits[pos/64]&(1<<(pos%64)) == 0 {
			return false
		}
	}
	return true
}
