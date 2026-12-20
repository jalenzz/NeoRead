package neoread

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"neoread.local/server/internal/diagnostics"
	"neoread.local/server/internal/runtimeenv"
)

// RunOptions configures a library service started with Run.
type RunOptions struct {
	// Root is the library directory.
	Root string
	// Port is the loopback port of the command-line listener, "0" for any.
	Port string
	// Web serves the built renderer on the loopback listener when set.
	Web string
	// Token authenticates loopback requests; empty generates one.
	Token string
	// Connector opens the Word/WPS and Zotero Connector listener.
	Connector bool
	// CiteCredential is the credential file shared with the citation
	// plugins; empty uses the user configuration directory.
	CiteCredential string
	// CitePlugins is the directory with the Word and WPS add-in files.
	CitePlugins string
	// Version is written to server.json for the command line.
	Version string
	// Diagnostics records structured events; nil disables them.
	Diagnostics *diagnostics.Store
}

// Runtime is a running library service: the store, the background workers
// and the loopback listeners for external programs.
type Runtime struct {
	Server *Server
	// URL is the loopback listener's base URL.
	URL string
	// Token authenticates requests to URL.
	Token string

	cancel          context.CancelFunc
	httpServer      *http.Server
	connectorHTTP   *http.Server
	stopAutomations func()
	stopProcessing  func()
	removeDiscovery func()
	unlock          func()
	done            chan struct{}
	serveErr        error
	closeOnce       sync.Once
	closeErr        error
}

// Run opens the library at o.Root and starts its service. The caller owns
// the returned Runtime and must Close it.
func Run(o RunOptions) (rt *Runtime, err error) {
	root, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, err
	}
	token := o.Token
	if token == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		token = hex.EncodeToString(b)
	}
	if o.Port == "" {
		o.Port = "0"
	}
	if o.Diagnostics != nil {
		o.Diagnostics.Secrets = append(o.Diagnostics.Secrets, token)
	}
	unlock, err := LockLibrary(root)
	if err != nil {
		return nil, err
	}
	rt = &Runtime{Token: token, unlock: unlock, done: make(chan struct{})}
	defer func() {
		if err != nil {
			rt.closeOnStartFailure()
			rt = nil
		}
	}()
	store, err := OpenLibrary(root)
	if err != nil {
		return rt, err
	}
	server := NewServer(store, token, o.Web)
	server.SetDiagnostics(o.Diagnostics)
	rt.Server = server
	if err = server.PrepareStartupSettings(); err != nil {
		return rt, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+o.Port)
	if err != nil {
		return rt, err
	}
	runContext, cancel := context.WithCancel(context.Background())
	rt.cancel = cancel
	server.StartPiWorker(runContext)
	rt.stopAutomations = server.StartWorkbenchAutomations(runContext)
	rt.stopProcessing = server.StartProcessingAsync(runContext)
	if !o.Connector {
		server.SetConnectorUnavailable("disabled")
	} else if connectorListener, connectorErr := net.Listen("tcp", "127.0.0.1:"+ConnectorPort); connectorErr != nil {
		server.SetConnectorUnavailable("port-in-use")
		slog.Warn("connector.unavailable", "reasonCode", "port-in-use")
	} else {
		server.SetConnectorAvailable(true)
		server.SetCitePlugins(o.CitePlugins)
		credential := o.CiteCredential
		if credential == "" {
			if config, configErr := os.UserConfigDir(); configErr == nil {
				credential = filepath.Join(config, "NeoRead", "cite-credential")
			}
		}
		if credential != "" {
			if credentialErr := server.SetCiteCredential(credential); credentialErr != nil {
				slog.Warn("cite.credential_unavailable", "cause", credentialErr.Error())
			}
		}
		rt.connectorHTTP = &http.Server{Handler: server.ConnectorHandler(), ReadHeaderTimeout: 10 * time.Second}
		go serveRecovered(server, "connector", rt.connectorHTTP, connectorListener)
	}
	rt.URL = "http://" + listener.Addr().String()
	rt.httpServer = &http.Server{BaseContext: func(net.Listener) context.Context { return runContext }, Handler: server.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		defer close(rt.done)
		if serveErr := serveRecovered(server, "loopback", rt.httpServer, listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			rt.serveErr = serveErr
		}
	}()
	removeDiscovery, discoveryErr := WriteDiscovery(root, Discovery{URL: rt.URL, Token: token, PID: os.Getpid(), Version: o.Version})
	if discoveryErr != nil {
		slog.Warn("cli.discovery_unavailable", "cause", discoveryErr.Error())
	} else {
		rt.removeDiscovery = removeDiscovery
	}
	return rt, nil
}

