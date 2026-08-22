package handler

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	sandboxStudioMaxWSMessage = 128 << 10
	sandboxStudioWSQueue      = 256
	sandboxStudioWriteWait    = 10 * time.Second
	sandboxStudioPongWait     = 45 * time.Second
	sandboxStudioPingPeriod   = 15 * time.Second
)

type SandboxStudioHandler struct {
	service  *service.SandboxStudioService
	upgrader websocket.Upgrader
}

func NewSandboxStudioHandler(studio *service.SandboxStudioService) *SandboxStudioHandler {
	return &SandboxStudioHandler{
		service: studio,
		upgrader: websocket.Upgrader{
			HandshakeTimeout: 10 * time.Second,
			ReadBufferSize:   4096,
			WriteBufferSize:  4096,
			// Origin is consumed and compared with the one-use ticket before
			// Upgrade. Returning true here avoids a second, divergent policy.
			CheckOrigin: func(*http.Request) bool { return true },
		},
	}
}

func (h *SandboxStudioHandler) Capabilities(c *gin.Context) {
	if h == nil || h.service == nil {
		c.Error(apperrors.NewServiceUnavailableError("Sandbox Studio is unavailable"))
		return
	}
	sessionID := c.Param("id")
	caps, err := h.service.Capabilities(c.Request.Context(), sessionID, c.Query("sandbox_config_id"))
	if err != nil {
		h.respondError(c, err)
		return
	}
	backends := make([]gin.H, 0, len(caps.Backends)+1)
	for _, backend := range caps.Backends {
		backends = append(backends, gin.H{
			"id": backend.ID, "name": backend.Name, "type": backend.Type,
			"available": backend.Available, "reason": backend.Reason,
		})
	}
	if caps.ConfigID != "" && len(caps.Backends) == 0 {
		backends = append(backends, gin.H{
			"id": caps.ConfigID, "name": string(caps.Backend), "type": caps.Backend,
			"available": caps.Enabled,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"session_id":                sessionID,
		"enabled":                   caps.Enabled,
		"terminal":                  caps.Terminal,
		"files":                     caps.Workspace,
		"artifacts":                 caps.Artifacts,
		"audit":                     true,
		"backends":                  backends,
		"default_sandbox_config_id": caps.ConfigID,
		"limits": gin.H{
			"max_terminals":            caps.Limits.MaxConcurrentTerminals,
			"max_concurrent_terminals": caps.Limits.MaxConcurrentTerminals,
			"idle_timeout_seconds":     caps.Limits.IdleTimeoutSeconds,
			"max_execution_seconds":    caps.Limits.MaxRuntimeSeconds,
			"max_runtime_seconds":      caps.Limits.MaxRuntimeSeconds,
			"max_file_size_bytes":      caps.Limits.MaxFileSizeBytes,
			"max_workspace_bytes":      caps.Limits.MaxWorkspaceBytes,
			"max_files":                caps.Limits.MaxFiles,
			"output_ring_bytes":        caps.Limits.OutputRingBytes,
			"cpu_time_millis":          caps.Limits.MaxCPUTimeMillis,
			"memory_bytes":             caps.Limits.MaxMemoryBytes,
			"disk_bytes":               caps.Limits.MaxDiskBytes,
		},
		"output_root": caps.OutputRoot,
	}})
}

func (h *SandboxStudioHandler) IssueTicket(c *gin.Context) {
	if h == nil || h.service == nil {
		c.Error(apperrors.NewServiceUnavailableError("Sandbox Studio is unavailable"))
		return
	}
	var req service.SandboxStudioTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.Error(apperrors.NewBadRequestError("invalid ticket request"))
		return
	}
	req.Origin = sandboxStudioRequestOrigin(c.Request)
	result, err := h.service.IssueTicket(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		h.respondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{
		"ticket":        result.Ticket,
		"expires_at":    result.ExpiresAt,
		"terminal_id":   strings.TrimSpace(req.TerminalID),
		"websocket_url": "/api/v1/sandbox-studio/ws",
	}})
}

