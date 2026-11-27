package httpserver

import (
	"context"
	"fmt"
	"net/http"
)

// Snapshot 是单个 HTTP 入口的地址及流量快照。
type Snapshot struct {
	ConfiguredAddress string
	BoundAddress      string
	ActiveConnections int64
	ActiveRequests    int64
}

// Snapshot 返回当前入口的地址和并发计数。
func (p *PreparedRoute) Snapshot() Snapshot {
	if p == nil {
		return Snapshot{}
	}
	var boundAddress string
	if address := p.BoundAddress(); address != nil {
		boundAddress = address.String()
	}
	return Snapshot{
		ConfiguredAddress: p.ConfiguredAddress(),
		BoundAddress:      boundAddress,
		ActiveConnections: p.ActiveConnections(),
		ActiveRequests:    p.requests.Load(),
	}
}

// TrackRequests 将当前入口接收的请求计数绑定到处理器生命周期。
func (p *PreparedRoute) TrackRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		p.requests.Add(1)
		defer p.requests.Add(-1)
		next.ServeHTTP(response, request)
	})
}

// DispatchRequests 登记候选处理器，并返回地址绑定的请求入口。
// 同一连接的后续请求在接收时选择当前代，已经接收的请求持有原处理器直到结束。
func (p *PreparedRoute) DispatchRequests(handler http.Handler) (http.Handler, error) {
	if p == nil || p.entry == nil || handler == nil {
		return nil, fmt.Errorf("listener route or HTTP handler is invalid")
	}
	p.hub.mu.Lock()
	defer p.hub.mu.Unlock()
	if p.committed || p.aborted {
		return nil, fmt.Errorf("listener route is not a pending candidate")
	}
	entry := p.entry
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if p.handler != nil || p.drainingRequests {
		return nil, fmt.Errorf("listener route HTTP handler cannot be registered")
	}
	p.handler = handler
	return http.HandlerFunc(entry.serveRequest), nil
}

func (entry *listenerEntry) serveRequest(response http.ResponseWriter, request *http.Request) {
	entry.mu.Lock()
	target := entry.requestRoute
	if target == nil || target.handler == nil {
		entry.mu.Unlock()
		response.Header().Set("Connection", "close")
		http.Error(response, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	target.requests.Add(1)
	handler := target.handler
	entry.mu.Unlock()

	defer func() {
		entry.mu.Lock()
		defer entry.mu.Unlock()
		if target.requests.Add(-1) == 0 && target.drainingRequests {
			close(target.requestsDrained)
		}
	}()
	handler.ServeHTTP(response, request)
}

// WaitRequests 等待已从此代撤销准入的处理器完成所有在途请求。
func (p *PreparedRoute) WaitRequests(ctx context.Context) error {
	if p == nil {
		return nil
	}
	if ctx == nil {
		return fmt.Errorf("listener request drain context is nil")
	}
	select {
	case <-p.requestsDrained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *PreparedRoute) drainRequestsLocked() {
	if p.drainingRequests {
		return
	}
	p.drainingRequests = true
	if p.requests.Load() == 0 {
		close(p.requestsDrained)
	}
}
