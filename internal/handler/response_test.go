package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDatabaseErrorDistinguishesDisconnects(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cancel bool
		cause  error
		want   int
	}{
		{"client left", true, fmt.Errorf("query: %w", context.Canceled), 499},
		{"server cancelled", false, context.Canceled, 500},
		{"query timeout", false, context.DeadlineExceeded, 504},
		{"failure", false, errors.New("database unavailable"), 500},
		{"failure before cancellation", true, errors.New("database unavailable"), 500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/devices", nil)
			if tt.cancel {
				cancel()
			}
			DatabaseError(c, tt.cause, "查询设备列表失败")
			if w.Code != tt.want {
				t.Fatal(w.Code, tt.want)
			}
			if tt.want == 499 && w.Body.Len() != 0 {
				t.Fatal("response written after client left")
			}
		})
	}
}
