/*
 * Tencent is pleased to support the open source community by making
 * trpc-agent-naming-polarismesh available.
 *
 * Copyright (C) 2026 Tencent. All rights reserved.
 *
 * trpc-agent-naming-polarismesh is licensed under the Apache License Version 2.0.
 */

package serviceadmin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	apimodel "github.com/polarismesh/specification/source/go/api/v1/model"
	apiservice "github.com/polarismesh/specification/source/go/api/v1/service_manage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/polarismesh/polaris-go/pkg/model"

	"trpc.group/trpc-go/trpc-agent-naming-polarismesh/internal/agentmodel"
)

// The server overwrites disable-discover when creating an AI Agent service.
// The read-after-write confirmation must accept the server-assigned value.
func TestEnsureServiceCreateConfirmsServerManagedDisableDiscover(t *testing.T) {
	tests := []struct {
		name     string
		metadata map[string]string
		repeat   bool
	}{
		{
			name:     "request_without_managed_key",
			metadata: map[string]string{"examples.owner": "e2e", "examples.run.id": "run-1"},
			repeat:   true,
		},
		{
			name: "request_value_ignored_by_server",
			metadata: map[string]string{
				"examples.owner": "e2e", "examples.run.id": "run-1",
				metadataKeyDisableDiscover: "true",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var current *apiservice.Service
			createCount, putCount := 0, 0
			client := newTestClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				switch request.Method {
				case http.MethodGet:
					response := &apiservice.BatchQueryResponse{
						Code: wrapperspb.UInt32(uint32(apimodel.Code_ExecuteSuccess)),
					}
					if current != nil {
						response.Services = []*apiservice.Service{
							proto.Clone(current).(*apiservice.Service),
						}
					}
					writeProtoJSON(t, writer, response)
				case http.MethodPost:
					createCount++
					body, err := io.ReadAll(request.Body)
					require.NoError(t, err)
					var payloads []serviceWritePayload
					require.NoError(t, json.Unmarshal(body, &payloads))
					require.Len(t, payloads, 1)
					require.NotNil(t, payloads[0].Metadata)
					_, sentManaged := (*payloads[0].Metadata)[metadataKeyDisableDiscover]
					assert.False(t, sentManaged, "create must not send the server-managed key")
					created := serviceFromWritePayload(t, payloads[0], "rev-created")
					created.Metadata[metadataKeyDisableDiscover] = "false"
					current = created
					writeProtoJSON(t, writer, successfulWriteResponse())
				case http.MethodPut:
					putCount++
					t.Fatalf("already confirmed create must not issue an update")
				default:
					t.Fatalf("unexpected method %s", request.Method)
				}
			}))
			client.timeout = 400 * time.Millisecond

			expected := cloneMap(test.metadata)
			expected[metadataKeyDisableDiscover] = "false"
			attempts := 1
			if test.repeat {
				attempts = 2
			}
			for attempt := 0; attempt < attempts; attempt++ {
				requestMetadata := cloneMap(test.metadata)
				record, err := client.EnsureService(&EnsureServiceRequest{
					ServiceWriteRequest: ServiceWriteRequest{
						Namespace: "Production",
						Service:   "billing",
						Type:      model.ServiceTypeAIAgent,
						Metadata:  &requestMetadata,
					},
				})
				require.NoError(t, err)
				assert.Equal(t, expected, record.Service.GetMetadata())
			}
			assert.Equal(t, 1, createCount)
			assert.Zero(t, putCount)
		})
	}
}

func TestEnsureAgentServiceCreateConfirmsServerManagedDisableDiscover(t *testing.T) {
	var current *apiservice.Service
	client := newTestClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			response := &apiservice.BatchQueryResponse{
				Code: wrapperspb.UInt32(uint32(apimodel.Code_ExecuteSuccess)),
			}
			if current != nil {
				response.Services = []*apiservice.Service{proto.Clone(current).(*apiservice.Service)}
			}
			writeProtoJSON(t, writer, response)
		case http.MethodPost:
			body, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			var payloads []serviceWritePayload
			require.NoError(t, json.Unmarshal(body, &payloads))
			require.Len(t, payloads, 1)
			created := serviceFromWritePayload(t, payloads[0], "rev-created")
			if created.Metadata == nil {
				created.Metadata = map[string]string{}
			}
			created.Metadata[metadataKeyDisableDiscover] = "true"
			current = created
			writeProtoJSON(t, writer, successfulWriteResponse())
		default:
			t.Fatalf("unexpected method %s", request.Method)
		}
	}))
	client.timeout = 400 * time.Millisecond

	record, err := client.EnsureAgentService(&agentmodel.EnsureAgentServiceRequest{
		Namespace: "Production",
		Service:   "search-agent",
		Metadata:  map[string]string{"owner": "agent-team"},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"owner": "agent-team", metadataKeyDisableDiscover: "true",
	}, record.Service.GetMetadata())
}

