// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/telekom/sparrow/pkg/checks"
	"github.com/telekom/sparrow/pkg/sparrow/targets/remote"

	"github.com/telekom/sparrow/internal/logger"
)

// The amount of items the paginated request to gitlab should return
const paginationPerPage = 30

var _ remote.Interactor = (*client)(nil)

// client is the implementation of the remote.Interactor for gitlab
type client struct {
	// config contains the configuration for the gitlab client
	config Config
	// client is the http client used to interact with the gitlab instance
	client *http.Client
	// branchMu guards config.Branch, which is resolved lazily if not configured
	branchMu sync.Mutex
}

// Config contains the configuration for the gitlab client
type Config struct {
	// BaseURL is the URL of the gitlab instance
	BaseURL string `yaml:"baseUrl" mapstructure:"baseUrl"`
	// Token is the personal access token used to authenticate with the gitlab instance
	Token string `yaml:"token" mapstructure:"token"`
	// ProjectID is the ID of the project in the gitlab instance that contains the global targets
	ProjectID int `yaml:"projectId" mapstructure:"projectId"`
	// Branch is the branch to use for the gitlab repository
	Branch string `yaml:"branch" mapstructure:"branch"`
}

// apiError wraps non-expected API errors & status codes
// during the interaction with the gitlab API
type apiError struct {
	message string
	code    int
}

func (e apiError) Error() string {
	return fmt.Sprintf("gitlab API sent an unexpected status code (%d) with the following error message: %s", e.code, e.message)
}

// New creates a new gitlab client.
// If no branch is configured, the default branch is resolved lazily on first
// use (see branchName) rather than during construction, so that a slow or
// unreachable GitLab instance cannot block sparrow startup.
func New(cfg Config) remote.Interactor {
	return &client{
		config: cfg,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// branchName returns the branch to operate on. If no branch was configured it
// resolves the repository's default branch from GitLab using the caller's
// context. The lock is not held during the request, so callers with a short
// deadline don't wait behind a slow resolution. Transient errors are not
// cached, so the lookup is retried on the next call.
func (c *client) branchName(ctx context.Context) (string, error) {
	c.branchMu.Lock()
	branch := c.config.Branch
	c.branchMu.Unlock()
	if branch != "" {
		return branch, nil
	}

	branch, err := c.fetchDefaultBranch(ctx)
	if errors.Is(err, errNoProjectAccess) {
		return fallbackBranch, nil
	}
	if err != nil {
		return "", err
	}

	c.branchMu.Lock()
	defer c.branchMu.Unlock()
	if c.config.Branch == "" {
		c.config.Branch = branch
	}
	return c.config.Branch, nil
}

// FetchFiles fetches the files from the global targets repository from the configured gitlab repository
func (c *client) FetchFiles(ctx context.Context) ([]checks.GlobalTarget, error) {
	log := logger.FromContext(ctx)
	branch, err := c.branchName(ctx)
	if err != nil {
		log.ErrorContext(ctx, "Failed to determine branch", "error", err)
		return nil, err
	}
	fl, err := c.fetchFileList(ctx, branch)
	if err != nil {
		log.ErrorContext(ctx, "Failed to fetch files", "error", err)
		return nil, err
	}

	var result []checks.GlobalTarget
	for _, f := range fl {
		gl, err := c.fetchFile(ctx, f, branch)
		if err != nil {
			log.ErrorContext(ctx, "Failed fetching files", "error", err)
			return nil, err
		}
		result = append(result, gl)
	}
	log.InfoContext(ctx, "Successfully fetched all target files", "files", len(result))
	return result, nil
}

// fetchFile fetches the file from the global targets repository from the configured gitlab repository
func (c *client) fetchFile(ctx context.Context, f, branch string) (checks.GlobalTarget, error) {
	log := logger.FromContext(ctx).With("file", f)
	var res checks.GlobalTarget
	// URL encode the name
	n := url.PathEscape(f)
	u, err := url.Parse(fmt.Sprintf("%s/api/v4/projects/%d/repository/files/%s/raw", c.config.BaseURL, c.config.ProjectID, n))
	if err != nil {
		log.ErrorContext(ctx, "Could not parse GitLab API file URL", "url", u, "error", err)
		return res, err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		u.String(),
		http.NoBody,
	)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return res, err
	}
	req.Header.Add("PRIVATE-TOKEN", c.config.Token)
	req.Header.Add("Content-Type", "application/json")
	query := req.URL.Query()
	query.Add("ref", branch)
	req.URL.RawQuery = query.Encode()

	resp, err := c.client.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "Failed to fetch file", "error", err)
		return res, err
	}

	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()

	if resp.StatusCode != http.StatusOK {
		log.ErrorContext(ctx, "Failed to fetch file", "status", resp.Status)
		return res, toError(resp)
	}

	err = json.NewDecoder(resp.Body).Decode(&res)
	if err != nil {
		log.ErrorContext(ctx, "Failed to decode file after fetching", "error", err)
		return res, err
	}

	log.DebugContext(ctx, "Successfully fetched file")
	return res, nil
}

