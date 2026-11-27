package httpserver

import "net/http"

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
