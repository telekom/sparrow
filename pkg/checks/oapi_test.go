// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package checks

import (
	"encoding/json"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
)

func TestOpenapiFromPerfData(t *testing.T) {
	type args[T any] struct {
		perfData T
	}
	type cases[T any] struct {
		name    string
		args    args[T]
		want    *openapi3.SchemaRef
		wantErr bool
	}
	tests := []cases[string]{
		{
			name: "int",
			args: args[string]{perfData: "hello world"},
			want: &openapi3.SchemaRef{
				Value: openapi3.NewObjectSchema().WithProperties(map[string]*openapi3.Schema{
					"data": {Type: openapi3.NewStringSchema().Type},
					"timestamp": {
						Type:   openapi3.NewStringSchema().Type,
						Format: "date-time",
					},
				}),
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := OpenapiFromPerfData(tt.args.perfData)
			if (err != nil) != tt.wantErr {
				t.Errorf("OpenapiFromPerfData() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			// SchemaRef has unexported fields, including an error, so compare the serialized schemas.
			gotJSON, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("failed to marshal result: %v", err)
			}
			wantJSON, err := json.Marshal(tt.want)
			if err != nil {
				t.Fatalf("failed to marshal expected result: %v", err)
			}
			assert.JSONEq(t, string(wantJSON), string(gotJSON))
		})
	}
}