// serveRecovered serves listener until it closes. A panic in the serving loop
// would end the whole desktop process now that the service runs inside it, so
// it is recorded and returned as an error instead.
func serveRecovered(s *Server, listener string, server *http.Server, l net.Listener) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			s.diagnosticEvent(slog.LevelError, "server.panic", "listener", listener, "stack", string(debug.Stack()))
			err = errors.New("local service stopped unexpectedly")
		}
	}()
	return server.Serve(l)
}

// Done is closed when the loopback listener stops serving.
func (rt *Runtime) Done() <-chan struct{} { return rt.done }

// Err reports why the loopback listener stopped, nil after Close.
func (rt *Runtime) Err() error {
	select {
	case <-rt.done:
		return rt.serveErr
	default:
		return nil
	}
}

// Close stops the service in a fixed order: long-lived requests end with the
// run context, helpers stop, listeners close, server.json is removed, and the
// database closes before the library lock is released.
func (rt *Runtime) Close(ctx context.Context) error {
	rt.closeOnce.Do(func() {
		slog.Info("server.stopping")
		if rt.cancel != nil {
			rt.cancel()
		}
		runtimeenv.Default.Stop()
		if rt.httpServer != nil {
			if err := rt.httpServer.Shutdown(ctx); err != nil {
				_ = rt.httpServer.Close()
			}
			<-rt.done
		}
		if rt.connectorHTTP != nil {
			if err := rt.connectorHTTP.Shutdown(ctx); err != nil {
				_ = rt.connectorHTTP.Close()
			}
		}
		if rt.stopProcessing != nil {
			rt.stopProcessing()
		}
		if rt.stopAutomations != nil {
			rt.stopAutomations()
		}
		if rt.removeDiscovery != nil {
			rt.removeDiscovery()
		}
		if rt.Server != nil {
			rt.Server.Close()
			rt.closeErr = rt.Server.Store.DB.Close()
		}
		if rt.unlock != nil {
			rt.unlock()
		}
		slog.Info("server.stopped")
	})
	return rt.closeErr
}

func (rt *Runtime) closeOnStartFailure() {
	if rt.httpServer == nil {
		close(rt.done)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = rt.Close(ctx)
}

// ImportResult is the outcome of ImportPath. A long paper is not imported
// unless allowed: LargePaperPages then holds its page count and Document is
// empty.
type ImportResult struct {
	Document        Document
	LargePaperPages int
}

// ImportPath imports a local file as an upload would, without sending it
// through HTTP. The file is copied first; the original stays untouched.
// folder is "", "folder:<id>" or "smart:<id>".
func (s *Server) ImportPath(ctx context.Context, path, library string, allowLarge bool, folder string) (ImportResult, error) {
	if library == "" {
		library = "books"
	}
	if !validLibrary(library) {
		return ImportResult{}, errors.New("未知书库")
	}
	kind := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if kind != "epub" && kind != "pdf" {
		return ImportResult{}, errors.New("仅支持 EPUB 和 PDF")
	}
	smartCategory := ""
	if value, ok := strings.CutPrefix(folder, "smart:"); ok {
		smartCategory, folder = value, ""
	} else {
		folder = strings.TrimPrefix(folder, "folder:")
	}
	source, err := os.Open(path)
	if err != nil {
		return ImportResult{}, err
	}
	defer source.Close()
	temp, err := os.CreateTemp(s.Store.Root, "import-*")
	if err != nil {
		return ImportResult{}, errors.New("无法保存文件")
	}
	defer os.Remove(temp.Name())
	if _, err = io.Copy(temp, io.LimitReader(source, maxImportBytes+1)); err != nil {
		temp.Close()
		return ImportResult{}, errors.New("无法读取文件")
	}
	if err = temp.Close(); err != nil {
		return ImportResult{}, errors.New("保存失败")
	}
	d, status, err := s.importFileToCategory(ctx, temp.Name(), filepath.Base(path), library, allowLarge, folder, smartCategory)
	var large importError
	if errors.As(err, &large) && large.code == "large-paper" {
		return ImportResult{LargePaperPages: large.pages}, nil
	}
	if err != nil {
		return ImportResult{}, err
	}
	if status < 300 {
		s.connectorRevision.Add(1)
	}
	return ImportResult{Document: d}, nil
}
