// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/jarcoal/httpmock"
	"github.com/telekom/sparrow/pkg/checks"
	"github.com/telekom/sparrow/pkg/sparrow/targets/remote"
)

func Test_gitlab_fetchFileList(t *testing.T) {
	type file struct {
		Name string `json:"name"`
	}
	tests := []struct {
		name     string
		want     []string
		wantErr  bool
		mockBody []file
		mockCode int
	}{
		{
			name:     "success - 0 targets",
			want:     nil,
			wantErr:  false,
			mockCode: http.StatusOK,
			mockBody: []file{},
		},
		{
			name:     "success - 0 targets with 1 file",
			want:     nil,
			wantErr:  false,
			mockCode: http.StatusOK,
			mockBody: []file{
				{
					Name: "README.md",
				},
			},
		},
		{
			name: "success - 1 target",
			want: []string{
				"test.json",
			},
			wantErr:  false,
			mockCode: http.StatusOK,
			mockBody: []file{
				{
					Name: "test.json",
				},
			},
		},
		{
			name: "success - 2 targets",
			want: []string{
				"test.json",
				"test2.json",
			},
			wantErr:  false,
			mockCode: http.StatusOK,
			mockBody: []file{
				{
					Name: "test.json",
				},
				{
					Name: "test2.json",
				},
			},
		},
		{
			name:     "failure - API error",
			want:     nil,
			wantErr:  true,
			mockCode: http.StatusInternalServerError,
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := httpmock.NewJsonResponder(tt.mockCode, tt.mockBody)
			if err != nil {
				t.Fatalf("error creating mock response: %v", err)
			}
			httpmock.RegisterResponder("GET", fmt.Sprintf("http://test/api/v4/projects/1/repository/tree?order_by=id&pagination=keyset&per_page=%d&ref=main&sort=asc", paginationPerPage), resp)

			g := &client{
				config: Config{
					BaseURL:   "http://test",
					ProjectID: 1,
					Token:     "test",
					Branch:    fallbackBranch,
				},
				client: http.DefaultClient,
			}
			got, err := g.fetchFileList(context.Background(), fallbackBranch)
			if (err != nil) != tt.wantErr {
				t.Fatalf("FetchFiles() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("FetchFiles() got = %v, want %v", got, tt.want)
			}
		})
	}
}

