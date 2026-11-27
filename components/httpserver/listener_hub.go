// Package httpserver 提供 HTTP 服务的监听准入切换和运行快照。
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
)

const defaultListenerRouteCapacity = 64

// ListenerHub 在进程内独占物理 TCP listener，并把连接交给当前 HTTP generation。
type ListenerHub struct {
	mu       sync.Mutex
	entries  map[string]*listenerEntry
	capacity int
	closed   bool
	stopping []*listenerEntry
	stopErr  error
}

// PreparedRoute 是已完成物理 bind、但尚未获得生产连接 admission 的候选 route。
type PreparedRoute struct {
	hub              *ListenerHub
	entry            *listenerEntry
	route            *generationListener
	configured       string
	requests         atomic.Int64
	handler          http.Handler // 由 entry.mu 保护。
	drainingRequests bool
	requestsDrained  chan struct{}

	committed bool
	aborted   bool
}

type listenerEntry struct {
	hub        *ListenerHub
	configured string
	physical   net.Listener
	pending    *PreparedRoute // 由 Hub 的 mu 保护。

	dispatchMu   sync.Mutex
	mu           sync.Mutex
	active       *generationListener
	requestRoute *PreparedRoute
	retiring     *generationListener
	activate     chan struct{}
	stop         chan struct{}
	done         chan struct{}
	stopOnce     sync.Once
	err          error
}

type generationListener struct {
	address net.Addr
	queue   chan net.Conn
	active  atomic.Int64

	mu          sync.Mutex
	pending     int
	retiring    bool
	closed      bool
	drained     chan struct{}
	drainedOnce sync.Once
	closeSignal chan struct{}
	closeOnce   sync.Once
}

// NewListenerHub 创建尚未绑定地址的进程级 listener owner。
func NewListenerHub(queueCapacity int) (*ListenerHub, error) {
	if queueCapacity < 0 {
		return nil, fmt.Errorf("listener route capacity must be non-negative")
	}
	if queueCapacity == 0 {
		queueCapacity = defaultListenerRouteCapacity
	}
	return &ListenerHub{entries: make(map[string]*listenerEntry), capacity: queueCapacity}, nil
}

