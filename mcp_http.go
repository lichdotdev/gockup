package gockup

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"

	"github.com/lichdotdev/gockup/store"
)

// defaultMCPAddr is where the window serves MCP unless -mcp says otherwise;
// a second window on another database takes another port.
const defaultMCPAddr = "127.0.0.1:7531"

// mcpBodyLimit bounds a request: an add_asset carries an image inline.
const mcpBodyLimit = 64 << 20

// MCPHandler serves the MCP tools over its streamable HTTP transport: one
// JSON-RPC request a POST, answered as JSON, no event stream.
func (r *Registry) MCPHandler(db *store.DB) http.Handler { return single(r).mcpHandler(db) }

func (sys *systems) mcpHandler(db *store.DB) http.Handler {
	s := &mcpServer{sys: sys, db: db}
	var serial sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// a page in a browser may post to localhost too: the spec asks the
		// server to refuse other origins (DNS rebinding)
		if o := req.Header.Get("Origin"); o != "" && !localOrigin(o) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(req.Body, mcpBodyLimit))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var rq rpcRequest
		if err := json.Unmarshal(body, &rq); err != nil {
			writeRPC(w, http.StatusBadRequest, rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			return
		}
		if rq.ID == nil {
			w.WriteHeader(http.StatusAccepted) // a notification
			return
		}
		// the tools were written for one request at a time, as stdio sends them
		serial.Lock()
		result, rerr := s.handle(rq)
		serial.Unlock()
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: rq.ID, Result: result, Error: rerr})
	})
}

func writeRPC(w http.ResponseWriter, code int, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(resp)
}

func localOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

// serveMCPHTTP serves MCP on addr from a connection of its own to the
// database at path, so the window sees its writes as another's, as it does
// the stdio server's. It returns at once; an error is why it could not.
func (sys *systems) serveMCPHTTP(path, addr string) error {
	db, err := store.Open(path)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		db.Close()
		return err
	}
	sys.mcpURL = "http://" + l.Addr().String() + "/mcp"
	go func() {
		err := http.Serve(l, sys.mcpHandler(db))
		if !errors.Is(err, net.ErrClosed) {
			db.Close()
		}
	}()
	return nil
}
