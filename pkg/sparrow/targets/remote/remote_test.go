// SPDX-FileCopyrightText: 2026 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package remote

import (
	"encoding/json"
	"maps"
	"testing"
	"time"

	"github.com/telekom/sparrow/pkg/checks"
)

func TestFile_Serialize(t *testing.T) {
	content := checks.GlobalTarget{Url: "https://sparrow.example", LastSeen: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}

	tests := []struct {
		name string
		file File
		want map[string]string
	}{
		{
			name: "author fields omitted when empty",
			file: File{CommitMessage: "Updated registration for sparrow.example", Content: content},
			want: map[string]string{
				"branch":         "main",
				"content":        mustMarshal(t, content),
				"commit_message": "Updated registration for sparrow.example",
			},
		},
		{
			name: "author fields included when set",
			file: File{AuthorEmail: "sparrow@example.com", AuthorName: "sparrow", CommitMessage: "msg", Content: content},
			want: map[string]string{
				"branch":         "main",
				"author_email":   "sparrow@example.com",
				"author_name":    "sparrow",
				"content":        mustMarshal(t, content),
				"commit_message": "msg",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := tt.file.Serialize("main")
			if err != nil {
				t.Fatalf("Serialize() error = %v", err)
			}

			var got map[string]string
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatalf("Serialize() returned invalid JSON: %v", err)
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("Serialize() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFile_SerializeDelete(t *testing.T) {
	file := File{
		CommitMessage: "Unregistered sparrow.example",
		Content:       checks.GlobalTarget{Url: "https://sparrow.example"},
	}

	b, err := file.SerializeDelete("main")
	if err != nil {
		t.Fatalf("SerializeDelete() error = %v", err)
	}

	var got map[string]string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("SerializeDelete() returned invalid JSON: %v", err)
	}
	want := map[string]string{"branch": "main", "commit_message": "Unregistered sparrow.example"}
	if !maps.Equal(got, want) {
		t.Errorf("SerializeDelete() = %v, want %v", got, want)
	}
}

func mustMarshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}
	return string(b)
}