// Prepare 同步完成 bind，并为物理地址预留一个尚未激活的虚拟 listener。
func (h *ListenerHub) Prepare(ctx context.Context, address string) (*PreparedRoute, error) {
	if h == nil {
		return nil, fmt.Errorf("listener hub is nil")
	}
	if ctx == nil {
		return nil, fmt.Errorf("listener hub prepare context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if address == "" {
		return nil, fmt.Errorf("listener hub address is empty")
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, net.ErrClosed
	}
	entry := h.entries[address]
	if entry == nil {
		physical, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
		if err != nil {
			return nil, fmt.Errorf("bind listener hub address %s: %w", address, err)
		}
		entry = &listenerEntry{
			hub: h, configured: address, physical: physical,
			activate: make(chan struct{}), stop: make(chan struct{}), done: make(chan struct{}),
		}
		h.entries[address] = entry
		go entry.run()
	}
	if entry.pending != nil {
		return nil, fmt.Errorf("listener hub address %s already has a candidate", address)
	}
	entry.mu.Lock()
	if entry.err != nil {
		err := entry.err
		entry.mu.Unlock()
		return nil, fmt.Errorf("listener hub address %s failed: %w", address, err)
	}
	if entry.active == nil && entry.retiring != nil {
		entry.mu.Unlock()
		return nil, fmt.Errorf("listener hub address %s is retiring", address)
	}
	route := newGenerationListener(entry.physical.Addr(), h.capacity)
	entry.mu.Unlock()
	candidate := &PreparedRoute{
		hub: h, entry: entry, route: route, configured: address, requestsDrained: make(chan struct{}),
	}
	entry.pending = candidate
	return candidate, nil
}

// Listener 返回候选 http.Server 使用的虚拟 listener。
func (p *PreparedRoute) Listener() net.Listener {
	if p == nil {
		return nil
	}
	return p.route
}

// ConfiguredAddress 返回配置中的地址。
func (p *PreparedRoute) ConfiguredAddress() string {
	if p == nil {
		return ""
	}
	return p.configured
}

// BoundAddress 返回物理 listener 的实际地址。
func (p *PreparedRoute) BoundAddress() net.Addr {
	if p == nil || p.route == nil {
		return nil
	}
	return p.route.Addr()
}

// Handoff 描述同一 Hub 内的候选和当前入口。
type Handoff struct {
	Next     *PreparedRoute
	Previous *PreparedRoute
}

// CommitTogether 先验证所有入口，再执行宿主最后一个可能失败的准入操作。
// beforePublish 成功后统一进入发布区。回调不得访问这些 Hub。
func CommitTogether(beforePublish func() error, changes ...Handoff) error {
	locked := make([]*ListenerHub, 0, len(changes))
	defer func() {
		for _, hub := range locked {
			hub.mu.Unlock()
		}
	}()
	for _, change := range changes {
		if change.Next == nil || change.Next.hub == nil {
			return fmt.Errorf("listener hub next route is invalid")
		}
		hub := change.Next.hub
		// 同时提交不同 Hub 的调用可用不同顺序，争用时整体拒绝，防止持锁互等。
		if !hub.mu.TryLock() {
			return fmt.Errorf("listener hub already participating in a handoff")
		}
		locked = append(locked, hub)
		if err := hub.validateCommitLocked(change.Next, change.Previous); err != nil {
			return err
		}
	}
	if beforePublish != nil {
		if err := beforePublish(); err != nil {
			return err
		}
	}
	for index, change := range changes {
		locked[index].publishLocked(change.Next, change.Previous)
	}
	return nil
}

// Commit 在 dispatch 屏障内把新连接切换到 next，并返回旧入口。
func (h *ListenerHub) Commit(next, previous *PreparedRoute) (*PreparedRoute, error) {
	if h == nil {
		return nil, fmt.Errorf("listener hub is nil")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.validateCommitLocked(next, previous); err != nil {
		return nil, err
	}
	h.publishLocked(next, previous)
	return previous, nil
}

func (h *ListenerHub) validateCommitLocked(next, previous *PreparedRoute) error {
	if h.closed {
		return net.ErrClosed
	}
	if next == nil || next.hub != h || next.entry == nil || next.route == nil {
		return fmt.Errorf("listener hub next route is invalid")
	}
	if next.committed || next.aborted || h.entries[next.configured] != next.entry || next.entry.pending != next {
		return fmt.Errorf("listener hub next route is not a pending candidate")
	}
	if previous != nil {
		if previous.hub != h || previous.entry == nil || previous.route == nil || h.entries[previous.configured] != previous.entry {
			return fmt.Errorf("listener hub previous route is invalid")
		}
		previous.entry.mu.Lock()
		active := previous.entry.active == previous.route
		previous.entry.mu.Unlock()
		if !active {
			return fmt.Errorf("listener hub previous route is not active")
		}
	}
	next.entry.mu.Lock()
	defer next.entry.mu.Unlock()
	if next.entry.err != nil {
		return next.entry.err
	}
	if next.entry.retiring != nil {
		return fmt.Errorf("listener hub next address still has a retiring route")
	}
	if (previous == nil || previous.entry != next.entry) && next.entry.active != nil {
		return fmt.Errorf("listener hub next address has a different active route")
	}
	return nil
}

func (h *ListenerHub) publishLocked(next, previous *PreparedRoute) {
	if previous != nil && previous.entry != next.entry {
		closePending(previous.entry)
		previous.entry.retirePhysical(previous.route)
	}
	next.entry.dispatchMu.Lock()
	next.entry.mu.Lock()
	current := next.entry.active
	if next.entry.requestRoute != nil {
		next.entry.requestRoute.drainRequestsLocked()
	}
	next.entry.requestRoute = next
	next.entry.active = next.route
	next.entry.retiring = current
	next.entry.mu.Unlock()
	next.entry.dispatchMu.Unlock()
	next.entry.startAccepting()
	next.entry.pending = nil
	next.committed = true
	if current != nil {
		current.retire()
	}
}

// Abort 关闭未发布候选。该地址没有其他入口时同时释放物理 listener。
func (h *ListenerHub) Abort(candidate *PreparedRoute) error {
	if candidate == nil {
		return nil
	}
	if h == nil || candidate.hub != h {
		return fmt.Errorf("listener route belongs to another hub")
	}
	h.mu.Lock()
	if candidate.committed {
		h.mu.Unlock()
		return fmt.Errorf("listener route is already committed")
	}
	if candidate.aborted {
		h.mu.Unlock()
		return nil
	}
	entry := candidate.entry
	if entry == nil || h.entries[candidate.configured] != entry || entry.pending != candidate {
		h.mu.Unlock()
		return fmt.Errorf("listener hub route is not the pending candidate")
	}
	closePending(entry)
	entry.mu.Lock()
	unused := entry.active == nil && entry.retiring == nil
	entry.mu.Unlock()
	if unused {
		delete(h.entries, candidate.configured)
		entry.stopEntry()
	}
	h.mu.Unlock()
	if unused {
		<-entry.done
		return entry.result()
	}
	return nil
}

func closePending(entry *listenerEntry) {
	if candidate := entry.pending; candidate != nil {
		candidate.aborted = true
		entry.pending = nil
		_ = candidate.route.Close()
	}
}

// Retire 停止旧入口的新连接。显式撤销当前入口时也取消在该地址上等待发布的候选。
func (h *ListenerHub) Retire(current *PreparedRoute) error {
	if h == nil || current == nil || current.hub != h || current.entry == nil {
		return fmt.Errorf("listener hub current route is invalid")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	current.entry.mu.Lock()
	active := current.entry.active == current.route
	current.entry.mu.Unlock()
	if active {
		closePending(current.entry)
		current.entry.retirePhysical(current.route)
	} else {
		current.route.retire()
	}
	return nil
}

// Release 在旧 Server 停止后清除其入口记录。
func (h *ListenerHub) Release(route *PreparedRoute) error {
	if h == nil || route == nil || route.hub != h || route.entry == nil {
		return fmt.Errorf("listener hub release route is invalid")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !route.committed {
		return fmt.Errorf("listener hub cannot release an unpublished route")
	}
	entry := route.entry
	entry.mu.Lock()
	if entry.active == route.route {
		entry.mu.Unlock()
		return fmt.Errorf("listener hub cannot release active route")
	}
	if entry.retiring == route.route {
		entry.retiring = nil
	}
	remove := entry.active == nil && entry.retiring == nil && entry.pending == nil
	entry.mu.Unlock()
	if remove && h.entries[entry.configured] == entry {
		delete(h.entries, entry.configured)
		entry.stopEntry()
	}
	return nil
}

// Stop 关闭物理和虚拟 listener，并等待 accept owner 退出。超时后可继续等待同一批 owner。
func (h *ListenerHub) Stop(ctx context.Context) error {
	if h == nil {
		return fmt.Errorf("listener hub is nil")
	}
	if ctx == nil {
		return fmt.Errorf("listener hub stop context is nil")
	}
	h.mu.Lock()
	if !h.closed {
		h.closed = true
		for _, entry := range h.entries {
			h.stopping = append(h.stopping, entry)
			closePending(entry)
			entry.mu.Lock()
			active := entry.active
			retiring := entry.retiring
			entry.active = nil
			entry.retiring = nil
			if entry.requestRoute != nil {
				entry.requestRoute.drainRequestsLocked()
				entry.requestRoute = nil
			}
			entry.mu.Unlock()
			if active != nil {
				_ = active.Close()
			}
			if retiring != nil && retiring != active {
				_ = retiring.Close()
			}
			entry.stopEntry()
		}
		h.entries = nil
	}
	entries, cached := h.stopping, h.stopErr
	h.mu.Unlock()
	if entries == nil {
		return cached
	}
	var joined error
	for _, entry := range entries {
		select {
		case <-ctx.Done():
			return errors.Join(joined, ctx.Err())
		case <-entry.done:
			joined = errors.Join(joined, entry.result())
		}
	}
	h.mu.Lock()
	h.stopping, h.stopErr = nil, joined
	h.mu.Unlock()
	return joined
}

func (e *listenerEntry) startAccepting() {
	select {
	case <-e.activate:
	default:
		close(e.activate)
	}
}

func (e *listenerEntry) retirePhysical(route *generationListener) {
	e.dispatchMu.Lock()
	e.mu.Lock()
	if e.requestRoute != nil {
		e.requestRoute.drainRequestsLocked()
		e.requestRoute = nil
	}
	e.active = nil
	e.retiring = route
	e.mu.Unlock()
	e.stopOnce.Do(func() {
		close(e.stop)
		_ = e.physical.Close()
	})
	e.dispatchMu.Unlock()
	if route != nil {
		route.retire()
	}
}

func (e *listenerEntry) stopEntry() {
	e.stopOnce.Do(func() {
		close(e.stop)
		_ = e.physical.Close()
	})
}

func (e *listenerEntry) run() {
	defer close(e.done)
	select {
	case <-e.activate:
	case <-e.stop:
		return
	}
	for {
		connection, err := e.physical.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			e.mu.Lock()
			e.err = fmt.Errorf("accept physical listener: %w", err)
			e.mu.Unlock()
			return
		}
		e.dispatchMu.Lock()
		e.mu.Lock()
		target := e.active
		if target == nil {
			target = e.retiring
		}
		e.mu.Unlock()
		reserved := target != nil && target.reserve()
		e.dispatchMu.Unlock()
		if !reserved {
			_ = connection.Close()
			continue
		}
		err = target.dispatchReserved(connection)
		if err != nil {
			_ = connection.Close()
		}
	}
}

func (e *listenerEntry) result() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.err
}

func newGenerationListener(address net.Addr, capacity int) *generationListener {
	return &generationListener{
		address: address, queue: make(chan net.Conn, capacity),
		drained: make(chan struct{}), closeSignal: make(chan struct{}),
	}
}

func (l *generationListener) Accept() (net.Conn, error) {
	for {
		select {
		case connection := <-l.queue:
			l.completePending()
			return l.track(connection), nil
		default:
		}
		l.mu.Lock()
		closed := l.closed
		l.mu.Unlock()
		if closed {
			return nil, net.ErrClosed
		}
		select {
		case connection := <-l.queue:
			l.completePending()
			return l.track(connection), nil
		case <-l.closeSignal:
		}
	}
}

func (l *generationListener) Close() error {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.closeOnce.Do(func() { close(l.closeSignal) })
	for {
		select {
		case connection := <-l.queue:
			_ = connection.Close()
			l.completePending()
		default:
			l.markDrainedIfNeeded()
			return nil
		}
	}
}

func (l *generationListener) Addr() net.Addr { return l.address }

func (l *generationListener) reserve() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.retiring {
		return false
	}
	l.pending++
	return true
}

func (l *generationListener) dispatchReserved(connection net.Conn) error {
	select {
	case l.queue <- connection:
		return nil
	case <-l.closeSignal:
		l.completePending()
		return net.ErrClosed
	}
}

func (l *generationListener) track(connection net.Conn) net.Conn {
	l.active.Add(1)
	return &trackedConnection{Conn: connection, onClose: func() { l.active.Add(-1) }}
}

type trackedConnection struct {
	net.Conn
	closeOnce sync.Once
	onClose   func()
}

func (c *trackedConnection) Close() error {
	err := c.Conn.Close()
	c.closeOnce.Do(c.onClose)
	return err
}

func (l *generationListener) retire() {
	l.mu.Lock()
	l.retiring = true
	l.mu.Unlock()
	l.markDrainedIfNeeded()
}

func (l *generationListener) markDrainedIfNeeded() {
	l.mu.Lock()
	drained := l.retiring && l.pending == 0
	l.mu.Unlock()
	if drained {
		l.drainedOnce.Do(func() { close(l.drained) })
	}
}

func (l *generationListener) completePending() {
	l.mu.Lock()
	if l.pending > 0 {
		l.pending--
	}
	drained := l.retiring && l.pending == 0
	l.mu.Unlock()
	if drained {
		l.drainedOnce.Do(func() { close(l.drained) })
	}
}

func (l *generationListener) waitDrained(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("listener route drain context is nil")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.drained:
		return nil
	}
}

// WaitDrained 等待已经属于该 route 的 pending connection 全部交给 http.Server。
func (p *PreparedRoute) WaitDrained(ctx context.Context) error {
	if p == nil || p.route == nil {
		return nil
	}
	return p.route.waitDrained(ctx)
}

// ActiveConnections 返回已经交给该 generation Server 且尚未关闭的连接数。
func (p *PreparedRoute) ActiveConnections() int64 {
	if p == nil || p.route == nil {
		return 0
	}
	return p.route.active.Load()
}

var _ net.Listener = (*generationListener)(nil)
