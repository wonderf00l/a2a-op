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
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

// Server обслуживает REST эндпоинты /v1/agents/{terms,search,list,get}.
type Server struct {
	httpSrv       *http.Server
	searchService *search.Service
	agentRepo     agententry.Reader
	accessChecker *mcp.AccessChecker
	addr          string
	logger        zerolog.Logger
}

// NewServer создаёт HTTP сервер с /v1/agents/{terms,search,list,get}.
func NewServer(
	searchSvc *search.Service,
	agentRepo agententry.Reader,
	accessChecker *mcp.AccessChecker,
	addr string,
	logger zerolog.Logger,
) *Server {
	return &Server{
		searchService: searchSvc,
		agentRepo:     agentRepo,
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
	mux.HandleFunc("/v1/agents", s.handleList)
	mux.HandleFunc("/v1/agents/", s.handleGet) // catches /v1/agents/<name>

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

		// Catch late errors and log them
		go func() {
			if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.logger.Error().Err(err).Msg("HTTP REST server runtime error")
			}
		}()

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
			if cn == "" {
				return "", errors.New("CN value is empty")
			}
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

	// Over-fetch intentionally: hidden candidates should not consume the user's requested limit before ACL filtering.
	originalLimit := req.Limit
	if originalLimit <= 0 {
		originalLimit = 3
	}
	req.Limit = 20

	resp, err := s.searchService.Search(r.Context(), req)
	if err != nil {
		var invalid search.InvalidQueryError
		if errors.As(err, &invalid) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"code":    invalid.Code,
				"message": invalid.Message,
			})
			return
		}
		s.logger.Warn().Err(err).Msg("handleSearch: ошибка Search")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())

		return
	}

	// Фильтрация результатов по правилам доступа клиента. Пишем единую
	// агрегированную запись о решении (registry.access.decision) — один формат
	// для всех каналов и эндпоинтов (HTTP /v1/agents{,/{name},/search}, MCP).
	totalBefore := len(resp.Items)
	allowedNames := make([]string, 0, totalBefore)
	deniedNames := make([]string, 0)
	filtered := make([]search.AgentSearchItem, 0, totalBefore)
	for _, item := range resp.Items {
		allowed, aErr := s.accessChecker.CheckAccess(r.Context(), item.AgentID, cn)
		if aErr != nil {
			s.logger.Warn().Err(aErr).Str("agentId", item.AgentID).Msg("handleSearch: ошибка проверки доступа, пропускаем")

			continue
		}

		if !allowed {
			deniedNames = append(deniedNames, item.AgentID)
			continue
		}

		filtered = append(filtered, item)
		allowedNames = append(allowedNames, item.AgentID)
		if len(filtered) >= originalLimit {
			break
		}
	}
	s.logger.Info().
		Str("op", "registry.access.decision").
		Str("channel", "http").
		Str("endpoint", "v1_agents_search").
		Str("client_cn", cn).
		Int("total", totalBefore).
		Strs("allowed", allowedNames).
		Strs("denied", deniedNames).
		Msg("v1_agents_search решение по доступу")

	resp.Items = filtered
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleList обрабатывает GET /v1/agents — список всех живых AgentCard,
// отфильтрованный по правам клиента. Возвращает массив agentCard JSON-объектов
// (то, что лежит в spec.agentCard каждого AgentEntry).
func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не поддерживается, используйте GET")

		return
	}

	rawCN := r.Header.Get("x-agent-CN")
	cn, err := extractCN(rawCN)
	if err != nil {
		s.logger.Warn().Str("rawCN", rawCN).Msg("handleList: отсутствует или некорректный CN")
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "отсутствует или некорректный заголовок x-agent-CN")

		return
	}

	entries, err := s.agentRepo.List(r.Context())
	if err != nil {
		s.logger.Warn().Err(err).Msg("handleList: ошибка List")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())

		return
	}

	totalBefore := len(entries)
	allowedNames := make([]string, 0, totalBefore)
	deniedNames := make([]string, 0)
	cards := make([]json.RawMessage, 0, totalBefore)
	for _, entry := range entries {
		agentID := entry.Spec.AgentId
		allowed, aErr := s.accessChecker.CheckAccess(r.Context(), agentID, cn)
		if aErr != nil {
			s.logger.Warn().Err(aErr).Str("agentId", agentID).Msg("handleList: ошибка проверки доступа, пропускаем")

			continue
		}

		if !allowed {
			deniedNames = append(deniedNames, agentID)
			continue
		}

		// spec.agentCard уже хранится как JSON-строка — пробрасываем как есть,
		// без повторного парсинга, чтобы не терять поля, которые добавятся в
		// будущих версиях A2A спецификации.
		cards = append(cards, json.RawMessage(entry.Spec.AgentCard))
		allowedNames = append(allowedNames, agentID)
	}
	s.logger.Info().
		Str("op", "registry.access.decision").
		Str("channel", "http").
		Str("endpoint", "v1_agents_list").
		Str("client_cn", cn).
		Int("total", totalBefore).
		Strs("allowed", allowedNames).
		Strs("denied", deniedNames).
		Msg("v1_agents_list решение по доступу")

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(cards)
}

