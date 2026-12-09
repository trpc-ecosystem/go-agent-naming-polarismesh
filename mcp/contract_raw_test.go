/*
 * Tencent is pleased to support the open source community by making
 * trpc-agent-naming-polarismesh available.
 *
 * Copyright (C) 2026 Tencent. All rights reserved.
 *
 * trpc-agent-naming-polarismesh is licensed under the Apache License Version 2.0.
 */

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/polarismesh/polaris-go/pkg/model"
	"github.com/stretchr/testify/require"
	trpcmcp "trpc.group/trpc-go/trpc-mcp-go"
)

type rawCatalogConnector struct {
	fakeConnector
	pages map[trpcmcp.Cursor]json.RawMessage
}

func (*rawCatalogConnector) ServerCapabilities() (trpcmcp.ServerCapabilities, bool) {
	return trpcmcp.ServerCapabilities{Tools: &trpcmcp.ToolsCapability{}}, true
}

func (c *rawCatalogConnector) ListToolsRaw(_ context.Context, req *trpcmcp.ListToolsRequest) (json.RawMessage, error) {
	return c.pages[req.Params.Cursor], nil
}

func TestCollectContractRawToolCatalog(t *testing.T) {
	cfg := testConfig()
	catalog := &rawCatalogConnector{pages: map[trpcmcp.Cursor]json.RawMessage{
		"":     json.RawMessage(`{"tools":[{"name":"numbers","annotations":{"readOnlyHint":true},"inputSchema":{"type":"object","properties":{"number":{"type":"number","exclusiveMinimum":9007199254740993}}},"outputSchema":{"type":"object","properties":{"number":{"exclusiveMaximum":7}}}}],"nextCursor":"next"}`),
		"next": json.RawMessage(`{"tools":[{"name":"array","inputSchema":{"type":"object","properties":{"array":{"type":"array","items":false}}}}]}`),
	}}
	connector := manageConnector(catalog, cfg.Timeout)
	t.Cleanup(func() { require.NoError(t, connector.Close()) })
	contract, err := collectContract(context.Background(), connector, cfg, true)
	require.NoError(t, err)
	require.Len(t, contract.ServiceFeatures, 2)
	require.Equal(t, "array", contract.ServiceFeatures[0].Name)
	require.Contains(t, contract.ServiceFeatures[0].Content, `"items":false`)
	require.Equal(t, "numbers", contract.ServiceFeatures[1].Name)
	require.Contains(t, contract.ServiceFeatures[1].Content, `"exclusiveMinimum":9007199254740993`)
	require.Contains(t, contract.ServiceFeatures[1].Content, `"exclusiveMaximum":7`)
	require.Contains(t, contract.ServiceFeatures[1].Content, `"readOnlyHint":true`)

	catalog.pages["next"] = json.RawMessage(`{"tools":[{"inputSchema":{"properties":{"array":{"items":false,"type":"array"}},"type":"object"},"name":"array"}]}`)
	reordered, err := collectContract(context.Background(), connector, cfg, true)
	require.NoError(t, err)
	require.Equal(t, contract.ContentDigest, reordered.ContentDigest)
}

func TestCollectContractRejectsIncompleteRawToolCatalog(t *testing.T) {
	for _, test := range []struct {
		name, page, nextPage, errorText string
	}{
		{name: "missing array", page: `{}`, errorText: "missing its tools array"},
		{name: "bad declaration", page: `{"tools":[{"name":"first"},null]}`, errorText: "missing its name"},
		{name: "duplicate name", page: `{"tools":[{"name":"same"}],"nextCursor":"next"}`,
			nextPage: `{"tools":[{"name":"same"}]}`, errorText: "duplicate"},
		{name: "repeated cursor", page: `{"tools":[{"name":"first"}],"nextCursor":"next"}`,
			nextPage: `{"tools":[],"nextCursor":"next"}`, errorText: "current cursor repeatedly"},
		{name: "description length", page: fmt.Sprintf(`{"tools":[{"name":"tool","description":%q}]}`,
			strings.Repeat("测", maxContractFeatureDescriptionRunes+1)), errorText: "description exceeds"},
		{name: "name length", page: fmt.Sprintf(`{"tools":[{"name":%q}]}`,
			strings.Repeat("测", model.MaxMetadataKeyRunes+1)), errorText: "name exceeds"},
		{name: "content byte length", page: fmt.Sprintf(`{"tools":[{"name":"tool","extension":%q}]}`,
			strings.Repeat("测", maxContractFeatureContentBytes/3+1)), errorText: "content exceeds"},
	} {
		t.Run(test.name, func(t *testing.T) {
			connector := &rawCatalogConnector{pages: map[trpcmcp.Cursor]json.RawMessage{
				"": json.RawMessage(test.page), "next": json.RawMessage(test.nextPage),
			}}
			contract, err := collectContract(context.Background(), connector, testConfig(), true)
			require.ErrorContains(t, err, test.errorText)
			require.Nil(t, contract)
		})
	}
}
