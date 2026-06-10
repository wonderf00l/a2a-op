// Package httpserver выставляет поисковый сервис через HTTP REST.
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/mcp"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

// Server обслуживает REST эндпоинты /v1/agents/terms и /v1/agents/search.
type Server struct {
	httpSrv       *http.Server
	searchService *search.Service
	accessChecker *mcp.AccessChecker
	addr          string
	logger        zerolog.Logger
}

// NewServer создаёт HTTP сервер с /v1/agents/terms и /v1/agents/search.
func NewServer(searchSvc *search.Service, accessChecker *mcp.AccessChecker, addr string, logger zerolog.Logger) *Server {
	return &Server{
		searchService: searchSvc,
		accessChecker: accessChecker,
		addr:          addr,
		logger:        logger.With().Str("component", "http").Logger(),
	}
}

// Start запускает HTTP сервер на настроенном адресе.
func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("объявление tcp listener на адресе %s: %w", s.addr, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents/terms", s.handleTerms)
	mux.HandleFunc("/v1/agents/search", s.handleSearch)

	s.httpSrv = &http.Server{Handler: mux}

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.httpSrv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("исполнение http serve: %w", err)
	case <-time.After(200 * time.Millisecond):
		s.logger.Info().Str("addr", s.addr).Msg("HTTP REST сервер готов")

		return nil
	}
}

// Shutdown выполняет graceful shutdown HTTP сервера.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}

	if err := s.httpSrv.Shutdown(ctx); err != nil {
		return fmt.Errorf("http: graceful shutdown: %w", err)
	}

	return nil
}

// extractCN извлекает значение CN из DN-строки заголовка x-agent-CN.
// Принимает строку вида "CN=CI11111111,O=TestOrg,L=City,ST=State,C=US".
// Возвращает ошибку если CN= не найден.
func extractCN(header string) (string, error) {
	for _, part := range strings.Split(header, ",") {
		if cn, ok := strings.CutPrefix(strings.TrimSpace(part), "CN="); ok {
			return cn, nil
		}
	}

	return "", errors.New("CN not found")
}

// writeError записывает JSON ответ об ошибке с заданным HTTP статусом.
func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// handleTerms обрабатывает GET /v1/agents/terms?q=<query>&limit=<limit>.
func (s *Server) handleTerms(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не поддерживается, используйте GET")

		return
	}

	q := r.URL.Query().Get("q")
	limit := 0

	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		v, err := strconv.Atoi(limitStr)
		if err != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "INVALID_LIMIT", "limit должен быть неотрицательным целым числом")

			return
		}

		limit = v
	}

	s.logger.Debug().Str("handler", "GET /v1/agents/terms").Str("q", q).Int("limit", limit).Msg("запрос автодополнения")

	resp, err := s.searchService.Terms(r.Context(), search.TermsRequest{Q: q, Limit: limit})
	if err != nil {
		s.logger.Warn().Err(err).Msg("handleTerms: ошибка Terms")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleSearch обрабатывает POST /v1/agents/search.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не поддерживается, используйте POST")

		return
	}

	rawCN := r.Header.Get("x-agent-CN")
	cn, err := extractCN(rawCN)
	if err != nil {
		s.logger.Warn().Str("rawCN", rawCN).Msg("handleSearch: отсутствует или некорректный CN")
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "отсутствует или некорректный заголовок x-agent-CN")

		return
	}

	var req search.AgentSearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())

		return
	}

	if req.Text == "" && len(req.Skills) == 0 && len(req.Tags) == 0 {
		writeError(w, http.StatusBadRequest, "INVALID_QUERY", "необходимо указать хотя бы один из: text, skills, tags")

		return
	}

	s.logger.Debug().Str("handler", "POST /v1/agents/search").Str("cn", cn).Msg("поиск агентов")

	resp, err := s.searchService.Search(r.Context(), req)
	if err != nil {
		s.logger.Warn().Err(err).Msg("handleSearch: ошибка Search")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())

		return
	}

	// Фильтрация результатов по правилам доступа клиента.
	filtered := make([]search.AgentSearchItem, 0, len(resp.Items))
	for _, item := range resp.Items {
		allowed, aErr := s.accessChecker.CheckAccess(r.Context(), item.AgentID, cn)
		if aErr != nil {
			s.logger.Warn().Err(aErr).Str("agentId", item.AgentID).Msg("handleSearch: ошибка проверки доступа, пропускаем")

			continue
		}

		if !allowed {
			continue
		}

		filtered = append(filtered, item)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(search.AgentSearchResponse{Items: filtered})
}
