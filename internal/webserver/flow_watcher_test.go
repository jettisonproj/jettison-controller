package webserver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	cdv1 "github.com/argoproj/argo-cd/v3/pkg/apis/application/v1alpha1"
	rolloutsv1 "github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	workflowsv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	"github.com/gorilla/websocket"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	v1alpha1 "github.com/jettisonproj/jettison-controller/api/v1alpha1"
)

const testTimeout = 5 * time.Second

// listClient is a client that only supports List
type listClient struct {
	client.Client
	err error
}

func (c *listClient) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return c.err
}

func newTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, addToScheme := range []func(*runtime.Scheme) error{
		v1alpha1.AddToScheme,
		cdv1.AddToScheme,
		rolloutsv1.AddToScheme,
		workflowsv1.AddToScheme,
		corev1.AddToScheme,
	} {
		if err := addToScheme(scheme); err != nil {
			t.Fatalf("failed to add to scheme: %s", err)
		}
	}
	return scheme
}

func newTestWatcher(t *testing.T, listErr error) *FlowWatcher {
	t.Helper()
	return &FlowWatcher{
		client:              &listClient{err: listErr},
		scheme:              newTestScheme(t),
		notifyAll:           make(chan any),
		register:            make(chan *WebConn),
		unregister:          make(chan *WebConn),
		conns:               make(map[*WebConn]bool),
		subscribe:           make(chan WebConnResourceSubscription),
		connSubscriptions:   make(map[ResourceSubscription]map[*WebConn]bool),
		notifySubscriptions: make(chan any),
	}
}

// newTestConn returns both ends of a websocket connection
func newTestConn(t *testing.T, isAuxWs bool) (*WebConn, *websocket.Conn) {
	t.Helper()

	serverConns := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("failed to upgrade: %s", err)
			return
		}
		serverConns <- conn
	}))
	t.Cleanup(server.Close)

	clientConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("failed to dial: %s", err)
	}
	t.Cleanup(func() { _ = clientConn.Close() })

	ctx, cancelCauseFunc := context.WithCancelCause(context.Background())
	return &WebConn{
		ctx:             ctx,
		cancelCauseFunc: cancelCauseFunc,
		log:             log.FromContext(ctx),
		conn:            <-serverConns,
		writeChan:       make(chan any),
		isAuxWs:         isAuxWs,
	}, clientConn
}

// send fails the test if the watcher does not receive the value in time
func send[T any](t *testing.T, ch chan<- T, value T) {
	t.Helper()
	select {
	case ch <- value:
	case <-time.After(testTimeout):
		t.Fatal("deadlock: watcher is not receiving")
	}
}

// expectErrorAndClose expects a WebError to be received before the connection closes
func expectErrorAndClose(t *testing.T, clientConn *websocket.Conn, reason string) {
	t.Helper()
	if err := clientConn.SetReadDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatalf("failed to set read deadline: %s", err)
	}
	found := false
	for {
		_, message, err := clientConn.ReadMessage()
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				t.Fatal("connection was not closed")
			}
			break
		}
		found = found || strings.Contains(string(message), reason)
	}
	if !found {
		t.Fatalf("connection closed without receiving %s", reason)
	}
}

// Listing fails if a client connects before the cache starts
func TestInitialListErrorDoesNotDeadlock(t *testing.T) {
	s := newTestWatcher(t, errors.New("the cache is not started"))
	go s.run()

	conn, clientConn := newTestConn(t, false)
	send(t, s.register, conn)
	expectErrorAndClose(t, clientConn, "ListError")
	send[any](t, s.notifyAll, v1alpha1.FlowList{})
}

func TestSubscriptionListErrorDoesNotDeadlock(t *testing.T) {
	s := newTestWatcher(t, errors.New("list failed"))
	go s.run()

	conn, clientConn := newTestConn(t, true)
	send(t, s.register, conn)
	send(t, s.subscribe, WebConnResourceSubscription{conn: conn})
	expectErrorAndClose(t, clientConn, podListWebError)
	send[any](t, s.notifyAll, v1alpha1.FlowList{})
}

func TestWriteErrorDoesNotDeadlock(t *testing.T) {
	s := newTestWatcher(t, nil)
	go s.run()

	conn, _ := newTestConn(t, false)
	send(t, s.register, conn)

	// Fail writes, but not reads
	tcpConn, ok := conn.conn.NetConn().(*net.TCPConn)
	if !ok {
		t.Fatalf("unexpected conn type: %T", conn.conn.NetConn())
	}
	if err := tcpConn.CloseWrite(); err != nil {
		t.Fatalf("failed to close write: %s", err)
	}

	for range 10 {
		send[any](t, s.notifyAll, v1alpha1.FlowList{})
	}
	select {
	case <-conn.ctx.Done():
	case <-time.After(testTimeout):
		t.Fatal("connection was not cancelled")
	}
}

// Handlers send from their own goroutines, which can overlap with unregistering
func TestConcurrentSendAndUnregister(t *testing.T) {
	s := newTestWatcher(t, nil)
	go s.run()

	for range 100 {
		conn, clientConn := newTestConn(t, true)
		go func() {
			for {
				if _, _, err := clientConn.ReadMessage(); err != nil {
					return
				}
			}
		}()
		send(t, s.register, conn)

		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for conn.ctx.Err() == nil {
					s.sendConn(conn, "message")
				}
			}()
		}
		send(t, s.unregister, conn)
		wg.Wait()
	}
}

// Informer objects are shared with the cache, so they must not be modified
func TestEventHandlersDoNotModifyCachedObjects(t *testing.T) {
	s := newTestWatcher(t, nil)
	go s.run()

	meta := metav1.ObjectMeta{
		Name:        "name",
		Namespace:   "namespace",
		Labels:      map[string]string{JETTISON_APP_LABEL_KEY: "name"},
		Annotations: map[string]string{},
	}
	handlers := map[string]func(obj any){
		"add":                 func(obj any) { s.OnAdd(obj, false) },
		"update":              func(obj any) { s.OnUpdate(obj, obj) },
		"delete":              s.OnDelete,
		"subscription add":    func(obj any) { s.onSubscriptionResourceAdd(obj, false) },
		"subscription update": func(obj any) { s.onSubscriptionResourceUpdate(obj, obj) },
		"subscription delete": s.onSubscriptionResourceDelete,
	}
	for name, handler := range handlers {
		objs := []client.Object{
			&v1alpha1.Flow{ObjectMeta: *meta.DeepCopy()},
			&cdv1.Application{ObjectMeta: *meta.DeepCopy()},
			&rolloutsv1.Rollout{ObjectMeta: *meta.DeepCopy()},
			&workflowsv1.Workflow{ObjectMeta: *meta.DeepCopy()},
		}
		if strings.HasPrefix(name, "subscription") {
			objs = []client.Object{&corev1.Pod{ObjectMeta: *meta.DeepCopy()}}
		}
		for _, obj := range objs {
			handler(obj)
			if kind := obj.GetObjectKind().GroupVersionKind().Kind; kind != "" {
				t.Errorf("%s: modified kind of cached %T", name, obj)
			}
			if len(obj.GetAnnotations()) != 0 {
				t.Errorf("%s: modified annotations of cached %T", name, obj)
			}
		}
	}
}
