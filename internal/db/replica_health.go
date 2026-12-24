package db

import (
	"context"
	"sync/atomic"
	"time"
)

type readFromMasterKey struct{}

// WithReadFromMaster marks ctx so read queries route directly to the primary master
// for strict read-your-own-writes consistency (e.g. immediately after ledger/stock writes).
func WithReadFromMaster(ctx context.Context) context.Context {
	return context.WithValue(ctx, readFromMasterKey{}, true)
}

// ShouldReadFromMaster reports whether ctx requires routing reads directly to master.
func ShouldReadFromMaster(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(readFromMasterKey{}).(bool)
	return v
}

const defaultReplicaCooldown = 10 * time.Second

// replicaHealthRing tracks round-robin selection and temporary circuit-breaking
// for read replicas without lock contention.
type replicaHealthRing struct {
	index          atomic.Uint64
	unhealthyUntil []atomic.Int64
	cooldown       time.Duration
	nowFn          func() time.Time
}

func newReplicaHealthRing(count int) *replicaHealthRing {
	return &replicaHealthRing{
		unhealthyUntil: make([]atomic.Int64, count),
		cooldown:       defaultReplicaCooldown,
		nowFn:          time.Now,
	}
}

// Next returns the next healthy replica index, or -1 if all replicas are nil or unhealthy.
func (r *replicaHealthRing) Next(isNil func(int) bool) int {
	n := len(r.unhealthyUntil)
	if n == 0 {
		return -1
	}
	start := int(r.index.Add(1) % uint64(n))
	nowNano := r.nowFn().UnixNano()
	for offset := 0; offset < n; offset++ {
		idx := (start + offset) % n
		if isNil != nil && isNil(idx) {
			continue
		}
		if r.unhealthyUntil[idx].Load() > nowNano {
			continue
		}
		return idx
	}
	return -1
}

// MarkUnhealthy temporarily excludes replica idx for the configured cooldown duration.
func (r *replicaHealthRing) MarkUnhealthy(idx int) {
	if idx < 0 || idx >= len(r.unhealthyUntil) {
		return
	}
	r.unhealthyUntil[idx].Store(r.nowFn().Add(r.cooldown).UnixNano())
}

// MarkHealthy immediately restores replica idx to active rotation.
func (r *replicaHealthRing) MarkHealthy(idx int) {
	if idx < 0 || idx >= len(r.unhealthyUntil) {
		return
	}
	r.unhealthyUntil[idx].Store(0)
}

// ExecWithMasterFallback executes a read operation on a healthy replica and
// transparently falls back to master on runtime/connection failures (excluding NotFound).
func ExecWithMasterFallback[T any](
	ctx context.Context,
	ring *replicaHealthRing,
	isNil func(int) bool,
	isNotFound func(error) bool,
	onReplica func(int) (T, error),
	onMaster func() (T, error),
) (T, error) {
	if ring == nil || ShouldReadFromMaster(ctx) {
		return onMaster()
	}
	idx := ring.Next(isNil)
	if idx < 0 {
		return onMaster()
	}
	res, err := onReplica(idx)
	if err == nil || (isNotFound != nil && isNotFound(err)) || ctx.Err() != nil {
		return res, err
	}
	ring.MarkUnhealthy(idx)
	return onMaster()
}
