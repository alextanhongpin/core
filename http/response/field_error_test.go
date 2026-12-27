package response_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alextanhongpin/core/http/request"
	"github.com/alextanhongpin/core/http/response"
)

func TestErrorJSONFieldError(t *testing.T) {
	type input struct {
		Age    int8    `form:"age"`
		Limit  uint    `form:"limit"`
		Score  float64 `form:"score"`
		Active bool    `form:"active"`
	}
	form := func(r *http.Request, v any) error {
		r.Method = http.MethodPost
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return request.DecodeForm(r, v)
	}
	for field, value := range map[string]string{"age": "300", "limit": "-1", "score": "abc", "active": "abc"} {
		for name, decode := range map[string]func(*http.Request, any) error{"query": request.DecodeQuery, "form": form} {
			t.Run(name+"/"+field, func(t *testing.T) {
				r := httptest.NewRequest(http.MethodGet, "/?"+field+"="+value, nil)
				w := httptest.NewRecorder()
				response.ErrorJSON(w, decode(r, &input{}))
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"`+field+`":["invalid value"]`) {
					t.Fatalf("got %d %s", w.Code, w.Body)
				}
			})
		}
	}

	t.Run("unsupported field type", func(t *testing.T) {
		var v struct {
			Data map[string]string `form:"data"`
		}
		w := httptest.NewRecorder()
		response.ErrorJSON(w, request.DecodeQuery(httptest.NewRequest(http.MethodGet, "/?data=x", nil), &v))
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
	})
}
