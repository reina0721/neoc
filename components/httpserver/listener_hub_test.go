package httpserver

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/neoc/pkg/httpx"
)

func TestListenerHubRoutesKeepAliveRequestsAfterPublication(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	hub, err := NewListenerHub(4)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hub.Stop(context.Background()) }()
	const address = "127.0.0.1:0"
	type connectionOwner struct{}
	prepare := func(name string, serve http.HandlerFunc) *PreparedRoute {
		t.Helper()
		route, err := hub.Prepare(ctx, address)
		if err != nil {
			t.Fatal(err)
		}
		handler, err := route.DispatchRequests(serve)
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{
			Handler: handler, ReadHeaderTimeout: time.Second,
			ConnContext: func(ctx context.Context, _ net.Conn) context.Context {
				return context.WithValue(ctx, connectionOwner{}, name)
			},
		}
		done := make(chan error, 1)
		go func() { done <- server.Serve(route.Listener()) }()
		t.Cleanup(func() {
			if err := server.Close(); err != nil {
				t.Error(err)
			}
			if err := <-done; !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				t.Errorf("Serve() error = %v", err)
			}
		})
		return route
	}
	first := prepare("first", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first")
	})
	if _, err := hub.Commit(first, nil); err != nil {
		t.Fatal(err)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", first.BoundAddress().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	send := func() {
		t.Helper()
		if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	send()
	if body := read(); body != "first" {
		t.Fatalf("initial body = %q", body)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	second := prepare("second", func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
			return
		}
		_, _ = fmt.Fprintf(w, "second on %s", request.Context().Value(connectionOwner{}))
	})
	rejected := errors.New("candidate rejected")
	change := Handoff{Next: second, Previous: first}
	if err := CommitTogether(func() error { return rejected }, change); !errors.Is(err, rejected) {
		t.Fatalf("failed candidate commit = %v", err)
	}
	send()
	if body := read(); body != "first" {
		t.Fatalf("body after failed commit = %q", body)
	}
	if err := CommitTogether(nil, change); err != nil {
		t.Fatal(err)
	}
	send()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("旧连接的后续请求未进入新代")
	}
	if first.Snapshot().ActiveRequests != 0 || second.Snapshot().ActiveRequests != 1 || second.ActiveConnections() != 0 {
		t.Fatalf("old=%+v new=%+v", first.Snapshot(), second.Snapshot())
	}
	if err := hub.Retire(second); err != nil {
		t.Fatal(err)
	}
	drainCtx, stopWait := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stopWait()
	if err := second.WaitRequests(drainCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitRequests with a request entering through old transport = %v", err)
	}
	close(release)
	if body := read(); body != "second on first" {
		t.Fatalf("body after publication = %q", body)
	}
	if err := second.WaitRequests(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestListenerHubSwitchesSameAddressWithoutRebind(t *testing.T) {
	hub, err := NewListenerHub(4)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	defer hub.Stop(context.Background())

	firstRoute, firstServer, firstDone := prepareHubServer(t, hub, "127.0.0.1:0", "first")
	if _, err := hub.Commit(firstRoute, nil); err != nil {
		t.Fatalf("Commit(first) error = %v", err)
	}
	address := firstRoute.BoundAddress().String()
	if body := getWithoutKeepAlive(t, address); body != "first" {
		t.Fatalf("first body = %q", body)
	}

	secondRoute, secondServer, secondDone := prepareHubServer(t, hub, firstRoute.ConfiguredAddress(), "second")
	if secondRoute.BoundAddress().String() != address {
		t.Fatalf("second bound address = %s, want %s", secondRoute.BoundAddress(), address)
	}
	if _, err := hub.Commit(secondRoute, firstRoute); err != nil {
		t.Fatalf("Commit(second) error = %v", err)
	}
	if body := getWithoutKeepAlive(t, address); body != "second" {
		t.Fatalf("second body = %q", body)
	}

	stopGenerationServer(t, firstRoute, firstServer, firstDone)
	stopCurrentServer(t, secondServer, secondDone)
}

func TestListenerHubBackpressuresPendingConnectionsWithoutDropping(t *testing.T) {
	hub, err := NewListenerHub(1)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	defer hub.Stop(context.Background())
	route, err := hub.Prepare(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if _, err := hub.Commit(route, nil); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	firstClient, err := net.DialTimeout("tcp", route.BoundAddress().String(), time.Second)
	if err != nil {
		t.Fatalf("Dial(first) error = %v", err)
	}
	defer firstClient.Close()
	secondClient, err := net.DialTimeout("tcp", route.BoundAddress().String(), time.Second)
	if err != nil {
		t.Fatalf("Dial(second) error = %v", err)
	}
	defer secondClient.Close()

	firstServer, err := route.Listener().Accept()
	if err != nil {
		t.Fatalf("Accept(first) error = %v", err)
	}
	defer firstServer.Close()
	secondServer, err := route.Listener().Accept()
	if err != nil {
		t.Fatalf("Accept(second) error = %v", err)
	}
	defer secondServer.Close()
	if active := route.ActiveConnections(); active != 2 {
		t.Fatalf("ActiveConnections() = %d, want 2", active)
	}
	_ = firstServer.Close()
	_ = secondServer.Close()
	if active := route.ActiveConnections(); active != 0 {
		t.Fatalf("ActiveConnections() after close = %d", active)
	}
}

func TestListenerHubCommitDoesNotWaitForReservedPendingDispatch(t *testing.T) {
	hub, err := NewListenerHub(1)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	defer hub.Stop(context.Background())
	firstRoute, err := hub.Prepare(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Prepare(first) error = %v", err)
	}
	if _, err := hub.Commit(firstRoute, nil); err != nil {
		t.Fatalf("Commit(first) error = %v", err)
	}
	clients := make([]net.Conn, 0, 2)
	for index := 0; index < 2; index++ {
		connection, dialErr := net.DialTimeout("tcp", firstRoute.BoundAddress().String(), time.Second)
		if dialErr != nil {
			t.Fatalf("Dial(%d) error = %v", index, dialErr)
		}
		clients = append(clients, connection)
		defer connection.Close()
	}
	time.Sleep(20 * time.Millisecond)
	secondRoute, err := hub.Prepare(t.Context(), firstRoute.ConfiguredAddress())
	if err != nil {
		t.Fatalf("Prepare(second) error = %v", err)
	}
	commitDone := make(chan error, 1)
	go func() {
		_, commitErr := hub.Commit(secondRoute, firstRoute)
		commitDone <- commitErr
	}()
	select {
	case err := <-commitDone:
		if err != nil {
			t.Fatalf("Commit(second) error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Commit(second) waited for pending connection dispatch")
	}
	_ = firstRoute.Listener().Close()
	_ = secondRoute.Listener().Close()
}

func TestListenerHubContinuousRequestsSurviveSameAddressCommit(t *testing.T) {
	hub, err := NewListenerHub(8)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	defer hub.Stop(context.Background())
	firstRoute, firstServer, firstDone := prepareHubServer(t, hub, "127.0.0.1:0", "first")
	if _, err := hub.Commit(firstRoute, nil); err != nil {
		t.Fatalf("Commit(first) error = %v", err)
	}
	address := firstRoute.BoundAddress().String()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
	errorsSeen := make(chan error, 200)
	started := make(chan struct{})
	var startedOnce sync.Once
	requestsDone := make(chan struct{})
	go func() {
		defer close(requestsDone)
		for index := 0; index < 200; index++ {
			startedOnce.Do(func() { close(started) })
			response, requestErr := client.Get("http://" + address)
			if requestErr != nil {
				errorsSeen <- requestErr
				continue
			}
			body, readErr := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if readErr != nil || response.StatusCode >= http.StatusInternalServerError || string(body) != "first" && string(body) != "second" {
				errorsSeen <- fmt.Errorf("status=%d body=%q read=%v", response.StatusCode, body, readErr)
			}
		}
	}()
	<-started
	secondRoute, secondServer, secondDone := prepareHubServer(t, hub, firstRoute.ConfiguredAddress(), "second")
	if _, err := hub.Commit(secondRoute, firstRoute); err != nil {
		t.Fatalf("Commit(second) error = %v", err)
	}
	<-requestsDone
	close(errorsSeen)
	for requestErr := range errorsSeen {
		t.Errorf("request during commit: %v", requestErr)
	}
	stopGenerationServer(t, firstRoute, firstServer, firstDone)
	if err := hub.Release(firstRoute); err != nil {
		t.Fatalf("Release(first) error = %v", err)
	}
	stopCurrentServer(t, secondServer, secondDone)
}

func TestListenerHubAbortNewAddressReleasesBind(t *testing.T) {
	hub, err := NewListenerHub(1)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	route, err := hub.Prepare(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	address := route.BoundAddress().String()
	if err := hub.Abort(route); err != nil {
		t.Fatalf("Abort() error = %v", err)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("address not released: %v", err)
	}
	_ = listener.Close()
}

func TestListenerHubReservesOneCandidatePerPhysicalAddress(t *testing.T) {
	hub, err := NewListenerHub(1)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	t.Cleanup(func() { _ = hub.Stop(context.Background()) })
	first, err := hub.Prepare(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Prepare(first) error = %v", err)
	}
	if second, err := hub.Prepare(t.Context(), first.ConfiguredAddress()); err == nil || second != nil {
		t.Fatalf("second Prepare() = %#v, %v, want existing candidate rejection", second, err)
	}
	if err := hub.Abort(first); err != nil {
		t.Fatalf("Abort(first) error = %v", err)
	}
	next, server, done := prepareHubServer(t, hub, first.ConfiguredAddress(), "next")
	if _, err := hub.Commit(first, nil); err == nil {
		t.Fatal("Commit(first) succeeded after the reservation was replaced")
	}
	if _, err := hub.Commit(next, nil); err != nil {
		t.Fatalf("Commit(next) error = %v", err)
	}
	if body := getWithoutKeepAlive(t, next.BoundAddress().String()); body != "next" {
		t.Fatalf("response body = %q, want next", body)
	}
	stopCurrentServer(t, server, done)
}

func TestListenerHubStopClosesPendingVirtualListener(t *testing.T) {
	hub, err := NewListenerHub(1)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	pending, err := hub.Prepare(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	done := make(chan error, 1)
	go func() {
		conn, err := pending.Listener().Accept()
		if conn != nil {
			_ = conn.Close()
		}
		done <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := hub.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("Accept() error = %v, want closed listener", err)
		}
	case <-ctx.Done():
		t.Fatal("unpublished listener was not closed by Stop()")
	}
	if _, err := hub.Commit(pending, nil); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Commit() after Stop() error = %v, want closed hub", err)
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", pending.BoundAddress().String())
	if err != nil {
		t.Fatalf("bind previous address: %v", err)
	}
	_ = listener.Close()
}

func TestListenerHubKeepsActiveOldRequestPinnedDuringCommit(t *testing.T) {
	hub, err := NewListenerHub(4)
	if err != nil {
		t.Fatalf("NewListenerHub() error = %v", err)
	}
	defer hub.Stop(context.Background())
	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})
	firstRoute, err := hub.Prepare(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Prepare(first) error = %v", err)
	}
	firstHandler := firstRoute.TrackRequests(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(requestStarted)
		<-releaseRequest
		_, _ = io.WriteString(w, "first")
	}))
	firstServer, err := httpx.NewServer(&httpx.ServerConfig{Addr: "127.0.0.1:0"}, firstHandler)
	if err != nil {
		t.Fatalf("NewServer(first) error = %v", err)
	}
	if err := firstServer.StartWithListener(t.Context(), firstRoute.Listener()); err != nil {
		t.Fatalf("StartWithListener(first) error = %v", err)
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- firstServer.Run(context.Background()) }()
	<-firstServer.Running()
	if _, err := hub.Commit(firstRoute, nil); err != nil {
		t.Fatalf("Commit(first) error = %v", err)
	}
	address := firstRoute.BoundAddress().String()
	responseDone := make(chan string, 1)
	go func() {
		response, requestErr := http.Get("http://" + address)
		if requestErr != nil {
			responseDone <- "error:" + requestErr.Error()
			return
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		responseDone <- string(body)
	}()
	<-requestStarted
	if snapshot := firstRoute.Snapshot(); snapshot.ActiveRequests != 1 || snapshot.ActiveConnections < 1 || snapshot.BoundAddress != address {
		t.Fatalf("Snapshot() while the old request runs = %#v", snapshot)
	}

	secondRoute, secondServer, secondDone := prepareHubServer(t, hub, firstRoute.ConfiguredAddress(), "second")
	if _, err := hub.Commit(secondRoute, firstRoute); err != nil {
		t.Fatalf("Commit(second) error = %v", err)
	}
	if body := getWithoutKeepAlive(t, address); body != "second" {
		t.Fatalf("new request body = %q", body)
	}
	stopDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := firstRoute.WaitDrained(ctx); err != nil {
			stopDone <- err
			return
		}
		stopDone <- firstServer.Stop(ctx)
	}()
	select {
	case err := <-stopDone:
		t.Fatalf("old generation stopped before active request completed: %v", err)
	default:
	}
	close(releaseRequest)
	if body := <-responseDone; body != "first" {
		t.Fatalf("old request body = %q", body)
	}
	if err := <-stopDone; err != nil {
		t.Fatalf("Stop(first) error = %v", err)
	}
	if err := <-firstDone; err != nil {
		t.Fatalf("Run(first) error = %v", err)
	}
	if err := hub.Release(firstRoute); err != nil {
		t.Fatalf("Release(first) error = %v", err)
	}
	if snapshot := firstRoute.Snapshot(); snapshot.ActiveRequests != 0 || snapshot.ActiveConnections != 0 {
		t.Fatalf("Snapshot() after drain = %#v", snapshot)
	}
	stopCurrentServer(t, secondServer, secondDone)
}

func prepareHubServer(t *testing.T, hub *ListenerHub, address, body string) (*PreparedRoute, *httpx.Server, <-chan error) {
	t.Helper()
	route, err := hub.Prepare(t.Context(), address)
	if err != nil {
		t.Fatalf("Prepare(%s) error = %v", address, err)
	}
	server, err := httpx.NewServer(&httpx.ServerConfig{Addr: address}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	if err := server.StartWithListener(t.Context(), route.Listener()); err != nil {
		t.Fatalf("StartWithListener() error = %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Run(context.Background()) }()
	select {
	case <-server.Running():
	case <-time.After(time.Second):
		t.Fatal("server did not become serve-ready")
	}
	return route, server, done
}

func stopGenerationServer(t *testing.T, route *PreparedRoute, server *httpx.Server, done <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := route.WaitDrained(ctx); err != nil {
		t.Fatalf("WaitDrained() error = %v", err)
	}
	if err := server.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func stopCurrentServer(t *testing.T, server *httpx.Server, done <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func getWithoutKeepAlive(t *testing.T, address string) string {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
	response, err := client.Get(fmt.Sprintf("http://%s/", address))
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(data)
}