func sandboxStudioRequestOrigin(request *http.Request) string {
	if request == nil {
		return ""
	}
	if origin := strings.TrimSpace(request.Header.Get("Origin")); origin != "" {
		return origin
	}
	scheme := "http"
	if request.TLS != nil {
		scheme = "https"
	} else if forwarded := strings.TrimSpace(strings.Split(request.Header.Get("X-Forwarded-Proto"), ",")[0]); forwarded == "http" || forwarded == "https" {
		scheme = forwarded
	}
	if request.Host == "" {
		return ""
	}
	return scheme + "://" + request.Host
}

func (h *SandboxStudioHandler) ListFiles(c *gin.Context) {
	entries, usage, err := h.service.ListWorkspace(c.Request.Context(), c.Param("id"), c.DefaultQuery("path", "."))
	if err != nil {
		h.respondError(c, err)
		return
	}
	items := make([]gin.H, 0, len(entries))
	for _, entry := range entries {
		kind := "file"
		if entry.Type == sandbox.RemoteEntryDir {
			kind = "directory"
		} else if entry.Type != sandbox.RemoteEntryFile {
			continue
		}
		logical := strings.TrimPrefix(path.Clean(entry.Path), sandbox.SessionOutputRoot+"/")
		if logical == entry.Path || logical == "." || logical == "" {
			continue
		}
		items = append(items, gin.H{
			"path": logical, "name": entry.Name, "kind": kind,
			"size": entry.Size, "modified_at": entry.ModTime,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"files": items, "usage": usage}})
}

func (h *SandboxStudioHandler) FileContent(c *gin.Context) {
	rawPath := c.Query("path")
	data, stat, err := h.service.ReadWorkspaceFile(c.Request.Context(), c.Param("id"), rawPath)
	if err != nil {
		h.respondError(c, err)
		return
	}
	contentType := http.DetectContentType(data)
	if byExtension := mime.TypeByExtension(strings.ToLower(path.Ext(rawPath))); byExtension != "" &&
		(contentType == "application/octet-stream" || strings.HasPrefix(contentType, "text/plain")) {
		contentType = byExtension
	}
	fileName := sanitizeStudioDownloadName(path.Base(rawPath))
	applySandboxStudioFileHeaders(c.Writer.Header(), contentType, fileName)
	if stat != nil && stat.Size >= 0 {
		c.Header("Content-Length", strconv.FormatInt(int64(len(data)), 10))
	}
	c.Data(http.StatusOK, contentType, data)
}

func applySandboxStudioFileHeaders(header http.Header, contentType, fileName string) {
	header.Set("Content-Type", contentType)
	// The SPA fetches bytes and previews them from a Blob/srcdoc boundary.
	// Never render a workspace file directly at the authenticated application
	// origin: a crafted HTML or SVG URL would otherwise inherit the main site's
	// cookies and storage when opened in a tab.
	header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, fileName))
	header.Set("Cache-Control", "private, no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
}

func sanitizeStudioDownloadName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == '/' {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || name == "." {
		return "artifact"
	}
	return name
}

func (h *SandboxStudioHandler) UploadFile(c *gin.Context) {
	caps, err := h.service.Capabilities(c.Request.Context(), c.Param("id"), "")
	if err != nil {
		h.respondError(c, err)
		return
	}
	limit := caps.Limits.MaxFileSizeBytes
	if limit <= 0 {
		limit = types.DefaultSandboxStudioMaxFileSizeBytes
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(1<<20))
	header, err := c.FormFile("file")
	if err != nil {
		c.Error(apperrors.NewBadRequestError("file is required or exceeds the configured limit"))
		return
	}
	name := strings.TrimSpace(header.Filename)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		c.Error(apperrors.NewBadRequestError("invalid file name"))
		return
	}
	reader, err := header.Open()
	if err != nil {
		h.respondError(c, err)
		return
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(data)) > limit {
		c.Error(apperrors.NewBadRequestError("file exceeds the configured limit"))
		return
	}
	directory := strings.TrimSpace(c.PostForm("path"))
	destination := name
	if directory != "" && directory != "." {
		destination = strings.TrimSuffix(directory, "/") + "/" + name
	}
	if err := h.service.WriteWorkspaceFile(c.Request.Context(), c.Param("id"), destination, data); err != nil {
		h.respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{"path": destination}})
}