func TestEnsureAgentServiceUpdatePreservesServerManagedDisableDiscover(t *testing.T) {
	current := &apiservice.Service{
		Namespace:   wrapperspb.String("Production"),
		Name:        wrapperspb.String("search-agent"),
		ServiceType: apiservice.ServiceType_SERVICE_TYPE_AI_AGENT,
		Revision:    wrapperspb.String("rev-1"),
		Metadata: map[string]string{
			"owner": "old", metadataKeyDisableDiscover: "true",
		},
	}
	var written []map[string]string
	client := newTestClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			writeProtoJSON(t, writer, &apiservice.BatchQueryResponse{
				Code:     wrapperspb.UInt32(uint32(apimodel.Code_ExecuteSuccess)),
				Services: []*apiservice.Service{proto.Clone(current).(*apiservice.Service)},
			})
		case http.MethodPut:
			body, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			var payloads []serviceWritePayload
			require.NoError(t, json.Unmarshal(body, &payloads))
			require.Len(t, payloads, 1)
			require.NotNil(t, payloads[0].Metadata)
			written = append(written, cloneMap(*payloads[0].Metadata))
			current.Metadata = cloneMap(*payloads[0].Metadata)
			current.Revision = wrapperspb.String(fmt.Sprintf("rev-%d", len(written)+1))
			writeProtoJSON(t, writer, successfulWriteResponse())
		default:
			t.Fatalf("unexpected method %s", request.Method)
		}
	}))
	client.timeout = 500 * time.Millisecond

	record, err := client.EnsureAgentService(&agentmodel.EnsureAgentServiceRequest{
		Namespace: "Production", Service: "search-agent",
		Metadata: map[string]string{"owner": "new"},
	})
	require.NoError(t, err)
	require.Len(t, written, 1)
	assert.Equal(t, map[string]string{
		"owner": "new", metadataKeyDisableDiscover: "true",
	}, written[0])
	assert.Equal(t, "true", record.Service.GetMetadata()[metadataKeyDisableDiscover])

	// Repeating the same request must neither rewrite nor clear the flag.
	record, err = client.EnsureAgentService(&agentmodel.EnsureAgentServiceRequest{
		Namespace: "Production", Service: "search-agent",
		Metadata: map[string]string{"owner": "new"},
	})
	require.NoError(t, err)
	require.Len(t, written, 1)
	assert.Equal(t, "new", record.Service.GetMetadata()["owner"])

	// An explicit value replaces the flag.
	record, err = client.EnsureAgentService(&agentmodel.EnsureAgentServiceRequest{
		Namespace: "Production", Service: "search-agent",
		Metadata: map[string]string{
			"owner": "new", metadataKeyDisableDiscover: "false",
		},
	})
	require.NoError(t, err)
	require.Len(t, written, 2)
	assert.Equal(t, "false", written[1][metadataKeyDisableDiscover])
	assert.Equal(t, "false", record.Service.GetMetadata()[metadataKeyDisableDiscover])

	// Clearing business metadata keeps the server-managed flag.
	record, err = client.EnsureAgentService(&agentmodel.EnsureAgentServiceRequest{
		Namespace: "Production", Service: "search-agent",
		Metadata: map[string]string{},
	})
	require.NoError(t, err)
	require.Len(t, written, 3)
	assert.Equal(t, map[string]string{
		metadataKeyDisableDiscover: "false",
	}, written[2])
	assert.Equal(t, map[string]string{
		metadataKeyDisableDiscover: "false",
	}, record.Service.GetMetadata())
}

func TestEnsureServiceUpdateKeepsExactMetadataForNonAgentService(t *testing.T) {
	current := &apiservice.Service{
		Namespace:   wrapperspb.String("Production"),
		Name:        wrapperspb.String("mcp-server"),
		ServiceType: apiservice.ServiceType_SERVICE_TYPE_MCP_SERVER,
		Revision:    wrapperspb.String("rev-1"),
		Metadata: map[string]string{
			"owner": "old", metadataKeyDisableDiscover: "true",
		},
	}
	var written []map[string]string
	client := newTestClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			writeProtoJSON(t, writer, &apiservice.BatchQueryResponse{
				Code:     wrapperspb.UInt32(uint32(apimodel.Code_ExecuteSuccess)),
				Services: []*apiservice.Service{proto.Clone(current).(*apiservice.Service)},
			})
		case http.MethodPut:
			body, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			var payloads []serviceWritePayload
			require.NoError(t, json.Unmarshal(body, &payloads))
			require.Len(t, payloads, 1)
			require.NotNil(t, payloads[0].Metadata)
			written = append(written, cloneMap(*payloads[0].Metadata))
			current.Metadata = cloneMap(*payloads[0].Metadata)
			current.Revision = wrapperspb.String(fmt.Sprintf("rev-%d", len(written)+1))
			writeProtoJSON(t, writer, successfulWriteResponse())
		default:
			t.Fatalf("unexpected method %s", request.Method)
		}
	}))
	client.timeout = 500 * time.Millisecond

	metadata := map[string]string{"owner": "new"}
	record, err := client.EnsureService(&EnsureServiceRequest{
		ServiceWriteRequest: ServiceWriteRequest{
			Namespace: "Production", Service: "mcp-server",
			Type: model.ServiceTypeMCPServer, Metadata: &metadata,
		},
	})
	require.NoError(t, err)
	require.Len(t, written, 1)
	assert.Equal(t, map[string]string{"owner": "new"}, written[0])
	assert.Equal(t, map[string]string{"owner": "new"}, record.Service.GetMetadata())
}
