// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package sparrow

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"

	"github.com/telekom/sparrow/pkg/checks"
	"github.com/telekom/sparrow/pkg/checks/runtime"
	"github.com/telekom/sparrow/pkg/db"
)

func TestSparrow_handleOpenAPI(t *testing.T) {
	s := Sparrow{
		controller: &ChecksController{
			checks: runtime.Checks{},
		},
	}

	type args struct {
		request  *http.Request
		response *httptest.ResponseRecorder
		headers  map[string]string
	}

	type test struct {
		name        string
		args        args
		decoder     func([]byte, any) error
		contentType string
	}

	tests := []test{
		{
			name:        "yaml is default",
			args:        args{request: httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/openapi.yaml", http.NoBody), response: httptest.NewRecorder()},
			decoder:     yaml.Unmarshal,
			contentType: "text/yaml",
		},
		{
			name:        "set json via accept header",
			args:        args{request: httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/openapi.yaml", http.NoBody), response: httptest.NewRecorder(), headers: map[string]string{"Accept": applicationJSON}},
			decoder:     json.Unmarshal,
			contentType: applicationJSON,
		},
		{
			name:        "set yaml via accept header",
			args:        args{request: httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/openapi.yaml", http.NoBody), response: httptest.NewRecorder(), headers: map[string]string{"Accept": "text/yaml"}},
			decoder:     yaml.Unmarshal,
			contentType: "text/yaml",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for h, v := range tt.args.headers {
				tt.args.request.Header.Add(h, v)
			}

			s.handleOpenAPI(tt.args.response, tt.args.request)

			assert.Equal(t, http.StatusOK, tt.args.response.Code)
			assert.Equal(t, tt.contentType, tt.args.response.Header().Get("Content-Type"))

			var doc openapi3.T
			require.NoError(t, tt.decoder(tt.args.response.Body.Bytes(), &doc))
			assert.Equal(t, oapiBoilerplate.OpenAPI, doc.OpenAPI)
			assert.Equal(t, oapiBoilerplate.Info, doc.Info)
			assert.NotNil(t, doc.Paths)

			if tt.contentType == "text/yaml" {
				assert.Contains(t, tt.args.response.Body.String(), "\n    title: ")
			}
		})
	}
}

func TestSparrow_handleCheckMetrics(t *testing.T) {
	tests := []struct {
		name     string
		want     []byte
		wantCode int
	}{
		{
			name:     "no data",
			wantCode: http.StatusNotFound,
			want:     []byte(http.StatusText(http.StatusNotFound)),
		},
		{
			name:     "bad request data",
			wantCode: http.StatusBadRequest,
			want:     []byte(http.StatusText(http.StatusBadRequest)),
		},
		{
			name:     "has data",
			wantCode: http.StatusOK,
			want:     []byte(`{"name":"alpha","result":{"timestamp":"0001-01-01T00:00:00Z","err":"","data":1}}`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Sparrow{
				db: db.NewInMemory(),
			}
			if tt.wantCode == http.StatusOK {
				s.db = testDb()
			}

			w := httptest.NewRecorder()
			r := chiRequest(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/metrics/alpha", bytes.NewBuffer([]byte{})), "alpha")
			if tt.wantCode == http.StatusBadRequest {
				r = chiRequest(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/metrics/", bytes.NewBuffer([]byte{})), "")
			}

			s.handleCheckMetrics(w, r)
			resp := w.Result()
			body, _ := io.ReadAll(resp.Body)

			if tt.wantCode == http.StatusOK {
				if tt.wantCode != resp.StatusCode {
					t.Errorf("Sparrow.getCheckMetrics() = %v, want %v", resp.StatusCode, tt.wantCode)
				}
				var got checks.ResultDTO
				var want checks.ResultDTO
				err := json.Unmarshal(body, &got)
				if err != nil {
					t.Error("Expected valid json")
				}
				err = json.Unmarshal(tt.want, &want)
				if err != nil {
					t.Error("Expected valid json")
				}

				if reflect.DeepEqual(got, want) {
					t.Errorf("Sparrow.getCheckMetrics() = %v, want %v", got, want)
				}
			} else {
				if tt.wantCode != resp.StatusCode {
					t.Errorf("Sparrow.getCheckMetrics() = %v, want %v", resp.StatusCode, tt.wantCode)
				}
				if !reflect.DeepEqual(body, tt.want) {
					t.Errorf("Sparrow.getCheckMetrics() = %v, want %v", body, tt.want)
				}
			}
		})
	}
}

func chiRequest(r *http.Request, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("checkName", value)

	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
	return r
}

func testDb() *db.InMemory {
	d := db.NewInMemory()
	d.Save(checks.ResultDTO{Name: "alpha", Result: &checks.Result{Timestamp: time.Now(), Data: 1}})
	d.Save(checks.ResultDTO{Name: "beta", Result: &checks.Result{Timestamp: time.Now(), Data: 1}})

	return d
}
