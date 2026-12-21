package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/cmd/neoread-macos/nativeclient"
	"neoread.local/server/cmd/neoread-macos/nativeui"
)

type citeEvent struct {
	Type        string `json:"type"`
	Transaction string `json:"transaction,omitempty"`
	Command     string `json:"command,omitempty"`
	DocumentID  string `json:"documentId,omitempty"`
	Client      string `json:"client,omitempty"`
}

type citationSession struct {
	command citeEvent
	window  *mygo.Window
	ready   bool
	pending []citeEvent
	timer   *time.Timer
}

type citationService struct {
	mu      sync.Mutex
	server  *localServer
	cancel  context.CancelFunc
	current *citationSession
}

var citationEvent = mygo.NewEvent[citeEvent]("neoread:citation-event")

func startCitationService(server *localServer) *citationService {
	ctx, cancel := context.WithCancel(context.Background())
	service := &citationService{server: server, cancel: cancel}
	go service.loop(ctx)
	return service
}

func (s *citationService) stop() {
	if s == nil {
		return
	}
	s.cancel()
	s.mu.Lock()
	session := s.current
	s.current = nil
	s.mu.Unlock()
	if session != nil {
		s.destroy(session)
	}
}

func (s *citationService) loop(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.consume(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("citation.stream_disconnected", "error", err.Error())
		}
		s.mu.Lock()
		session := s.current
		s.current = nil
		s.mu.Unlock()
		if session != nil {
			s.destroy(session)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (s *citationService) consume(ctx context.Context) error {
	req, err := s.server.request(ctx, http.MethodGet, "/api/cite/events", nil)
	if err != nil {
		return err
	}
	res, err := s.server.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("citation stream unavailable")
	}
	return readCiteEvents(res.Body, s.onEvent)
}

func readCiteEvents(body io.Reader, onEvent func(citeEvent)) error {
	reader := bufio.NewReader(body)
	var data bytes.Buffer
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if data.Len() > 0 {
				var event citeEvent
				if json.Unmarshal(data.Bytes(), &event) == nil {
					onEvent(event)
				}
				data.Reset()
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
}

func (s *citationService) onEvent(event citeEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if event.Type == "focus" {
		if s.current != nil && s.current.window != nil {
			win := s.current.window
			go func() {
				win.Show()
				win.Focus()
			}()
		}
		return
	}
	if event.Type == "aborted" {
		if s.current != nil && s.current.command.Transaction == event.Transaction {
			session := s.current
			s.current = nil
			go s.destroy(session)
		}
		return
	}
	if event.Type != "command" {
		return
	}
	if s.current != nil && s.current.command.Transaction == event.Transaction {
		return
	}
	if s.current != nil {
		prev := s.current
		s.current = nil
		go s.destroy(prev)
	}
	session := &citationSession{command: event}
	s.current = session
	session.timer = time.AfterFunc(15*time.Second, func() {
		s.fail(session, "citation.window_timeout")
	})
	go s.open(session)
}

func (s *citationService) open(session *citationSession) {
	client := nativeclient.New(s.server.url, s.server.token, s.server.client)
	var win *mygo.Window
	panelState := nativeui.NewCitationPanelState(
		nativeui.CitationCommand{
			Transaction: session.command.Transaction,
			Command:     session.command.Command,
			DocumentID:  session.command.DocumentID,
			Client:      session.command.Client,
		},
		client,
		func(ctx context.Context, op map[string]any) (json.RawMessage, error) {
			return client.CiteOp(ctx, session.command.Transaction, op)
		},
		func(errText string) {
			go func() {
				if errText != "" {
					slog.Warn("native.cite.failed", "command", session.command.Command, "client", session.command.Client)
				} else {
					slog.Info("native.cite.finish", "command", session.command.Command, "client", session.command.Client)
				}
				_ = s.complete(win, session.command.Transaction, errText)
			}()
		},
	)

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:             "引注",
		Width:             680,
		Height:            560,
		Hidden:            false,
		Frameless:         true,
		Transparent:       true,
		BackgroundColor:   "#00000000",
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		Panel:             true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		Content:           ui.View(nativeui.CitationPanelView(panelState)),
	})
	win.SetVisibleOnAllWorkspaces(true)
	win.OnClosed(func() {
		s.fail(session, "citation.window_closed")
	})
	s.mu.Lock()
	active := s.current == session
	if active {
		session.window = win
		session.ready = true
		if session.timer != nil {
			session.timer.Stop()
		}
	}
	s.mu.Unlock()
	if !active {
		win.Destroy()
		return
	}
	_ = s.setSize(win, 680, 560)
	win.Show()
	win.Focus()
}

