package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
)

const maxLineBytes = 10 * 1024 * 1024

type Handler func(ctx context.Context, params json.RawMessage) (any, *Error)

type Server struct {
	scanner *bufio.Scanner
	bw      *bufio.Writer

	writeMu  sync.Mutex
	errMu    sync.Mutex
	writeErr error

	handlersMu sync.RWMutex
	handlers   map[string]Handler
	async      map[string]bool

	background sync.WaitGroup
}

func NewServer(in io.Reader, out io.Writer) *Server {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)
	return &Server{
		scanner:  scanner,
		bw:       bufio.NewWriter(out),
		handlers: make(map[string]Handler),
		async:    make(map[string]bool),
	}
}

func (s *Server) Handle(method string, handler Handler) {
	s.handlersMu.Lock()
	defer s.handlersMu.Unlock()
	delete(s.async, method)
	if handler == nil {
		delete(s.handlers, method)
		return
	}
	s.handlers[method] = handler
}

// HandleAsync registers a handler that runs on its own goroutine, so a call that
// waits on the network does not hold back the requests behind it, such as stop.
func (s *Server) HandleAsync(method string, handler Handler) {
	s.Handle(method, handler)
	s.handlersMu.Lock()
	defer s.handlersMu.Unlock()
	s.async[method] = handler != nil
}

// Methods returns the registered handler names in sorted order. It is used by
// contract tests and introspection.
func (s *Server) Methods() []string {
	s.handlersMu.RLock()
	defer s.handlersMu.RUnlock()
	names := make([]string, 0, len(s.handlers))
	for name := range s.handlers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Serve reads NDJSON requests until EOF, cancellation, or an output error.
func (s *Server) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	defer s.background.Wait()
	for s.scanner.Scan() {
		if err := s.Err(); err != nil {
			return err
		}
		line := bytes.TrimSpace(s.scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		s.handleLine(ctx, line)
		if err := s.Err(); err != nil {
			return err
		}
	}
	if err := s.scanner.Err(); err != nil {
		return err
	}
	return s.Err()
}

// Notify writes a JSON-RPC notification to the output stream.
func (s *Server) Notify(method string, params any) error {
	if method == "" {
		return errors.New("notification method is empty")
	}
	return s.writeJSON(Notification{
		JSONRPC: JSONRPCVersion,
		Method:  method,
		Params:  params,
	})
}

func (s *Server) Err() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.writeErr
}

func (s *Server) setErr(err error) {
	s.errMu.Lock()
	if s.writeErr == nil {
		s.writeErr = err
	}
	s.errMu.Unlock()
}

func (s *Server) handleLine(ctx context.Context, line []byte) {
	if !json.Valid(line) {
		_ = s.writeError(json.RawMessage("null"), &Error{
			Code:    CodeParseError,
			Message: "parse error",
		})
		return
	}

	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		_ = s.writeError(json.RawMessage("null"), &Error{
			Code:    CodeInvalidRequest,
			Message: "invalid request",
			Data:    map[string]any{"detail": err.Error()},
		})
		return
	}

	hasID := len(req.ID) > 0
	if req.JSONRPC != JSONRPCVersion || req.Method == "" {
		id := req.ID
		if !hasID {
			id = json.RawMessage("null")
		}
		_ = s.writeError(id, &Error{
			Code:    CodeInvalidRequest,
			Message: "invalid request",
		})
		return
	}

	s.handlersMu.RLock()
	handler := s.handlers[req.Method]
	async := s.async[req.Method]
	s.handlersMu.RUnlock()

	if handler == nil {
		if hasID {
			_ = s.writeError(req.ID, &Error{
				Code:    CodeMethodNotFound,
				Message: fmt.Sprintf("method not found: %s", req.Method),
			})
		}
		return
	}

	respond := func() {
		result, rpcErr := invokeHandler(ctx, handler, req.Params)
		if !hasID {
			return
		}
		if rpcErr != nil {
			_ = s.writeError(req.ID, rpcErr)
			return
		}
		_ = s.writeResult(req.ID, result)
	}
	if async {
		s.background.Add(1)
		go func() {
			defer s.background.Done()
			respond()
		}()
		return
	}
	respond()
}

func invokeHandler(ctx context.Context, handler Handler, params json.RawMessage) (result any, rpcErr *Error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			rpcErr = &Error{
				Code:    CodeInternalError,
				Message: fmt.Sprintf("internal error: %v", recovered),
			}
		}
	}()
	return handler(ctx, params)
}

func (s *Server) writeResult(id json.RawMessage, result any) error {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return s.writeJSON(resultResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  result,
	})
}

func (s *Server) writeError(id json.RawMessage, rpcErr *Error) error {
	if len(id) == 0 || !json.Valid(id) {
		id = json.RawMessage("null")
	}
	return s.writeJSON(errorResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error:   rpcErr,
	})
}

func (s *Server) writeJSON(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		s.setErr(err)
		return err
	}
	line = append(line, '\n')

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.bw.Write(line); err != nil {
		s.setErr(err)
		return err
	}
	if err := s.bw.Flush(); err != nil {
		s.setErr(err)
		return err
	}
	return nil
}
