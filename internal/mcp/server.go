package mcp

import (
	"context"
	"encoding/json"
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
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/pkg/threadsafe"
)

// Server — MCP сервер, выставляющий AgentEntry как MCP resources.
type Server struct {
	httpSrv             *http.Server
	agentsReader        agententry.Reader
	accessChecker       *AccessChecker
	searchService       *search.Service
	addr                string
	logger              zerolog.Logger
	initializedSessions *threadsafe.Map[string, struct{}]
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
		agentsReader:        agents,
		accessChecker:       &AccessChecker{rulesReader: accessRules},
		searchService:       searchSvc,
		addr:                addr,
		logger:              logger.With().Str("component", "mcp").Logger(),
		initializedSessions: threadsafe.NewMap[string, struct{}](),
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

func (s *Server) registerInitializedHooks(mcpServer *server.MCPServer) {
	mcpServer.AddNotificationHandler("notifications/initialized", func(ctx context.Context, _ mcp.JSONRPCNotification) {
		session := server.ClientSessionFromContext(ctx)
		if session != nil {
			s.initializedSessions.Upsert(ctx, session.SessionID(), struct{}{}) //nolint:errcheck
			s.logger.Debug().
				Str("sessionID", session.SessionID()).
				Msg("клиент подтвердил инициализацию")
		}
	})

	mcpServer.GetHooks().AddOnUnregisterSession(func(ctx context.Context, session server.ClientSession) {
		s.initializedSessions.Delete(ctx, session.SessionID()) //nolint:errcheck
	})

	mcpServer.GetHooks().AddOnRequestInitialization(func(ctx context.Context, id any, message any) error {
		// пропускаем initialize — первый запрос, сессия ещё не подтверждена
		var baseMsg struct {
			Method string `json:"method"`
		}
		jsonData := message.(json.RawMessage)
		if json.Unmarshal(jsonData, &baseMsg) == nil && baseMsg.Method == string(mcp.MethodInitialize) {
			return nil
		}

		session := server.ClientSessionFromContext(ctx)
		if session == nil {
			return nil
		}

		if _, confirmed, _ := s.initializedSessions.Get(ctx, session.SessionID()); confirmed {
			return nil
		}

		s.logger.Warn().
			Str("sessionID", session.SessionID()).
			Msg("запрос до подтверждённой инициализации — отклонён")

		return fmt.Errorf("session not confirmed: client must send notifications/initialized after initialize")
	})
}

func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("объявление tcp listener на адресе %s: %w", s.addr, err)
	}

	mcpServer := server.NewMCPServer("a2a-agent-registry", "v1alpha2", server.WithHooks(&server.Hooks{}))

	s.registerInitializedHooks(mcpServer)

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