// fetchFileList fetches the filenames from the global targets repository from the configured gitlab repository,
// so they may be fetched individually
func (c *client) fetchFileList(ctx context.Context, branch string) ([]string, error) {
	log := logger.FromContext(ctx)
	log.DebugContext(ctx, "Preparing to fetch file list from gitlab")

	rawUrl := fmt.Sprintf("%s/api/v4/projects/%d/repository/tree", c.config.BaseURL, c.config.ProjectID)
	reqUrl, err := url.Parse(rawUrl)
	if err != nil {
		log.ErrorContext(ctx, "Could not parse GitLab API repository URL", "url", rawUrl, "error", err)
	}
	query := reqUrl.Query()
	query.Set("pagination", "keyset")
	query.Set("per_page", strconv.Itoa(paginationPerPage))
	query.Set("order_by", "id")
	query.Set("sort", "asc")

	query.Set("ref", branch)
	reqUrl.RawQuery = query.Encode()

	return c.fetchNextFileList(ctx, reqUrl.String())
}

// fetchNextFileList is fetching files from GitLab.
// Gitlab pagination is handled recursively.
func (c *client) fetchNextFileList(ctx context.Context, reqUrl string) ([]string, error) {
	log := logger.FromContext(ctx)
	log.DebugContext(ctx, "Fetching file list page from gitlab")

	type file struct {
		Name string `json:"name"`
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqUrl, http.NoBody)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return nil, err
	}
	req.Header.Add("PRIVATE-TOKEN", c.config.Token)
	req.Header.Add("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "Failed to fetch file list", "error", err)
		return nil, err
	}

	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()

	if resp.StatusCode != http.StatusOK {
		log.ErrorContext(ctx, "Failed to fetch file list", "status", resp.Status)
		return nil, toError(resp)
	}

	var fl []file
	err = json.NewDecoder(resp.Body).Decode(&fl)
	if err != nil {
		log.ErrorContext(ctx, "Failed to decode file list", "error", err)
		return nil, err
	}

	var files []string
	for _, f := range fl {
		if strings.HasSuffix(f.Name, ".json") {
			files = append(files, f.Name)
		}
	}

	if nextLink := getNextLink(resp.Header); nextLink != "" {
		nextFiles, err := c.fetchNextFileList(ctx, nextLink)
		if err != nil {
			return nil, err
		}
		log.DebugContext(ctx, "Successfully fetched next file page, adding to file list")
		files = append(files, nextFiles...)
	}

	log.DebugContext(ctx, "Successfully fetched file list recursively", "files", len(files))
	return files, nil
}

// PutFile commits the current instance to the configured gitlab repository
// as a global target for other sparrow instances to discover
func (c *client) PutFile(ctx context.Context, file remote.File) error { //nolint: dupl,gocritic // no need to refactor yet
	log := logger.FromContext(ctx)
	log.DebugContext(ctx, "Registering sparrow instance to gitlab")

	branch, err := c.branchName(ctx)
	if err != nil {
		log.ErrorContext(ctx, "Failed to determine branch", "error", err)
		return err
	}
	// chose method based on whether the registration has already happened
	n := url.PathEscape(file.Name)
	b, err := file.Serialize(branch)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPut,
		fmt.Sprintf("%s/api/v4/projects/%d/repository/files/%s", c.config.BaseURL, c.config.ProjectID, n),
		bytes.NewBuffer(b),
	)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return err
	}

	req.Header.Add("PRIVATE-TOKEN", c.config.Token)
	req.Header.Add("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "Failed to push registration file", "error", err)
		return err
	}

	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()

	if resp.StatusCode != http.StatusOK {
		log.ErrorContext(ctx, "Failed to push registration file", "status", resp.Status)
		return toError(resp)
	}

	return nil
}

// PostFile commits the current instance to the configured gitlab repository
// as a global target for other sparrow instances to discover
func (c *client) PostFile(ctx context.Context, file remote.File) error { //nolint:dupl,gocritic // no need to refactor yet
	log := logger.FromContext(ctx)
	log.DebugContext(ctx, "Posting registration file to gitlab")

	branch, err := c.branchName(ctx)
	if err != nil {
		log.ErrorContext(ctx, "Failed to determine branch", "error", err)
		return err
	}
	// chose method based on whether the registration has already happened
	n := url.PathEscape(file.Name)
	b, err := file.Serialize(branch)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		fmt.Sprintf("%s/api/v4/projects/%d/repository/files/%s", c.config.BaseURL, c.config.ProjectID, n),
		bytes.NewBuffer(b),
	)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return err
	}

	req.Header.Add("PRIVATE-TOKEN", c.config.Token)
	req.Header.Add("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "Failed to post file", "error", err)
		return err
	}

	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()

	if resp.StatusCode != http.StatusCreated {
		log.ErrorContext(ctx, "Failed to post file", "status", resp.Status)
		return toError(resp)
	}

	return nil
}

