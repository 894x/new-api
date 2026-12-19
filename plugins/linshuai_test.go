package plugins

import (
	"context"
	"slices"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuiltInLinshuaiGeneration(t *testing.T) {
	generation := jsplugin.DefaultRegistry.Generation()
	plugin, found := generation.Get("linshuai")
	require.True(t, found)
	require.NoError(t, jsplugin.ValidateV1Meta(plugin.Meta))
	assert.ElementsMatch(t, []string{
		"doubao-seedance-2-5-260628", "doubao-seedance-2-5-flash-261115", "doubao-seedance-2-0-fast-260128", "MiniMax-H3", "happywan",
	}, plugin.Meta.Models)
	assert.Empty(t, generation.LookupEndpointCandidates("POST", "/v1/videos", "linshuai-video"))
	assert.Empty(t, generation.LookupEndpointCandidates("POST", "/v1/video/generations", "linshuai-video"))
	assert.Empty(t, generation.LookupEndpointCandidates("POST", "/v1/images/generations", "linshuai-image"))

	for _, tc := range []struct {
		path, protocol, model, upstream, request, endpoint, payload, usage string
	}{
		{
			"/v1/video/generations", "video_generations", "doubao-seedance-2-5-260628", "sd25-1-pro",
			`{"prompt":"waves","seconds":"7","size":"1280x720","resolution":"720p","image_urls":["https://example.com/a"],"audios":["https://example.com/b"],"videos":["https://example.com/c"],"requests":50}`,
			"/videos/generations",
			`{"model":"sd25-1-pro","prompt":"waves","seconds":7,"aspect_ratio":"16:9","resolution":"720p","reference_images":["https://example.com/a"],"audios":["https://example.com/b"],"videos":["https://example.com/c"]}`,
			`{"seconds":7,"requests":1}`,
		},
		{
			"/v1/videos", "openai_video", "happywan", "happywan",
			`{"prompt":"waves"}`, "/videos/generations",
			`{"model":"happywan","prompt":"waves","seconds":10}`, `{"seconds":10,"requests":1}`,
		},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			assert.True(t, slices.ContainsFunc(generation.LookupEndpointCandidates("POST", tc.path, tc.model), func(binding jsplugin.ProtocolBinding) bool {
				return binding.Plugin == plugin && binding.Protocol == tc.protocol
			}), "Linshuai must be a candidate for %s", tc.model)
			var request map[string]any
			require.NoError(t, common.UnmarshalJsonStr(tc.request, &request))
			intent, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{tc.protocol, "decodeRequest"}, map[string]any{
				"protocol": tc.protocol, "model": tc.model, "body": map[string]any{"kind": "json", "value": request},
			})
			require.NoError(t, err)
			decoded := intent.(map[string]any)
			driver := map[string]any{
				"model": tc.model, "upstreamModel": tc.upstream, "modelMappingResolved": true, "baseUrl": "https://api.example/v1/",
				"apiKey": "test-key", "action": decoded["action"], "requestBody": decoded["requestBody"], "usagePurpose": "facts",
			}
			value, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", driver)
			require.NoError(t, err)
			descriptor := value.(map[string]any)
			assert.Equal(t, "https://api.example/v1"+tc.endpoint, descriptor["url"])
			assert.Equal(t, "Bearer test-key", descriptor["headers"].(map[string]any)["Authorization"])
			payload, err := common.Marshal(descriptor["body"])
			require.NoError(t, err)
			assert.JSONEq(t, tc.payload, string(payload))

			facts, err := plugin.Engine.Call(t.Context(), "extractUsage", driver)
			require.NoError(t, err)
			data, err := common.Marshal(facts)
			require.NoError(t, err)
			assert.JSONEq(t, tc.usage, string(data))
			var usage map[string]any
			require.NoError(t, common.Unmarshal(data, &usage))
			schema, _ := plugin.Meta.UsageForModels(tc.upstream, tc.model)
			for field, quantity := range usage {
				require.Contains(t, schema, field)
				cost, _, err := billingexpr.RunExprWithRequest(`tier("base", u("`+field+`") * 0.25)`, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: usage})
				require.NoError(t, err)
				assert.Equal(t, quantity.(float64)*0.25, cost)
			}
			driver["usagePurpose"] = "billing_ratios"
			ratios, err := plugin.Engine.Call(t.Context(), "extractUsage", driver)
			require.NoError(t, err)
			assert.Nil(t, ratios)
		})
	}
}