// The filelist and url are the same, so we HTTP responders can
// be created without much hassle
func Test_gitlab_FetchFiles(t *testing.T) {
	type file struct {
		Name string `json:"name"`
	}

	tests := []struct {
		name     string
		want     []checks.GlobalTarget
		fileList []file
		wantErr  bool
		mockCode int
	}{
		{
			name:     "success - 0 targets",
			want:     nil,
			wantErr:  false,
			mockCode: http.StatusOK,
		},
		{
			name: "success - 1 target",
			want: []checks.GlobalTarget{
				{
					Url:      "test",
					LastSeen: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
				},
			},
			fileList: []file{
				{
					Name: "test.json",
				},
			},
			wantErr:  false,
			mockCode: http.StatusOK,
		},
		{
			name: "success - 2 targets",
			want: []checks.GlobalTarget{
				{
					Url:      "test",
					LastSeen: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
				},
				{
					Url:      "test2",
					LastSeen: time.Date(2021, 2, 1, 0, 0, 0, 0, time.UTC),
				},
			},
			fileList: []file{
				{
					Name: "test.json",
				},
				{
					Name: "test2.json",
				},
			},
			wantErr:  false,
			mockCode: http.StatusOK,
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	g := &client{
		config: Config{
			BaseURL:   "http://test",
			ProjectID: 1,
			Token:     "test",
			Branch:    fallbackBranch,
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// setup mock responses
			for i, target := range tt.want {
				resp, err := httpmock.NewJsonResponder(tt.mockCode, target)
				if err != nil {
					t.Fatalf("error creating mock response: %v", err)
				}
				httpmock.RegisterResponder("GET", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s/raw?ref=main", tt.fileList[i].Name), resp)
			}

			resp, err := httpmock.NewJsonResponder(tt.mockCode, tt.fileList)
			if err != nil {
				t.Fatalf("error creating mock response: %v", err)
			}
			httpmock.RegisterResponder("GET", fmt.Sprintf("http://test/api/v4/projects/1/repository/tree?order_by=id&pagination=keyset&per_page=%d&ref=main&sort=asc", paginationPerPage), resp)

			got, err := g.FetchFiles(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("FetchFiles() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("FetchFiles() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_gitlab_fetchFiles_error_cases(t *testing.T) {
	type file struct {
		Name string `json:"name"`
	}
	type mockResponses struct {
		response checks.GlobalTarget
		err      bool
	}

	tests := []struct {
		name          string
		mockResponses []mockResponses
		fileList      []file
	}{
		{
			name: "failure - direct API error",
			mockResponses: []mockResponses{
				{
					err: true,
				},
			},
			fileList: []file{
				{
					Name: "test",
				},
			},
		},
		{
			name: "failure - API error after one successful request",
			mockResponses: []mockResponses{
				{
					response: checks.GlobalTarget{
						Url:      "test",
						LastSeen: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
					},
					err: false,
				},
				{
					response: checks.GlobalTarget{},
					err:      true,
				},
			},
			fileList: []file{
				{Name: "test"},
				{Name: "test2-will-fail"},
			},
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	g := &client{
		config: Config{
			BaseURL:   "http://test",
			ProjectID: 1,
			Token:     "test",
			Branch:    fallbackBranch,
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i, target := range tt.mockResponses {
				if target.err {
					errResp := httpmock.NewStringResponder(http.StatusInternalServerError, "")
					httpmock.RegisterResponder("GET", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s/raw?ref=main", tt.fileList[i].Name), errResp)
					continue
				}
				resp, err := httpmock.NewJsonResponder(http.StatusOK, target)
				if err != nil {
					t.Fatalf("error creating mock response: %v", err)
				}
				httpmock.RegisterResponder("GET", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s/raw?ref=main", tt.fileList[i].Name), resp)
			}

			_, err := g.FetchFiles(context.Background())
			if err == nil {
				t.Fatalf("Expected error but got none.")
			}
		})
	}
}

func TestClient_PutFile(t *testing.T) { //nolint:dupl // no need to refactor yet
	now := time.Now()
	tests := []struct {
		name     string
		file     remote.File
		mockCode int
		wantErr  bool
	}{
		{
			name: "success",
			file: remote.File{
				AuthorEmail: "test@sparrow",
				AuthorName:  "sparrpw",
				Content: checks.GlobalTarget{
					Url:      "https://test.de",
					LastSeen: now,
				},
				CommitMessage: "test-commit",
				Name:          "test.de.json",
			},
			mockCode: http.StatusOK,
		},
		{
			name: "failure - API error",
			file: remote.File{
				AuthorEmail: "test@sparrow",
				AuthorName:  "sparrpw",
				Content: checks.GlobalTarget{
					Url:      "https://test.de",
					LastSeen: now,
				},
				CommitMessage: "test-commit",
				Name:          "test.de.json",
			},
			mockCode: http.StatusInternalServerError,
			wantErr:  true,
		},
		{
			name:    "failure - empty file",
			wantErr: true,
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	g := &client{
		config: Config{
			BaseURL:   "http://test",
			ProjectID: 1,
			Token:     "test",
			Branch:    fallbackBranch,
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantErr {
				resp := httpmock.NewStringResponder(tt.mockCode, "")
				httpmock.RegisterResponder("PUT", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s", tt.file.Name), resp)
			} else {
				resp, err := httpmock.NewJsonResponder(tt.mockCode, tt.file)
				if err != nil {
					t.Fatalf("error creating mock response: %v", err)
				}
				httpmock.RegisterResponder("PUT", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s", tt.file.Name), resp)
			}

			if err := g.PutFile(context.Background(), tt.file); (err != nil) != tt.wantErr {
				t.Fatalf("PutFile() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestClient_PostFile(t *testing.T) { //nolint:dupl // no need to refactor yet
	now := time.Now()
	tests := []struct {
		name     string
		file     remote.File
		mockCode int
		wantErr  bool
	}{
		{
			name: "success",
			file: remote.File{
				AuthorEmail: "test@sparrow",
				AuthorName:  "sparrpw",
				Content: checks.GlobalTarget{
					Url:      "https://test.de",
					LastSeen: now,
				},
				CommitMessage: "test-commit",
				Name:          "test.de.json",
			},
			mockCode: http.StatusCreated,
		},
		{
			name: "failure - API error",
			file: remote.File{
				AuthorEmail: "test@sparrow",
				AuthorName:  "sparrpw",
				Content: checks.GlobalTarget{
					Url:      "https://test.de",
					LastSeen: now,
				},
				CommitMessage: "test-commit",
				Name:          "test.de.json",
			},
			mockCode: http.StatusInternalServerError,
			wantErr:  true,
		},
		{
			name:    "failure - empty file",
			wantErr: true,
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	g := &client{
		config: Config{
			BaseURL:   "http://test",
			ProjectID: 1,
			Token:     "test",
			Branch:    fallbackBranch,
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantErr {
				resp := httpmock.NewStringResponder(tt.mockCode, "")
				httpmock.RegisterResponder("POST", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s", tt.file.Name), resp)
			} else {
				resp, err := httpmock.NewJsonResponder(tt.mockCode, tt.file)
				if err != nil {
					t.Fatalf("error creating mock response: %v", err)
				}
				httpmock.RegisterResponder("POST", fmt.Sprintf("http://test/api/v4/projects/1/repository/files/%s", tt.file.Name), resp)
			}

			if err := g.PostFile(context.Background(), tt.file); (err != nil) != tt.wantErr {
				t.Fatalf("PostFile() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestClient_DeleteFile(t *testing.T) {
	tests := []struct {
		name     string
		fileName string
		mockCode int
		wantErr  bool
	}{
		{
			name:     "success",
			fileName: "test.de.json",
			mockCode: http.StatusNoContent,
		},
		{
			name:     "failure - API error",
			fileName: "test.de.json",
			mockCode: http.StatusInternalServerError,
			wantErr:  true,
		},
		{
			name:     "failure - empty file",
			wantErr:  true,
			fileName: "",
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	projID := 1
	g := &client{
		config: Config{
			BaseURL:   "http://test",
			ProjectID: 1,
			Token:     "test",
			Branch:    fallbackBranch,
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotBody map[string]string
			httpmock.RegisterResponder(http.MethodDelete, fmt.Sprintf("http://test/api/v4/projects/%d/repository/files/%s", projID, tt.fileName),
				func(req *http.Request) (*http.Response, error) {
					if err := json.NewDecoder(req.Body).Decode(&gotBody); err != nil {
						return nil, err
					}
					return httpmock.NewStringResponse(tt.mockCode, ""), nil
				})

			f := remote.File{
				Name:          tt.fileName,
				CommitMessage: "Deleted registration file",
				AuthorName:    "sparrow-test",
				AuthorEmail:   "sparrow-test@sparrow",
				Content:       checks.GlobalTarget{Url: "https://test.de"},
			}
			if err := g.DeleteFile(context.Background(), f); (err != nil) != tt.wantErr {
				t.Fatalf("DeleteFile() error = %v, wantErr %v", err, tt.wantErr)
			}

			if tt.fileName == "" {
				return
			}
			// GitLab's delete-file endpoint takes no content.
			wantBody := map[string]string{
				"branch":         fallbackBranch,
				"commit_message": "Deleted registration file",
				"author_name":    "sparrow-test",
				"author_email":   "sparrow-test@sparrow",
			}
			if !maps.Equal(gotBody, wantBody) {
				t.Errorf("DeleteFile() request body = %v, want %v", gotBody, wantBody)
			}
		})
	}
}

func TestClient_fetchDefaultBranch(t *testing.T) {
	tests := []struct {
		name      string
		responder httpmock.Responder
		want      string
		wantErr   bool
	}{
		{
			name:      "success",
			responder: httpmock.NewJsonResponderOrPanic(http.StatusOK, project{DefaultBranch: "master"}),
			want:      "master",
		},
		{
			name:      "no default branch falls back",
			responder: httpmock.NewJsonResponderOrPanic(http.StatusOK, project{}),
			want:      fallbackBranch,
		},
		{
			name:      "forbidden returns errNoProjectAccess",
			responder: httpmock.NewJsonResponderOrPanic(http.StatusForbidden, map[string]string{"message": "403 Forbidden"}),
			wantErr:   true,
		},
		{
			name:      "unauthorized returns errNoProjectAccess",
			responder: httpmock.NewJsonResponderOrPanic(http.StatusUnauthorized, map[string]string{"message": "401 Unauthorized"}),
			wantErr:   true,
		},
		{
			name:      "not found falls back",
			responder: httpmock.NewJsonResponderOrPanic(http.StatusNotFound, map[string]string{"message": "404 Project Not Found"}),
			want:      fallbackBranch,
		},
		{
			name:      "server error returns error",
			responder: httpmock.NewStringResponder(http.StatusInternalServerError, ""),
			wantErr:   true,
		},
		{
			name:      "rate limit returns error",
			responder: httpmock.NewStringResponder(http.StatusTooManyRequests, ""),
			wantErr:   true,
		},
		{
			name:      "network error returns error",
			responder: httpmock.NewErrorResponder(errors.New("connection refused")),
			wantErr:   true,
		},
		{
			name:      "invalid response returns error",
			responder: httpmock.NewStringResponder(http.StatusOK, "not json"),
			wantErr:   true,
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	g := &client{
		config: Config{
			BaseURL:   "http://test",
			ProjectID: 1,
			Token:     "test",
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			httpmock.RegisterResponder(http.MethodGet, "http://test/api/v4/projects/1", tt.responder)

			got, err := g.fetchDefaultBranch(t.Context())
			if (err != nil) != tt.wantErr {
				t.Fatalf("(*client).fetchDefaultBranch() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("(*client).fetchDefaultBranch() got = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestClient_branchName verifies the lazy default-branch resolution: a
// configured branch short-circuits without any HTTP call, a failed resolution
// is not cached (so it can be retried), and a successful resolution is cached.
func TestClient_branchName(t *testing.T) {
	t.Run("configured branch short-circuits without HTTP", func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()

		c := &client{
			config: Config{BaseURL: "http://test", ProjectID: 1, Token: "test", Branch: "configured"},
			client: http.DefaultClient,
		}

		got, err := c.branchName(t.Context())
		if err != nil || got != "configured" {
			t.Fatalf("branchName() = %q, %v; want \"configured\", nil", got, err)
		}
		if calls := httpmock.GetTotalCallCount(); calls != 0 {
			t.Fatalf("expected no HTTP calls for a configured branch, got %d", calls)
		}
	})

	t.Run("resolves lazily, caches only on success", func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()

		c := &client{
			config: Config{BaseURL: "http://test", ProjectID: 1, Token: "test"},
			client: http.DefaultClient,
		}

		// First attempt fails: must return an error and must NOT cache a branch.
		httpmock.RegisterResponder(http.MethodGet, "http://test/api/v4/projects/1",
			httpmock.NewStringResponder(http.StatusInternalServerError, ""))
		if _, err := c.branchName(t.Context()); err == nil {
			t.Fatal("expected error from failed branch resolution")
		}
		if c.config.Branch != "" {
			t.Fatalf("branch must not be cached after a failure, got %q", c.config.Branch)
		}

		// Recovery: a successful response is cached.
		httpmock.RegisterResponder(http.MethodGet, "http://test/api/v4/projects/1",
			httpmock.NewJsonResponderOrPanic(http.StatusOK, project{DefaultBranch: "develop"}))

		got, err := c.branchName(t.Context())
		if err != nil || got != "develop" {
			t.Fatalf("branchName() = %q, %v; want \"develop\", nil", got, err)
		}
		if c.config.Branch != "develop" {
			t.Fatalf("branch must be cached after success, got %q", c.config.Branch)
		}

		// A subsequent call uses the cached value, issuing no further HTTP calls.
		callsBefore := httpmock.GetTotalCallCount()
		if _, err := c.branchName(t.Context()); err != nil {
			t.Fatalf("branchName() unexpected error: %v", err)
		}
		if calls := httpmock.GetTotalCallCount(); calls != callsBefore {
			t.Fatalf("cached branch should not trigger another HTTP call, got %d extra", calls-callsBefore)
		}
	})
}

// TestClient_branchName_Fallback verifies when the fallback branch is cached.
func TestClient_branchName_Fallback(t *testing.T) {
	t.Run("caches the fallback after a permanent error", func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()

		c := &client{
			config: Config{BaseURL: "http://test", ProjectID: 1, Token: "test"},
			client: http.DefaultClient,
		}
		httpmock.RegisterResponder(http.MethodGet, "http://test/api/v4/projects/1",
			httpmock.NewStringResponder(http.StatusNotFound, ""))

		for range 2 {
			got, err := c.branchName(t.Context())
			if err != nil || got != fallbackBranch {
				t.Fatalf("branchName() = %q, %v; want %q, nil", got, err, fallbackBranch)
			}
		}
		if calls := httpmock.GetTotalCallCount(); calls != 1 {
			t.Fatalf("expected the fallback to be cached after 1 HTTP call, got %d", calls)
		}
	})

	t.Run("uses the fallback without caching it after an auth error", func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()

		c := &client{
			config: Config{BaseURL: "http://test", ProjectID: 1, Token: "test"},
			client: http.DefaultClient,
		}
		httpmock.RegisterResponder(http.MethodGet, "http://test/api/v4/projects/1",
			httpmock.NewStringResponder(http.StatusUnauthorized, ""))

		got, err := c.branchName(t.Context())
		if err != nil || got != fallbackBranch {
			t.Fatalf("branchName() = %q, %v; want %q, nil", got, err, fallbackBranch)
		}

		httpmock.RegisterResponder(http.MethodGet, "http://test/api/v4/projects/1",
			httpmock.NewJsonResponderOrPanic(http.StatusOK, project{DefaultBranch: "develop"}))
		got, err = c.branchName(t.Context())
		if err != nil || got != "develop" {
			t.Fatalf("branchName() after the token works again = %q, %v; want \"develop\", nil", got, err)
		}
	})
}

func Test_client_fetchNextFileList(t *testing.T) {
	type mockRespFile struct {
		Name string `json:"name"`
	}
	type mockResponder struct {
		reqUrl     string
		linkHeader string
		statusCode int
		response   []mockRespFile
	}

	tests := []struct {
		name    string
		mock    []mockResponder
		want    []string
		wantErr bool
	}{
		{
			name: "success - no pagination",
			mock: []mockResponder{
				{
					reqUrl:     "https://test.de/pagination",
					linkHeader: "",
					statusCode: http.StatusOK,
					response:   []mockRespFile{{Name: "file1.json"}, {Name: "file2.json"}},
				},
			},
			want: []string{
				"file1.json",
				"file2.json",
			},
			wantErr: false,
		},
		{
			name: "success - with pagination",
			mock: []mockResponder{
				{
					reqUrl:     "https://test.de/pagination",
					linkHeader: "<https://test.de/pagination?page=2>; rel=\"next\"",
					statusCode: http.StatusOK,
					response:   []mockRespFile{{Name: "file1.json"}},
				},
				{
					reqUrl:     "https://test.de/pagination?page=2",
					linkHeader: "<https://test.de/pagination?page=3>; rel=\"next\"",
					statusCode: http.StatusOK,
					response:   []mockRespFile{{Name: "file2.json"}},
				},
				{
					reqUrl:     "https://test.de/pagination?page=3",
					linkHeader: "",
					statusCode: http.StatusOK,
					response:   []mockRespFile{{Name: "file3.json"}},
				},
			},
			want: []string{
				"file1.json",
				"file2.json",
				"file3.json",
			},
			wantErr: false,
		},
		{
			name: "fail - status code nok while paginated requests",
			mock: []mockResponder{
				{
					reqUrl:     "https://test.de/pagination",
					linkHeader: "<https://test.de/pagination?page=2>; rel=\"next\"",
					statusCode: http.StatusOK,
					response:   []mockRespFile{{Name: "file1.json"}},
				},
				{
					reqUrl:     "https://test.de/pagination?page=2",
					linkHeader: "",
					statusCode: http.StatusBadRequest,
					response:   []mockRespFile{{Name: "file2.json"}},
				},
			},
			want:    []string{},
			wantErr: true,
		},
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	c := &client{
		config: Config{
			BaseURL:   "https://test.de",
			ProjectID: 1,
			Token:     "test",
		},
		client: http.DefaultClient,
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// prepare http mock responder for paginated requests
			for _, responder := range tt.mock {
				httpmock.RegisterResponder(http.MethodGet, responder.reqUrl, func(req *http.Request) (*http.Response, error) {
					// Check if header are properly set
					token := req.Header.Get("PRIVATE-TOKEN")
					cType := req.Header.Get("Content-Type")
					if token == "" || cType == "" {
						t.Error("Some header not properly set", "PRIVATE-TOKEN", token != "", "Content-Type", cType != "")
					}

					resp, err := httpmock.NewJsonResponse(responder.statusCode, responder.response)

					// Add link header for next page (pagination)
					resp.Header.Set(linkHeader, responder.linkHeader)
					return resp, err
				})
			}

			got, err := c.fetchNextFileList(context.Background(), tt.mock[0].reqUrl)
			if err != nil {
				if !tt.wantErr {
					t.Fatalf("fetchNextFileList() error = %v, wantErr %v", err, tt.wantErr)
				}
				return
			}
			if tt.wantErr {
				t.Fatalf("fetchNextFileList() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("fetchNextFileList() got = %v, want %v", got, tt.want)
			}
		})
	}
}