func (h *SandboxStudioHandler) CreateDirectory(c *gin.Context) {
	var req struct {
		Path string `json:"path" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("path is required"))
		return
	}
	if err := h.service.MkdirWorkspace(c.Request.Context(), c.Param("id"), req.Path); err != nil {
		h.respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true})
}

func (h *SandboxStudioHandler) MoveFile(c *gin.Context) {
	var req struct {
		Path    string `json:"path" binding:"required"`
		NewPath string `json:"new_path" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("path and new_path are required"))
		return
	}
	if err := h.service.RenameWorkspace(c.Request.Context(), c.Param("id"), req.Path, req.NewPath); err != nil {
		h.respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *SandboxStudioHandler) DeleteFile(c *gin.Context) {
	if err := h.service.RemoveWorkspace(c.Request.Context(), c.Param("id"), c.Query("path")); err != nil {
		h.respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *SandboxStudioHandler) ListArtifacts(c *gin.Context) {
	items, err := h.service.ListArtifacts(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"artifacts": items}})
}

func (h *SandboxStudioHandler) ListAudit(c *gin.Context) {
	afterID, _ := strconv.ParseUint(firstNonEmpty(c.Query("cursor"), c.Query("after_id")), 10, 64)
	limit, _ := strconv.Atoi(c.Query("limit"))
	entries, next, err := h.service.ListAudit(
		c.Request.Context(), c.Param("id"), afterID, limit,
		types.AuditAction(c.Query("action")), types.AuditOutcome(c.Query("outcome")),
	)
	if err != nil {
		h.respondError(c, err)
		return
	}
	items := make([]gin.H, 0, len(entries))
	for _, entry := range entries {
		details, _ := entry.Details.Map()
		items = append(items, gin.H{
			"id": entry.ID, "action": entry.Action, "outcome": entry.Outcome,
			"actor_user_id": entry.ActorUserID, "created_at": entry.CreatedAt,
			"terminal_id": details["terminal_id"], "command": details["command_summary"],
			"target_path": details["path"], "exit_code": details["exit_code"],
			"duration_ms": details["duration_ms"], "details": details,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items, "next_cursor": next}})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

type sandboxStudioClientFrame struct {
	Type             string                 `json:"type"`
	TenantID         *uint64                `json:"tenant_id,omitempty"`
	SessionID        string                 `json:"session_id,omitempty"`
	TerminalID       string                 `json:"terminal_id,omitempty"`
	LastSeq          uint64                 `json:"last_seq,omitempty"`
	LastExecutionSeq uint64                 `json:"last_execution_seq,omitempty"`
	Cols             uint32                 `json:"cols,omitempty"`
	Rows             uint32                 `json:"rows,omitempty"`
	Data             string                 `json:"data,omitempty"`
	Signal           sandbox.TerminalSignal `json:"signal,omitempty"`
}

func (h *SandboxStudioHandler) WebSocket(c *gin.Context) {
	if h == nil || h.service == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	ticket, err := h.service.ConsumeTicket(c.Query("ticket"), c.GetHeader("Origin"))
	if err != nil {
		c.Status(http.StatusForbidden)
		return
	}
	connection, err := h.upgrader.Upgrade(c.Writer, c.Request, http.Header{
		"Cache-Control": []string{"no-store"},
	})
	if err != nil {
		return
	}
	defer connection.Close()
	connection.SetReadLimit(sandboxStudioMaxWSMessage)
	_ = connection.SetReadDeadline(time.Now().Add(sandboxStudioPongWait))
	connection.SetPongHandler(func(string) error {
		return connection.SetReadDeadline(time.Now().Add(sandboxStudioPongWait))
	})

	ctx, cancel := context.WithCancel(ContextFromTicket(c.Request.Context(), ticket))
	defer cancel()
	var first sandboxStudioClientFrame
	_ = connection.SetReadDeadline(time.Now().Add(15 * time.Second))
	if err := connection.ReadJSON(&first); err != nil {
		return
	}
	_ = connection.SetReadDeadline(time.Now().Add(sandboxStudioPongWait))
	if !validSandboxStudioClientScope(first, ticket) {
		_ = connection.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session scope mismatch"),
			time.Now().Add(sandboxStudioWriteWait))
		return
	}

	var subscription *service.SandboxStudioTerminalSubscription
	switch first.Type {
	case "open":
		subscription, err = h.service.OpenTerminal(ctx, ticket, service.SandboxStudioTerminalOpenRequest{
			Cols: first.Cols, Rows: first.Rows, LastSeq: first.LastSeq,
		})
	case "attach":
		subscription, err = h.service.AttachTerminal(ctx, ticket, first.TerminalID, first.LastSeq)
	default:
		err = fmt.Errorf("first frame must be open or attach")
	}
	if err != nil {
		_ = connection.WriteJSON(gin.H{"type": "error", "message": err.Error(), "fatal": true})
		return
	}
	defer subscription.Close()

	writeQueue := make(chan any, sandboxStudioWSQueue)
	writerDone := make(chan error, 1)
	go sandboxStudioWSWriter(ctx, connection, writeQueue, writerDone)
	enqueue := func(value any) bool {
		select {
		case writeQueue <- value:
			return true
		case <-ctx.Done():
			return false
		default:
			cancel() // reconnect replay is safer than silent output loss
			return false
		}
	}
	if subscription.Truncated {
		enqueue(gin.H{"type": "error", "code": "replay_truncated", "message": "older terminal output is unavailable", "fatal": false})
	}
	for _, frame := range subscription.Replay {
		if !enqueue(frame) {
			return
		}
	}

	execution := h.service.SubscribeExecutions(ticket, first.LastExecutionSeq)
	if execution != nil {
		defer execution.Close()
		if execution.Truncated {
			enqueue(gin.H{"type": "error", "code": "execution_replay_truncated", "message": "older agent output is unavailable", "fatal": false})
		}
		for _, event := range execution.Replay {
			enqueue(sandboxStudioExecutionFrame(subscription.TerminalID, event))
		}
	}

	go func() {
		for {
			select {
			case frame, ok := <-subscription.Events:
				if !ok {
					cancel()
					return
				}
				if !enqueue(frame) {
					return
				}
			case <-subscription.Done:
				// Exit was published just before Done; give the queue read a chance.
				select {
				case frame := <-subscription.Events:
					enqueue(frame)
				default:
				}
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	if execution != nil {
		go func() {
			for {
				select {
				case event, ok := <-execution.Events:
					if !ok || !enqueue(sandboxStudioExecutionFrame(subscription.TerminalID, event)) {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	for {
		var frame sandboxStudioClientFrame
		if err := connection.ReadJSON(&frame); err != nil {
			cancel()
			return
		}
		_ = connection.SetReadDeadline(time.Now().Add(sandboxStudioPongWait))
		if !validSandboxStudioClientScope(frame, ticket) ||
			(frame.TerminalID != "" && frame.TerminalID != subscription.TerminalID) {
			enqueue(gin.H{"type": "error", "code": "scope_mismatch", "message": "terminal scope mismatch", "fatal": true})
			cancel()
			return
		}
		switch frame.Type {
		case "stdin":
			data, decodeErr := base64.StdEncoding.DecodeString(frame.Data)
			if decodeErr != nil {
				err = fmt.Errorf("invalid stdin encoding")
			} else {
				err = h.service.SendTerminalInput(ctx, ticket, subscription.TerminalID, data)
			}
		case "resize":
			err = h.service.ResizeTerminal(ctx, ticket, subscription.TerminalID, frame.Cols, frame.Rows)
		case "signal":
			err = h.service.SignalTerminal(ctx, ticket, subscription.TerminalID, frame.Signal)
		case "heartbeat":
			err = nil
			enqueue(gin.H{"type": "heartbeat", "terminal_id": subscription.TerminalID, "timestamp": time.Now().UTC()})
		default:
			err = fmt.Errorf("unsupported frame type %q", frame.Type)
		}
		if err != nil {
			enqueue(gin.H{"type": "error", "code": "frame_rejected", "message": err.Error(), "fatal": false})
		}
		select {
		case <-writerDone:
			cancel()
			return
		default:
		}
	}
}

func ContextFromTicket(parent context.Context, ticket service.SandboxStudioTicket) context.Context {
	return service.ContextFromSandboxStudioTicket(parent, ticket)
}

func validSandboxStudioClientScope(frame sandboxStudioClientFrame, ticket service.SandboxStudioTicket) bool {
	if frame.TenantID != nil && *frame.TenantID != ticket.TenantID {
		return false
	}
	return frame.SessionID == "" || frame.SessionID == ticket.SessionID
}

func sandboxStudioWSWriter(
	ctx context.Context, connection *websocket.Conn, queue <-chan any, done chan<- error,
) {
	ticker := time.NewTicker(sandboxStudioPingPeriod)
	defer ticker.Stop()
	// Closing here unblocks the reader immediately when the writer fails or a
	// slow subscription is cancelled, allowing the browser to reconnect and
	// replay instead of waiting for the read deadline.
	defer connection.Close()
	for {
		select {
		case value := <-queue:
			_ = connection.SetWriteDeadline(time.Now().Add(sandboxStudioWriteWait))
			if err := connection.WriteJSON(value); err != nil {
				done <- err
				return
			}
		case <-ticker.C:
			if err := connection.WriteControl(websocket.PingMessage, nil, time.Now().Add(sandboxStudioWriteWait)); err != nil {
				done <- err
				return
			}
		case <-ctx.Done():
			done <- ctx.Err()
			return
		}
	}
}

func sandboxStudioExecutionFrame(terminalID string, event sandbox.ExecutionEvent) gin.H {
	frame := gin.H{
		"type":          service.SandboxStudioFrameExecution,
		"terminal_id":   terminalID,
		"status":        string(event.Type),
		"timestamp":     event.At,
		"provider_id":   event.ProviderID,
		"execution_seq": event.Sequence,
	}
	if event.Type == sandbox.ExecutionEventStdout || event.Type == sandbox.ExecutionEventStderr {
		// Render skill output in the same terminal without sharing the PTY replay
		// sequence space. Omitting seq makes the client reducer accept it while
		// terminal last_seq remains suitable for PTY reconnect.
		frame["type"] = string(event.Type)
		frame["data"] = base64.StdEncoding.EncodeToString(event.Data)
	}
	if event.Exit != nil {
		frame["exit_code"] = event.Exit.ExitCode
	}
	return frame
}

func (h *SandboxStudioHandler) respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSandboxStudioInvalidPath),
		errors.Is(err, service.ErrSandboxStudioPathEscape),
		errors.Is(err, sandbox.ErrStudioWorkspacePath),
		errors.Is(err, service.ErrSandboxStudioFileTypeDenied):
		c.Error(apperrors.NewBadRequestError("invalid sandbox workspace path or file type"))
	case errors.Is(err, service.ErrSandboxStudioQuotaExceeded):
		c.Error(apperrors.NewBadRequestError("sandbox workspace quota exceeded"))
	case errors.Is(err, service.ErrSandboxStudioTerminalLimit):
		c.Error(apperrors.NewTooManyRequestsError("sandbox terminal limit reached"))
	case errors.Is(err, service.ErrSandboxStudioDisabled),
		errors.Is(err, service.ErrSandboxStudioTerminalUnsupported),
		errors.Is(err, service.ErrSandboxStudioWorkspaceUnsupported):
		c.Error(apperrors.NewServiceUnavailableError(err.Error()))
	case errors.Is(err, service.ErrSandboxStudioTerminalNotFound),
		errors.Is(err, service.ErrSandboxStudioTerminalExited),
		errors.Is(err, sandbox.ErrSandboxConfigNotFound),
		sandbox.IsRemoteNotFound(err):
		// Keep guessed cross-tenant session/terminal IDs indistinguishable from
		// absent resources.
		c.Error(apperrors.NewNotFoundError("sandbox resource not found"))
	case errors.Is(err, service.ErrSandboxStudioIdentityMissing):
		c.Error(apperrors.NewNotFoundError("sandbox resource not found"))
	case sandbox.IsRemoteInvalidRequest(err):
		c.Error(apperrors.NewBadRequestError("sandbox provider rejected the request"))
	default:
		c.Error(apperrors.NewInternalServerError("Sandbox Studio request failed"))
	}
}