// DeleteFile deletes the file matching the filename from the configured gitlab repository
func (c *client) DeleteFile(ctx context.Context, file remote.File) error { //nolint:gocritic // no performance concerns yet
	log := logger.FromContext(ctx).With("file", file)

	if file.Name == "" {
		return fmt.Errorf("filename is empty")
	}

	log.DebugContext(ctx, "Deleting file from gitlab")
	branch, err := c.branchName(ctx)
	if err != nil {
		log.ErrorContext(ctx, "Failed to determine branch", "error", err)
		return err
	}
	n := url.PathEscape(file.Name)
	b, err := file.SerializeDelete(branch)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		fmt.Sprintf("%s/api/v4/projects/%d/repository/files/%s", c.config.BaseURL, c.config.ProjectID, n),
		bytes.NewBuffer(b),
	)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return err
	}

	req.Header.Add("PRIVATE-TOKEN", c.config.Token)
	req.Header.Add("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "Failed to delete file", "error", err)
		return err
	}

	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()

	if resp.StatusCode != http.StatusNoContent {
		log.ErrorContext(ctx, "Failed to delete file", "status", resp.Status)
		return toError(resp)
	}

	return nil
}

// fallbackBranch is the branch to use if no default branch is found
const fallbackBranch = "main"

// project is the part of a GitLab project returned by the projects API that sparrow uses
type project struct {
	DefaultBranch string `json:"default_branch"`
}

// fetchDefaultBranch fetches the project's default branch from the gitlab API.
// Transient errors (network, 5xx, 408, 429) are returned so the lookup is retried.
// The fallback branch is used if GitLab rejects the request permanently, for
// example because the token can't read the project, or reports no default branch.
func (c *client) fetchDefaultBranch(ctx context.Context) (string, error) {
	log := logger.FromContext(ctx).With("gitlab", c.config.BaseURL)

	log.DebugContext(ctx, "No branch configured, fetching default branch")
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		fmt.Sprintf("%s/api/v4/projects/%d", c.config.BaseURL, c.config.ProjectID),
		http.NoBody,
	)
	if err != nil {
		log.ErrorContext(ctx, "Failed to create request", "error", err)
		return "", err
	}

	req.Header.Add("PRIVATE-TOKEN", c.config.Token)
	req.Header.Add("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "Failed to fetch project", "error", err)
		return "", err
	}
	defer func() {
		if cErr := resp.Body.Close(); cErr != nil {
			log.WarnContext(ctx, "Failed to close response body", "error", cErr)
		}
	}()

	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		log.WarnContext(ctx, "Token cannot read the project", "status", resp.Status)
		return "", errNoProjectAccess
	case isPermanentClientError(resp.StatusCode):
		log.WarnContext(ctx, "Cannot read the default branch, using fallback", "status", resp.Status, "fallback", fallbackBranch)
		return fallbackBranch, nil
	default:
		log.ErrorContext(ctx, "Failed to fetch project", "status", resp.Status)
		return "", toError(resp)
	}

	var p project
	if err = json.NewDecoder(resp.Body).Decode(&p); err != nil {
		log.ErrorContext(ctx, "Failed to decode project", "error", err)
		return "", err
	}

	if p.DefaultBranch == "" {
		log.WarnContext(ctx, "No default branch found, using fallback", "fallback", fallbackBranch)
		return fallbackBranch, nil
	}
	log.DebugContext(ctx, "Successfully fetched default branch", "branch", p.DefaultBranch)
	return p.DefaultBranch, nil
}

// errNoProjectAccess is returned when the token is rejected (401/403) while reading the project.
// The token may only be briefly broken, so the fallback branch is used without caching it.
var errNoProjectAccess = errors.New("token cannot read the project")

// isPermanentClientError reports whether a 4xx status won't change on retry.
func isPermanentClientError(code int) bool {
	return code >= 400 && code < 500 && code != http.StatusRequestTimeout && code != http.StatusTooManyRequests
}

// toError reads the error response from the gitlab API
func toError(resp *http.Response) error {
	buf := new(bytes.Buffer)
	_, err := buf.ReadFrom(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body from API: %w", err)
	}
	return apiError{
		message: buf.String(),
		code:    resp.StatusCode,
	}
}
