package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// modelListStub serves the model list only. Every other service call panics on
// the nil embedded interface.
type modelListStub struct {
	interfaces.ModelService
	models []*types.Model
}

func (s modelListStub) ListModels(context.Context) ([]*types.Model, error) {
	return s.models, nil
}

// newAPIKeyModelRouter serves the real model routes behind the real API-key
// gate, for a request authenticated by a key with the given scope. passedGate is
// set only when the gate lets a request continue to its route.
func newAPIKeyModelRouter(scope types.TenantAPIKeyScope, models []*types.Model, passedGate *bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	g := &rbacGuards{}
	engine := gin.New()
	// Recovery keeps the run going when a route that must stay closed reaches its
	// handler, so each such route is reported.
	engine.Use(gin.Recovery(), middleware.ErrorHandler())
	v1 := engine.Group("/api/v1")
	v1.Use(func(c *gin.Context) {
		// The same context that the auth middleware builds for an API key.
		role := types.TenantRoleViewer
		if scope.FullAccess {
			role = types.TenantRoleOwner
		}
		c.Set(types.TenantIDContextKey.String(), uint64(1))
		ctx := context.WithValue(c.Request.Context(), types.TenantRoleContextKey, role)
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(ctx, scope))
	})
	v1.Use(g.ensureAPIKeyAuthorizer().Middleware(), func(*gin.Context) { *passedGate = true })

	modelHandler := handler.NewModelHandler(modelListStub{models: models})
	RegisterModelRoutes(v1, modelHandler, &handler.ModelCredentialsHandler{}, g)
	RegisterWeKnoraCloudRoutes(v1, &handler.WeKnoraCloudHandler{}, g)
	return engine
}

func chatKeyScope() types.TenantAPIKeyScope {
	return types.TenantAPIKeyScope{
		KnowledgeBaseIDs: types.StringArray{"kb-1"},
		Capabilities: types.StringArray{
			string(types.APIKeyCapabilityRetrieve),
			string(types.APIKeyCapabilityChat),
		},
	}
}

func TestAPIKeyModelListAccess(t *testing.T) {
	withCapabilities := func(capabilities ...types.APIKeyCapability) types.TenantAPIKeyScope {
		scope := types.TenantAPIKeyScope{}
		for _, capability := range capabilities {
			scope.Capabilities = append(scope.Capabilities, string(capability))
		}
		return scope
	}

	cases := []struct {
		name  string
		scope types.TenantAPIKeyScope
		want  int
	}{
		{"retrieve and chat, one knowledge base", chatKeyScope(), http.StatusOK},
		{"chat only", withCapabilities(types.APIKeyCapabilityChat), http.StatusOK},
		{"retrieve only", withCapabilities(types.APIKeyCapabilityRetrieve), http.StatusForbidden},
		{
			"ingest and retrieve",
			withCapabilities(types.APIKeyCapabilityIngest, types.APIKeyCapabilityRetrieve),
			http.StatusForbidden,
		},
		{"manage_models", withCapabilities(types.APIKeyCapabilityManageModels), http.StatusOK},
		{"full access", types.TenantAPIKeyScope{FullAccess: true}, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			passedGate := false
			engine := newAPIKeyModelRouter(tc.scope, []*types.Model{{ID: "model-1"}}, &passedGate)
			rec := httptest.NewRecorder()

			engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/models", nil))

			require.Equal(t, tc.want, rec.Code, rec.Body.String())
			assert.Equal(t, tc.want == http.StatusOK, passedGate)
			if tc.want == http.StatusOK {
				assert.Contains(t, rec.Body.String(), `"success":true`)
				assert.Contains(t, rec.Body.String(), "model-1")
			}
		})
	}
}

func TestChatAPIKeyReachesNoOtherModelRoute(t *testing.T) {
	passedGate := false
	engine := newAPIKeyModelRouter(chatKeyScope(), nil, &passedGate)

	others := 0
	for _, route := range engine.Routes() {
		if !strings.HasPrefix(route.Path, "/api/v1/models") ||
			(route.Method == http.MethodGet && route.Path == "/api/v1/models") {
			continue
		}
		others++
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			passedGate = false
			rec := httptest.NewRecorder()

			engine.ServeHTTP(rec, httptest.NewRequest(route.Method, route.Path, nil))

			assert.Equal(t, http.StatusForbidden, rec.Code)
			assert.False(t, passedGate, "the request reached the route")
		})
	}
	require.NotZero(t, others, "no other model route was found")
}

func TestChatAPIKeyModelListHidesModelConfiguration(t *testing.T) {
	model := func(id string, builtin bool) *types.Model {
		return &types.Model{
			ID:        id,
			TenantID:  1,
			Name:      "chat-model",
			Type:      types.ModelTypeKnowledgeQA,
			Source:    types.ModelSourceRemote,
			IsBuiltin: builtin,
			Parameters: types.ModelParameters{
				Provider:      "generic",
				APIKey:        "MARKER-api-key",
				AppSecret:     "MARKER-app-secret",
				BaseURL:       "https://MARKER-base-url.example.com/v1",
				ExtraConfig:   map[string]string{"region": "MARKER-extra-config"},
				CustomHeaders: map[string]string{"X-Gateway-Token": "MARKER-custom-header"},
				Spec: &types.ModelSpecOverride{
					Compat: map[string]any{"extra_body": map[string]any{"token": "MARKER-spec"}},
				},
			},
		}
	}
	passedGate := false
	engine := newAPIKeyModelRouter(chatKeyScope(), []*types.Model{
		model("workspace-model", false),
		model("builtin-model", true),
	}, &passedGate)
	rec := httptest.NewRecorder()

	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/models", nil))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "workspace-model")
	require.Contains(t, body, "builtin-model")
	// Capabilities come from the stored configuration, so they must be in the
	// body for the marker check to cover them.
	require.Contains(t, body, `"capabilities"`)
	assert.NotContains(t, body, "MARKER")
}
