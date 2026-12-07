// SPDX-FileCopyrightText: 2026 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package remote

import (
	"encoding/json"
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
				"content":        `{"url":"https://sparrow.example","lastSeen":"2026-01-01T00:00:00Z"}`,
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
				"content":        `{"url":"https://sparrow.example","lastSeen":"2026-01-01T00:00:00Z"}`,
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
			if len(got) != len(tt.want) {
				t.Errorf("Serialize() = %v, want %v", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("Serialize()[%q] = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}