func (s *citationService) ready(window *mygo.Window) {
	s.mu.Lock()
	session := s.current
	if session == nil || session.window != window || session.ready {
		s.mu.Unlock()
		return
	}
	session.ready = true
	if session.timer != nil {
		session.timer.Stop()
	}
	command := session.command
	pending := session.pending
	session.pending = nil
	s.mu.Unlock()
	_ = citationEvent.Emit(window, command)
	for _, event := range pending {
		_ = citationEvent.Emit(window, event)
	}
}

func (s *citationService) complete(window *mygo.Window, transaction, errorText string) error {
	s.mu.Lock()
	session := s.current
	if session == nil || session.window != window || session.command.Transaction != transaction {
		s.mu.Unlock()
		return fmt.Errorf("Invalid completion")
	}
	s.current = nil
	s.mu.Unlock()
	s.destroy(session)
	return s.finish(transaction, errorText)
}

func (s *citationService) fail(session *citationSession, reason string) {
	s.mu.Lock()
	if s.current != session {
		s.mu.Unlock()
		return
	}
	s.current = nil
	s.mu.Unlock()
	slog.Warn(reason)
	s.destroy(session)
	_ = s.finish(session.command.Transaction, "NeoRead 引用窗口已关闭或无法加载，请重试")
}

func (s *citationService) destroy(session *citationSession) {
	s.mu.Lock()
	timer := session.timer
	window := session.window
	session.timer = nil
	session.window = nil
	s.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if window != nil {
		window.Destroy()
	}
}

func (s *citationService) finish(transaction, errorText string) error {
	body, _ := json.Marshal(map[string]any{"activate": true, "error": errorText})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := s.server.request(ctx, http.MethodPost, "/api/cite/transactions/"+url.PathEscape(transaction)+"/complete", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.server.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusGone {
		return fmt.Errorf("completion failed")
	}
	return nil
}

func (s *citationService) setVisible(window *mygo.Window, visible bool) error {
	s.mu.Lock()
	session := s.current
	ok := session != nil && session.window == window
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("Invalid sender")
	}
	if !visible {
		window.Hide()
		return nil
	}
	window.Show()
	window.Focus()
	return nil
}

func (s *citationService) setSize(window *mygo.Window, width, height float64) error {
	if !(width > 0 && height > 0) {
		return fmt.Errorf("Invalid size")
	}
	s.mu.Lock()
	session := s.current
	ok := session != nil && session.window == window
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("Invalid sender")
	}
	display := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	if window.IsVisible() {
		bounds := window.Bounds()
		display = mygo.Screen.DisplayNearestPoint(mygo.Point{X: bounds.X + bounds.Width/2, Y: bounds.Y + bounds.Height/2})
	}
	area := display.WorkArea
	w := int(width)
	h := int(height)
	if w > area.Width {
		w = area.Width
	}
	if h > area.Height {
		h = area.Height
	}
	x := area.X + (area.Width-w)/2
	y := area.Y + (area.Height-h)/2
	window.SetBounds(mygo.Rectangle{X: x, Y: y, Width: w, Height: h})
	return nil
}
