// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/telekom/sparrow/pkg/checks"
)

// Interactor handles the interaction with the remote state backend
// It is responsible for CRUD operations on the global targets repository
type Interactor interface {
	// FetchFiles fetches the files from the global targets repository
	FetchFiles(ctx context.Context) ([]checks.GlobalTarget, error)
	// PutFile updates the file in the repository
	PutFile(ctx context.Context, file File) error
	// PostFile creates the file in the repository
	PostFile(ctx context.Context, file File) error
	// DeleteFile deletes the file from the repository
	DeleteFile(ctx context.Context, file File) error
}

// File represents a file in the global targets repository
type File struct {
	AuthorEmail   string
	AuthorName    string
	CommitMessage string
	Content       checks.GlobalTarget
	Name          string
}

// Serialize serializes the file to a byte slice. The branch is used to determine the branch to commit to
// The serialized file is base64 encoded.
func (f *File) Serialize(branch string) (b []byte, err error) {
	content, err := json.Marshal(f.Content)
	if err != nil {
		return nil, err
	}

	// base64 encode the content
	enc := base64.NewEncoder(base64.StdEncoding, bytes.NewBuffer(content))
	_, err = enc.Write(content)
	defer func() {
		err = errors.Join(err, enc.Close())
	}()

	if err != nil {
		return nil, err
	}

	return json.Marshal(commitPayload{
		commitInfo: f.commitInfo(branch),
		Content:    string(content),
	})
}

// SerializeDelete serializes the request body for deleting the file from the given branch.
func (f *File) SerializeDelete(branch string) ([]byte, error) {
	return json.Marshal(f.commitInfo(branch))
}

func (f *File) commitInfo(branch string) commitInfo {
	return commitInfo{
		Branch:        branch,
		AuthorEmail:   f.AuthorEmail,
		AuthorName:    f.AuthorName,
		CommitMessage: f.CommitMessage,
	}
}

// commitInfo is the part of the request body that every commit needs. Deletions send only this.
type commitInfo struct {
	Branch string `json:"branch"`
	// The author fields are omitted when empty so GitLab uses the token owner. With signed
	// web commits, GitLab rejects any other author:
	// https://docs.gitlab.com/user/project/repository/signed_commits/web_commits/#commits-created-using-rest-api
	AuthorEmail   string `json:"author_email,omitempty"`
	AuthorName    string `json:"author_name,omitempty"`
	CommitMessage string `json:"commit_message"`
}

// commitPayload is the request body for creating or updating a file.
type commitPayload struct {
	commitInfo
	Content string `json:"content"`
}

// SetFileName sets the filename of the File
func (f *File) SetFileName(name string) {
	f.Name = name
}
