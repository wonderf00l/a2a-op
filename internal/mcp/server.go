package mcp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/rs/zerolog"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

// Server — MCP сервер, выставляющий AgentEntry как MCP resources.
type Server struct {
	httpSrv       *http.Server
	agentsReader  agententry.Reader
	accessChecker *AccessChecker
	searchService *search.Service
	addr          string
	logger        zerolog.Logger
}

// NewServer создаёт новый MCP сервер.
func NewServer(
	agents agententry.Reader,
	accessRules accessrule.Reader,
	searchSvc *search.Service,
	addr string,
	logger zerolog.Logger,
) *Server {
	return &Server{
		agentsReader:  agents,
		accessChecker: &AccessChecker{rulesReader: accessRules},
		searchService: searchSvc,
		addr:          addr,
		logger:        logger.With().Str("component", "mcp").Logger(),
	}
}

// Shutdown выполняет graceful shutdown HTTP сервера.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}

	if err := s.httpSrv.Shutdown(ctx); err != nil {
		return fmt.Errorf("mcp: graceful shutdown: %w", err)
	}

	return nil
}

func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("объявление tcp listener на адресе %s: %w", s.addr, err)
	}

	mcpServer := server.NewMCPServer("a2a-agent-registry", "v1alpha2", server.WithHooks(&server.Hooks{}))

	mcpServer.GetHooks().AddAfterInitialize(
		func(_ context.Context, _ any, message *mcp.InitializeRequest, _ *mcp.InitializeResult) {
			s.logger.Debug().
				Str("handler", "initialize").
				Str("clientName", message.Params.ClientInfo.Name).
				Str("clientVersion", message.Params.ClientInfo.Version).
				Str("protocolVersion", message.Params.ProtocolVersion).
				Msg("инициализация соединения")
		})

	registerResources(s, mcpServer)

	httpHandler := server.NewStreamableHTTPServer(mcpServer)
	s.httpSrv = &http.Server{Handler: httpHandler}

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.httpSrv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("исполнение http serve: %w", err)
	case <-time.After(200 * time.Millisecond):
		s.logger.Info().Str("addr", s.addr).Msg("MCP-сервер готов")

		return nil
	}
}