// handleGet обрабатывает GET /v1/agents/{name} — точечный lookup карточки.
// Если агент не существует или клиенту запрещён доступ — отдаём 404 (не
// различаем эти случаи, чтобы не утекать информацию о существовании).
func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "метод не поддерживается, используйте GET")

		return
	}

	// Извлекаем {name} из path: /v1/agents/<name> → <name>.
	const prefix = "/v1/agents/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "путь не найден")

		return
	}
	name := strings.TrimPrefix(r.URL.Path, prefix)
	// Защищаем от случайных сегментов после имени (например /v1/agents/foo/bar).
	if name == "" || strings.Contains(name, "/") {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "имя агента обязательно и не должно содержать /")

		return
	}

	rawCN := r.Header.Get("x-agent-CN")
	cn, err := extractCN(rawCN)
	if err != nil {
		s.logger.Warn().Str("rawCN", rawCN).Msg("handleGet: отсутствует или некорректный CN")
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "отсутствует или некорректный заголовок x-agent-CN")

		return
	}

	// Repository ключи разнятся (EntryKey, nsName) и не совпадают с публичным
	// agentId, который ACL ожидает. Самое простое и semantically верное —
	// найти запись по agentId через List+filter. Размер каталога ограничен
	// (десятки/сотни агентов), это допустимо для read-API.
	entries, err := s.agentRepo.List(r.Context())
	if err != nil {
		s.logger.Warn().Err(err).Msg("handleGet: ошибка List")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())

		return
	}

	var foundCard string
	var found bool
	for i := range entries {
		if entries[i].Spec.AgentId == name {
			foundCard = entries[i].Spec.AgentCard
			found = true
			break
		}
	}

	if !found {
		s.logger.Info().
			Str("op", "registry.access.decision").
			Str("channel", "http").
			Str("endpoint", "v1_agents_get").
			Str("client_cn", cn).
			Int("total", 0).
			Strs("allowed", []string{}).
			Strs("denied", []string{}).
			Msg("v1_agents_get решение по доступу: агент не найден")
		writeError(w, http.StatusNotFound, "NOT_FOUND", "агент "+name+" не найден")

		return
	}

	allowed, aErr := s.accessChecker.CheckAccess(r.Context(), name, cn)
	if aErr != nil {
		s.logger.Warn().Err(aErr).Str("agentId", name).Msg("handleGet: ошибка проверки доступа")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", aErr.Error())

		return
	}

	if !allowed {
		s.logger.Info().
			Str("op", "registry.access.decision").
			Str("channel", "http").
			Str("endpoint", "v1_agents_get").
			Str("client_cn", cn).
			Int("total", 1).
			Strs("allowed", []string{}).
			Strs("denied", []string{name}).
			Msg("v1_agents_get решение по доступу")
		// 404 чтобы не утекать существование запрещённого агента.
		writeError(w, http.StatusNotFound, "NOT_FOUND", "агент "+name+" не найден")

		return
	}

	s.logger.Info().
		Str("op", "registry.access.decision").
		Str("channel", "http").
		Str("endpoint", "v1_agents_get").
		Str("client_cn", cn).
		Int("total", 1).
		Strs("allowed", []string{name}).
		Strs("denied", []string{}).
		Msg("v1_agents_get решение по доступу")

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(foundCard))
}