func TestLinshuaiRejectsUnsupportedRequests(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("linshuai")
	require.True(t, ok)
	const seedance = "doubao-seedance-2-5-260628"
	for _, tc := range []struct {
		model, upstream, body string
	}{
		{seedance, "sd25-1-pro", `{"prompt":"waves","seconds":0}`},
		{seedance, "sd25-1-pro", `{"prompt":"waves","duration":"3601"}`},
		{seedance, "sd25-1-pro", `{"prompt":"waves","seconds":1.5}`},
		{seedance, "sd25-1-pro", `{"prompt":"waves","reference_images":["data:image/png;base64,abc"]}`},
		{seedance, seedance, `{"prompt":"waves","seconds":7}`},
		{"linshuai-image", "vendor-model", `{"prompt":"sunrise","n":2}`},
		{"linshuai-image", "vendor-model", `{"prompt":"sunrise","image":"https://example.com/a"}`},
	} {
		var request map[string]any
		require.NoError(t, common.UnmarshalJsonStr(tc.body, &request))
		_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"model": tc.model, "upstreamModel": tc.upstream, "modelMappingResolved": true, "baseUrl": "https://api.example", "requestBody": request,
		})
		assert.Error(t, err, tc.body)
	}
}

func TestLinshuaiTaskLifecycle(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Generation().Get("linshuai")
	require.True(t, ok)
	engine := plugin.Engine
	submit, err := engine.Call(t.Context(), "parseSubmitResponse", nil, map[string]any{
		"statusCode": 202, "body": map[string]any{"task_id": 12345, "status": "pending"},
	})
	require.NoError(t, err)
	assert.Equal(t, "12345", submit.(map[string]any)["taskId"])
	query := map[string]any{"taskId": "12345", "baseUrl": "https://api.example", "apiKey": "test-key", "model": "linshuai-video"}
	descriptor, err := engine.Call(t.Context(), "buildQueryRequest", query)
	require.NoError(t, err)
	assert.Equal(t, "https://api.example/v1/tasks/12345", descriptor.(map[string]any)["url"])
	for _, tc := range []struct{ body, expected string }{
		{`{"task_id":12345,"status":"pending"}`, `{"status":"QUEUED"}`},
		{`{"task_id":12345,"status":"processing","transfer_status":"failed"}`, `{"status":"IN_PROGRESS"}`},
		{`{"task_id":12345,"status":"failed","error_message":"invalid video"}`, `{"status":"FAILURE","reason":"invalid video"}`},
		{`{"task_id":12346,"status":"completed","raw_url":"https://cdn.example/wrong"}`, `{"status":"UNKNOWN"}`},
		{`{"task_id":12345,"type":"video","status":"completed","raw_url":"https://cdn.example/clip"}`, `{"status":"SUCCESS","url":"https://cdn.example/clip","progress":"100%"}`},
	} {
		var response map[string]any
		require.NoError(t, common.UnmarshalJsonStr(tc.body, &response))
		result, err := engine.Call(t.Context(), "parseTaskResult", query, response)
		require.NoError(t, err)
		data, err := common.Marshal(result)
		require.NoError(t, err)
		assert.JSONEq(t, tc.expected, string(data))
	}
	query["model"] = "linshuai-image"
	body := map[string]any{"task_id": 12345, "type": "image", "status": "completed", "download_url": "https://other.example/url?token=private"}
	public, err := engine.Call(t.Context(), "sanitizeTaskData", body, "public-id")
	require.NoError(t, err)
	assert.NotContains(t, public, "download_url")
	assert.Equal(t, "public-id", public.(map[string]any)["task_id"])
	for _, status := range []int{202, 409, 200} {
		ctx := jsplugin.WithFetcher(t.Context(), func(_ context.Context, request jsplugin.FetchRequest) (jsplugin.FetchResponse, error) {
			assert.Equal(t, "https://api.example/v1/tasks/12345/url", request.URL)
			assert.Equal(t, "Bearer test-key", request.Headers["Authorization"])
			return jsplugin.FetchResponse{Status: status, Body: []byte(`{"task_id":12345,"url":"https://cdn.example/image"}`)}, nil
		})
		result, err := engine.Call(ctx, "parseTaskResult", query, body)
		require.NoError(t, err)
		parsed := result.(map[string]any)
		if status != 200 {
			assert.Equal(t, "IN_PROGRESS", parsed["status"])
			continue
		}
		require.Equal(t, "SUCCESS", parsed["status"])
		assert.Equal(t, "https://cdn.example/image", parsed["url"])
	}
}
