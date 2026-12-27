package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func tagProtectionTestResource(t *testing.T, handler http.HandlerFunc) (*tagProtectionResource, tfsdk.State) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := forgejo.NewClient(server.URL, forgejo.SetHTTPClient(server.Client()), forgejo.SetForgejoVersion("17.0.3"))
	require.NoError(t, err)
	r := &tagProtectionResource{client: client}
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	require.False(t, schema.Diagnostics.HasError(), "%v", schema.Diagnostics)
	return r, tfsdk.State{Schema: schema.Schema}
}

func TestTagProtectionCRUDLifecycle(t *testing.T) {
	t.Parallel()

	var deleted bool
	r, state := tagProtectionTestResource(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/api/v1/repositories/7":
			fmt.Fprint(w, `{"id":7,"name":"example","owner":{"login":"infra"}}`)
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/repos/infra/example/tag_protections":
			var opt forgejo.CreateTagProtectionOption
			require.NoError(t, json.NewDecoder(req.Body).Decode(&opt))
			require.Equal(t, "v*", opt.NamePattern)
			require.Equal(t, []string{"jamesb"}, opt.WhitelistUsernames)
			require.Equal(t, []string{"release-managers"}, opt.WhitelistTeams)
			w.WriteHeader(http.StatusCreated)
			require.NoError(t, json.NewEncoder(w).Encode(forgejo.TagProtection{
				ID:                 42,
				NamePattern:        opt.NamePattern,
				WhitelistUsernames: opt.WhitelistUsernames,
				WhitelistTeams:     opt.WhitelistTeams,
			}))
		case req.Method == http.MethodGet && req.URL.Path == "/api/v1/repos/infra/example/tag_protections/42":
			require.NoError(t, json.NewEncoder(w).Encode(forgejo.TagProtection{
				ID:                 42,
				NamePattern:        "v*",
				WhitelistUsernames: []string{"jamesb"},
				WhitelistTeams:     []string{"release-managers"},
			}))
		case req.Method == http.MethodPatch && req.URL.Path == "/api/v1/repos/infra/example/tag_protections/42":
			var opt forgejo.EditTagProtectionOption
			require.NoError(t, json.NewDecoder(req.Body).Decode(&opt))
			require.NotNil(t, opt.NamePattern)
			require.Equal(t, "release-*", *opt.NamePattern)
			require.NoError(t, json.NewEncoder(w).Encode(forgejo.TagProtection{
				ID:                 42,
				NamePattern:        *opt.NamePattern,
				WhitelistUsernames: opt.WhitelistUsernames,
				WhitelistTeams:     opt.WhitelistTeams,
			}))
		case req.Method == http.MethodDelete && req.URL.Path == "/api/v1/repos/infra/example/tag_protections/42":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
		}
	})

	createModel := tagProtectionResourceModel{
		ID:                 types.Int64Unknown(),
		RepositoryID:       types.Int64Value(7),
		NamePattern:        types.StringValue("v*"),
		WhitelistUsernames: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("jamesb")}),
		WhitelistTeams:     types.SetValueMust(types.StringType, []attr.Value{types.StringValue("release-managers")}),
	}
	plan := tfsdk.Plan{Schema: state.Schema}
	require.False(t, plan.Set(t.Context(), &createModel).HasError())

	createResp := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Plan: plan}, &createResp)
	require.False(t, createResp.Diagnostics.HasError(), "%v", createResp.Diagnostics)

	var got tagProtectionResourceModel
	require.False(t, createResp.State.Get(t.Context(), &got).HasError())
	require.Equal(t, int64(42), got.ID.ValueInt64())
	require.Equal(t, "v*", got.NamePattern.ValueString())

	readResp := resource.ReadResponse{State: createResp.State}
	r.Read(t.Context(), resource.ReadRequest{State: createResp.State}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)

	updateModel := got
	updateModel.NamePattern = types.StringValue("release-*")
	updatePlan := tfsdk.Plan{Schema: state.Schema}
	require.False(t, updatePlan.Set(t.Context(), &updateModel).HasError())

	updateResp := resource.UpdateResponse{State: readResp.State}
	r.Update(t.Context(), resource.UpdateRequest{Plan: updatePlan, State: readResp.State}, &updateResp)
	require.False(t, updateResp.Diagnostics.HasError(), "%v", updateResp.Diagnostics)

	require.False(t, updateResp.State.Get(t.Context(), &got).HasError())
	require.Equal(t, "release-*", got.NamePattern.ValueString())

	var deleteResp resource.DeleteResponse
	r.Delete(t.Context(), resource.DeleteRequest{State: updateResp.State}, &deleteResp)
	require.False(t, deleteResp.Diagnostics.HasError(), "%v", deleteResp.Diagnostics)
	require.True(t, deleted)
}

func TestTagProtectionReadRemovesMissingResource(t *testing.T) {
	t.Parallel()

	r, state := tagProtectionTestResource(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path == "/api/v1/repositories/7" {
			fmt.Fprint(w, `{"id":7,"name":"example","owner":{"login":"infra"}}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"not found"}`)
	})

	data := tagProtectionResourceModel{
		ID:                 types.Int64Value(42),
		RepositoryID:       types.Int64Value(7),
		NamePattern:        types.StringValue("v*"),
		WhitelistUsernames: types.SetValueMust(types.StringType, []attr.Value{}),
		WhitelistTeams:     types.SetValueMust(types.StringType, []attr.Value{}),
	}
	require.False(t, state.Set(t.Context(), &data).HasError())

	readResp := resource.ReadResponse{State: state}
	r.Read(t.Context(), resource.ReadRequest{State: state}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
	require.True(t, readResp.State.Raw.IsNull())
}

func TestTagProtectionImport(t *testing.T) {
	t.Parallel()

	r, state := tagProtectionTestResource(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/repos/infra/example":
			fmt.Fprint(w, `{"id":7,"name":"example","owner":{"login":"infra"}}`)
		case "/api/v1/repos/infra/example/tag_protections/42":
			fmt.Fprint(w, `{"id":42,"name_pattern":"v*","whitelist_usernames":["jamesb"],"whitelist_teams":["ops"]}`)
		default:
			t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
		}
	})

	importResp := resource.ImportStateResponse{State: state}
	r.ImportState(t.Context(), resource.ImportStateRequest{ID: "infra/example/42"}, &importResp)
	require.False(t, importResp.Diagnostics.HasError(), "%v", importResp.Diagnostics)

	var got tagProtectionResourceModel
	require.False(t, importResp.State.Get(t.Context(), &got).HasError())
	require.Equal(t, int64(42), got.ID.ValueInt64())
	require.Equal(t, int64(7), got.RepositoryID.ValueInt64())
	require.Equal(t, "v*", got.NamePattern.ValueString())

	for _, bad := range []string{"", "infra", "infra/example", "infra/example/abc", "infra/example/0", "infra/example/-1", "infra/example/1/extra"} {
		_, _, _, err := parseTagProtectionImportID(bad)
		require.Error(t, err, bad)
	}
}
