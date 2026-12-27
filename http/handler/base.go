// Package handler provides a base controller for HTTP handlers with common
// functionality including JSON handling, error management, and structured logging.
package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/alextanhongpin/core/http/request"
	"github.com/alextanhongpin/core/http/requestid"
	"github.com/alextanhongpin/core/http/response"
	"github.com/alextanhongpin/errors/cause"
	"github.com/alextanhongpin/errors/codes"
)

// BaseHandler provides common HTTP handler functionality including JSON processing,
// error handling, response formatting, and structured logging.
//
// It serves as a foundation for building REST API controllers with consistent
// error handling, logging, and response patterns.
//
// Example usage:
//
//	type UserController struct {
//		handler.BaseHandler
//		userService *UserService
//	}
//
//	func NewUserController(userService *UserService) *UserController {
//		return &UserController{
//			BaseHandler: handler.BaseHandler{}.WithLogger(slog.Default()),
//			userService: userService,
//		}
//	}
//
//	func (c *UserController) CreateUser(w http.ResponseWriter, r *http.Request) {
//		var req CreateUserRequest
//		if err := c.ReadJSON(r, &req); err != nil {
//			c.Next(w, r, err)
//			return
//		}
//
//		user, err := c.userService.Create(r.Context(), req)
//		if err != nil {
//			c.Next(w, r, err)
//			return
//		}
//
//		c.JSON(w, user, http.StatusCreated)
//	}
type BaseHandler struct {
	logger *slog.Logger
}

// WithLogger returns a new BaseHandler with the provided logger.
// This enables structured logging for all handler operations.
//
// Example:
//
//	handler := BaseHandler{}.WithLogger(slog.Default())
func (h BaseHandler) WithLogger(logger *slog.Logger) BaseHandler {
	h.logger = logger
	return h
}

func (h BaseHandler) Logger() *slog.Logger {
	return h.logger
}

// ReadJSON decodes JSON from the request body into the provided struct.
// It does not check the Content-Type header. Pass its errors to Next or
// ErrorJSON, which answer with 400 or 413 for a bad body.
//
// The req parameter should be a pointer to a struct that implements
// validation if needed (e.g., has a Validate() error method).
//
// Example:
//
//	var req CreateUserRequest
//	if err := c.ReadJSON(r, &req); err != nil {
//		c.Next(w, r, err)
//		return
//	}
func (h BaseHandler) ReadJSON(r *http.Request, req any) error {
	return request.DecodeJSON(r, req)
}

// ErrorJSON writes an error response in JSON format.
// It automatically determines the appropriate HTTP status code based on the error type.
//
// Supports:
// - Validation errors (400 Bad Request)
// - Request bodies that cannot be decoded (400 or 413)
// - Cause errors with specific codes
// - Generic errors (500 Internal Server Error)
//
// Example:
//
//	c.ErrorJSON(w, cause.New(codes.NotFound, "user/not_found", "User not found"))
func (h BaseHandler) ErrorJSON(w http.ResponseWriter, err error) {
	response.ErrorJSON(w, err)
}

// NoContent writes a 204 No Content response.
// Typically used for successful DELETE operations or updates with no response body.
//
// Example:
//
//	c.NoContent(w) // 204 No Content
func (h BaseHandler) NoContent(w http.ResponseWriter) {
	response.NoContent(w)
}

// Next handles error processing and logging, then writes an appropriate error response.
// This is the central error handling method that should be called whenever an error occurs.
//
// It provides intelligent error categorization and logging:
// - Validation errors: logged as warnings with 400 status
// - Undecodable request bodies: logged as warnings with 400 or 413 status
// - Cause errors: logged as errors with mapped HTTP status codes
// - Generic errors: logged as errors with 500 status
//
// The method automatically logs relevant request context including method, path, and pattern.
//
// Example:
//
//	if err := c.userService.GetUser(ctx, id); err != nil {
//		c.Next(w, r, err)
//		return
//	}
func (h BaseHandler) Next(w http.ResponseWriter, r *http.Request, err error) {
	if h.logger != nil {
		attrs := []any{
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.String("pattern", r.Pattern),
		}

		var ve interface {
			Map() map[string][]string
		}
		var va interface {
			Map() map[string]any
		}
		var c *cause.Error
		var b *request.BodyError

		switch {
		case errors.As(err, &ve), errors.As(err, &va):
			// Validation errors are client errors: log them as warnings.
			var fields any
			if ve != nil {
				fields = ve.Map()
			} else {
				fields = va.Map()
			}
			h.logger.WarnContext(r.Context(), "validation error occurred",
				append(attrs,
					slog.Any("errors", fields),
					slog.Int("code", http.StatusBadRequest),
				)...,
			)
		case errors.As(err, &c):
			h.logger.ErrorContext(r.Context(), "error occurred",
				append(attrs,
					slog.Any("err", c),
					slog.Int("code", codes.HTTP(c.Code)),
				)...,
			)
		case errors.As(err, &b) && b.StatusCode() < http.StatusInternalServerError:
			h.logger.WarnContext(r.Context(), "invalid request body",
				append(attrs,
					slog.Any("err", err),
					slog.Int("code", b.StatusCode()),
				)...,
			)
		default:
			// For any other error, we log it as an error.
			h.logger.ErrorContext(r.Context(), "internal error occurred",
				append(attrs,
					slog.Any("err", err),
					slog.Int("code", http.StatusInternalServerError),
				)...,
			)
		}
	}

	h.ErrorJSON(w, err)
}

// GetRequestID returns the request ID stored by requestid.Handler, or else
// the X-Request-ID header if it passes requestid.Valid. Unvalidated client
// headers are never returned, so the value is safe to log and echo.
//
// Example:
//
//	if requestID := c.GetRequestID(r); requestID != "" {
//		// Use request ID for logging or response headers
//	}
func (h BaseHandler) GetRequestID(r *http.Request) string {
	if id, ok := requestid.Context.Value(r.Context()); ok {
		return id
	}
	if id := r.Header.Get("X-Request-ID"); requestid.Valid(id) {
		return id
	}
	return ""
}

// SetRequestID sets the request ID in the response headers for client correlation.
//
// Example:
//
//	c.SetRequestID(w, requestID)
func (h BaseHandler) SetRequestID(w http.ResponseWriter, requestID string) {
	if requestID != "" {
		w.Header().Set("X-Request-ID", requestID)
	}
}

// JSON writes a JSON response with status code.
// This is an alias for OK method for better semantic clarity.
//
// Example:
//
//	c.JSON(w, users, 200)
func (h BaseHandler) JSON(w http.ResponseWriter, data any, code int) {
	response.JSON(w, data, code)
}

// Body writes a JSON response with a structured body.
// It wraps the data in a response.Body struct, which includes a Data field.
// This is useful for consistent API responses that include metadata or additional fields.
func (h BaseHandler) Body(w http.ResponseWriter, data any, code int) {
	response.JSON(w, &response.Body[any]{Data: data}, code)
}

// ErrorHandler wraps a handler function and automatically handles errors.
func (h BaseHandler) ErrorHandler(next func(w http.ResponseWriter, r *http.Request) error) http.Handler {
	return http.HandlerFunc(h.ErrorHandlerFunc(next))
}

// ErrorHandlerFunc wraps a handler function and automatically handles errors.
func (h BaseHandler) ErrorHandlerFunc(next func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := next(w, r); err != nil {
			h.Next(w, r, err)
		}
	}
}
