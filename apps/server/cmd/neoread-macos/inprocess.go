package main

import (
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
)

// handlerTransport serves requests with an http.Handler in this process,
// streaming the response: server-sent events reach the caller as they are
// written, and canceling the request's context ends the handler.
type handlerTransport struct{ handler http.Handler }

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	reader, writer := io.Pipe()
	rw := &pipeResponse{header: http.Header{}, body: writer, ready: make(chan struct{})}
	inbound := req.Clone(req.Context())
	inbound.RequestURI = req.URL.RequestURI()
	inbound.RemoteAddr = "127.0.0.1:0"
	if inbound.Body == nil {
		inbound.Body = http.NoBody
	}
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Error("desktop.inprocess_panic", "stack", string(debug.Stack()))
				rw.WriteHeader(http.StatusInternalServerError)
			}
			rw.WriteHeader(http.StatusOK)
			_ = writer.Close()
		}()
		t.handler.ServeHTTP(rw, inbound)
	}()
	select {
	case <-rw.ready:
	case <-req.Context().Done():
		_ = reader.CloseWithError(req.Context().Err())
		return nil, req.Context().Err()
	}
	res := &http.Response{
		Status:        strconv.Itoa(rw.status) + " " + http.StatusText(rw.status),
		StatusCode:    rw.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        rw.snapshot,
		Body:          reader,
		ContentLength: -1,
		Request:       req,
	}
	return res, nil
}

type pipeResponse struct {
	mu       sync.Mutex
	header   http.Header
	snapshot http.Header
	body     *io.PipeWriter
	status   int
	ready    chan struct{}
}

func (w *pipeResponse) Header() http.Header { return w.header }

func (w *pipeResponse) WriteHeader(status int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status != 0 {
		return
	}
	w.status = status
	w.snapshot = w.header.Clone()
	close(w.ready)
}

func (w *pipeResponse) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(b)
}

// Flush lets server-sent event handlers stream; writes already reach the
// reader as they happen.
func (w *pipeResponse) Flush() {
	w.WriteHeader(http.StatusOK)
}
